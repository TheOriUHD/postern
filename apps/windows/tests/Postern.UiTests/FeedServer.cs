using System.Collections.Concurrent;
using System.Net;
using System.Net.Sockets;
using System.Text;

namespace Postern.UiTests;

/// <summary>
/// A local update feed for the updater tests: plain HTTP on 127.0.0.1 (a TcpListener, so it needs no
/// URL reservation in a non-elevated session), serving files from a folder or from memory, with byte
/// ranges. <see cref="Root"/> can be switched while it runs; it counts requests per path.
/// </summary>
public sealed class FeedServer : IDisposable
{
    private readonly TcpListener _listener = new(IPAddress.Loopback, 0);
    private readonly CancellationTokenSource _stop = new();
    private readonly ConcurrentDictionary<string, byte[]> _memory = new(StringComparer.Ordinal);

    public ConcurrentDictionary<string, int> Requests { get; } = new(StringComparer.Ordinal);

    /// <summary>A folder whose files are served (path below it = URL path), or null for memory only.</summary>
    public string? Root { get; set; }

    public FeedServer(string? root = null)
    {
        Root = root;
        _listener.Start();
        _ = Task.Run(AcceptLoop);
    }

    public string Url => $"http://127.0.0.1:{((IPEndPoint)_listener.LocalEndpoint).Port}/";

    /// <summary>Serves <paramref name="bytes"/> at <paramref name="path"/> ("beta/latest.json").</summary>
    public void Put(string path, byte[] bytes) => _memory[path.TrimStart('/')] = bytes;

    public int Count(string pathEnd) => Requests.Where(kv => kv.Key.EndsWith(pathEnd, StringComparison.Ordinal)).Sum(kv => kv.Value);

    private async Task AcceptLoop()
    {
        while (!_stop.IsCancellationRequested)
        {
            TcpClient c;
            try
            {
                c = await _listener.AcceptTcpClientAsync(_stop.Token);
            }
            catch (Exception)
            {
                return;
            }
            _ = Task.Run(() => Serve(c));
        }
    }

    private async Task Serve(TcpClient c)
    {
        using (c)
        {
            try
            {
                var s = c.GetStream();
                var head = new StringBuilder();
                var buf = new byte[1];
                while (!head.ToString().EndsWith("\r\n\r\n", StringComparison.Ordinal) && head.Length < 16384)
                {
                    if (await s.ReadAsync(buf) == 0) return;
                    head.Append((char)buf[0]);
                }
                var lines = head.ToString().Split("\r\n");
                var parts = lines[0].Split(' ');
                if (parts.Length < 2) return;
                var path = Uri.UnescapeDataString(parts[1].Split('?')[0]).TrimStart('/');
                Requests.AddOrUpdate(path, 1, (_, n) => n + 1);
                var body = Load(path);
                if (body is null)
                {
                    await Write(s, "404 Not Found", [], []);
                    return;
                }
                long from = 0;
                var range = lines.FirstOrDefault(l => l.StartsWith("Range:", StringComparison.OrdinalIgnoreCase));
                if (range is not null && range.Split('=', 2) is [_, var spec] && long.TryParse(spec.Split('-')[0], out var f) && f < body.Length) from = f;
                var slice = from > 0 ? body[(int)from..] : body;
                var headers = new List<string> { $"Content-Length: {slice.Length}", "Accept-Ranges: bytes", "Content-Type: application/octet-stream" };
                if (from > 0) headers.Add($"Content-Range: bytes {from}-{body.Length - 1}/{body.Length}");
                await Write(s, from > 0 ? "206 Partial Content" : "200 OK", headers, parts[0] == "HEAD" ? [] : slice);
            }
            catch (IOException)
            {
                // the client went away
            }
        }
    }

    private byte[]? Load(string path)
    {
        if (_memory.TryGetValue(path, out var m)) return m;
        if (Root is null || path.Contains("..", StringComparison.Ordinal)) return null;
        var file = Path.Combine(Root, path.Replace('/', Path.DirectorySeparatorChar));
        return File.Exists(file) ? File.ReadAllBytes(file) : null;
    }

    private static async Task Write(Stream s, string status, List<string> headers, byte[] body)
    {
        var h = new StringBuilder($"HTTP/1.1 {status}\r\nConnection: close\r\n");
        foreach (var x in headers) h.Append(x).Append("\r\n");
        if (!headers.Any(x => x.StartsWith("Content-Length", StringComparison.Ordinal))) h.Append($"Content-Length: {body.Length}\r\n");
        h.Append("\r\n");
        await s.WriteAsync(Encoding.ASCII.GetBytes(h.ToString()));
        if (body.Length > 0) await s.WriteAsync(body);
        await s.FlushAsync();
    }

    public void Dispose()
    {
        _stop.Cancel();
        _listener.Stop();
    }
}
