using System.Text.Json;
using System.Text.RegularExpressions;
using Postern.Core.Json;

namespace Postern.Core.Engine;

/// <summary>Where the running engine answers and the local token for it.</summary>
public sealed record EngineEndpoint(Uri Url, string Token)
{
    public override string ToString() => $"EngineEndpoint {{ Url = {Url}, Token = <redacted> }}";
}

/// <summary>
/// This computer's copy of the mail index: the key to keep it encrypted with (null: a plain file)
/// and keys it may still be encrypted with from before (the engine rewrites it once).
/// </summary>
public sealed record CacheKeys(byte[]? Key, IReadOnlyList<byte[]> Previous);

/// <summary>One protocol event on the engine's stdout (docs/dev/DIRECT-MODE.md §9).</summary>
public abstract record EngineEvent
{
    public sealed record Ready(Uri Url, string Token) : EngineEvent
    {
        public override string ToString() => $"Ready {{ Url = {Url}, Token = <redacted> }}";
    }

    public sealed record SignedOut : EngineEvent;
}

/// <summary>
/// The stdout protocol of `postern-hub engine`, as apps/desktop/src/main/direct-policy.ts reads it:
/// exactly one {"event":"ready","url":"http://127.0.0.1:PORT","token":"…"} line when it
/// serves, {"event":"signedOut"} plus exit code 3 when the Hub revoked the device (its data
/// is wiped), exit code 4 when another engine holds the data folder. Everything else is log.
/// </summary>
public static partial class EngineProtocol
{
    public const int ExitSignedOut = 3;
    public const int ExitDataDirInUse = 4;

    /// <summary>Environment variable for the Hub device token (never on the command line).</summary>
    public const string TokenEnv = "POSTERN_HUB_TOKEN";
    /// <summary>Environment variable for the access-gateway headers (a JSON object).</summary>
    public const string EdgeEnv = "POSTERN_HUB_EDGE_HEADERS";
    /// <summary>Environment variable for the zero-access account key (32 bytes, base64); the engine unsets it after reading.</summary>
    public const string AccountKeyEnv = "POSTERN_ACCOUNT_KEY";
    /// <summary>Environment variables for the key of this computer's encrypted copy of the mail index and the one it may still be under.</summary>
    public const string CacheKeyEnv = "POSTERN_CACHE_KEY", CachePreviousKeyEnv = "POSTERN_CACHE_KEY_PREVIOUS";
    private static readonly string[] LegacyEnv = ["MC_HUB_EDGE_HEADERS", "MC_HUB_TOKEN"];

    /// <summary>Only the two protocol events count; the ready URL must be plain http on loopback with a port.</summary>
    public static EngineEvent? ParseLine(string line)
    {
        var s = line.Trim();
        if (!s.StartsWith('{')) return null;
        EngineReadyLine? v;
        try
        {
            v = JsonSerializer.Deserialize(s, PosternJsonContext.Default.EngineReadyLine);
        }
        catch (JsonException)
        {
            return null;
        }
        if (v is null) return null;
        if (v.Event == "signedOut") return new EngineEvent.SignedOut();
        if (v.Event != "ready" || string.IsNullOrEmpty(v.Url) || string.IsNullOrEmpty(v.Token)) return null;
        if (!Uri.TryCreate(v.Url, UriKind.Absolute, out var u)) return null;
        var host = u.Host.Trim('[', ']');
        if (u.Scheme != "http" || !(host is "127.0.0.1" or "localhost" or "::1") || u.IsDefaultPort) return null;
        return new EngineEvent.Ready(new Uri(u.GetLeftPart(UriPartial.Authority)), v.Token);
    }

    /// <summary>A stdout line fit for a log file: the local token is replaced.</summary>
    public static string Redact(string line) => TokenField().Replace(line, "\"token\":\"<redacted>\"");

    /// <summary>`engine --hub URL --data-dir DIR --listen 127.0.0.1:PORT` (port 0: the OS picks one).</summary>
    public static IReadOnlyList<string> Arguments(string hubOrigin, string dataDir, int port) =>
        ["engine", "--hub", hubOrigin, "--data-dir", dataDir, "--listen", "127.0.0.1:" + port];

    /// <summary>
    /// The engine's environment: the inherited one plus the token and JSON logs; stray gateway
    /// headers or legacy MC_* names from the app's own environment are never passed on.
    /// </summary>
    public static Dictionary<string, string?> Environment(IReadOnlyDictionary<string, string?> inherited, string hubToken, IReadOnlyDictionary<string, string>? edgeHeaders, byte[]? accountKey = null, CacheKeys? cache = null)
    {
        var env = new Dictionary<string, string?>(inherited, StringComparer.OrdinalIgnoreCase)
        {
            [TokenEnv] = hubToken,
            ["POSTERN_LOG_FORMAT"] = "json",
        };
        env.Remove(EdgeEnv);
        env.Remove(AccountKeyEnv);
        if (accountKey is { Length: 32 }) env[AccountKeyEnv] = Convert.ToBase64String(accountKey);
        env.Remove(CacheKeyEnv);
        env.Remove(CachePreviousKeyEnv);
        if (cache?.Key is { Length: 32 } ck) env[CacheKeyEnv] = Convert.ToBase64String(ck);
        var previous = (cache?.Previous ?? []).Where(k => k is { Length: 32 }).Select(Convert.ToBase64String).ToList();
        if (previous.Count > 0) env[CachePreviousKeyEnv] = string.Join(",", previous);
        foreach (var k in LegacyEnv) env.Remove(k);
        var edge = Auth.EdgeHeaders.Usable(edgeHeaders);
        if (edge is not null) env[EdgeEnv] = JsonSerializer.Serialize(edge, PosternJsonContext.Default.DictionaryStringString);
        return env;
    }

    /// <summary>Restart backoff: 1 s, 2 s, 4 s … capped (attempt starts at 0).</summary>
    public static TimeSpan RestartDelay(int attempt, TimeSpan baseDelay, TimeSpan max)
    {
        var ms = baseDelay.TotalMilliseconds * Math.Pow(2, Math.Max(0, Math.Min(attempt, 30)));
        return TimeSpan.FromMilliseconds(Math.Min(max.TotalMilliseconds, ms));
    }

    internal static bool IsAddressInUse(IEnumerable<string> lines) =>
        lines.Any(l => l.Contains("address already in use", StringComparison.OrdinalIgnoreCase)
            || l.Contains("EADDRINUSE", StringComparison.OrdinalIgnoreCase)
            || l.Contains("Only one usage of each socket address", StringComparison.OrdinalIgnoreCase));

    [GeneratedRegex("\"token\"\\s*:\\s*\"[^\"]*\"")]
    private static partial Regex TokenField();
}
