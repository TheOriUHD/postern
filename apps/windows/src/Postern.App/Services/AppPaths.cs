using System.Text;

namespace Postern.App.Services;

/// <summary>Where the app keeps its files: %LOCALAPPDATA%\Postern (never roamed: mail and tokens stay on this computer).</summary>
public static class AppPaths
{
    public static string Root { get; } = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "Postern");
    public static string Account => Path.Combine(Root, "account.json");
    public static string Logs => Path.Combine(Root, "logs");
    public static string AppLog => Path.Combine(Logs, "app.log");
    public static string EngineLog => Path.Combine(Logs, "mail.log");
    public static string EngineData(string hubId) => Path.Combine(Root, "engine", hubId);
    public static string WebViewData => Path.Combine(Root, "WebView2");
    public static string SignInWebViewData => Path.Combine(Root, "WebView2-signin");

    /// <summary>The engine next to the app: engine\postern-hub.exe.</summary>
    public static string EngineBinary => Path.Combine(AppContext.BaseDirectory, "engine", "postern-hub.exe");
}

/// <summary>A small append-only log file per kind (rotated at 10 MB). Never gets tokens: callers redact.</summary>
public sealed class FileLog
{
    private readonly string _path;
    private readonly object _gate = new();

    public FileLog(string path)
    {
        _path = path;
        Directory.CreateDirectory(Path.GetDirectoryName(path)!);
        try
        {
            if (File.Exists(path) && new FileInfo(path).Length > 10 * 1024 * 1024) File.Move(path, path + ".1", true);
        }
        catch (IOException)
        {
            // keep appending
        }
    }

    public void Write(string line)
    {
        lock (_gate)
        {
            try
            {
                File.AppendAllText(_path, line + "\n", Encoding.UTF8);
            }
            catch (IOException)
            {
                // logging must never take the app down
            }
            catch (UnauthorizedAccessException)
            {
            }
        }
    }

    public void Info(string message) => Write($"{DateTimeOffset.Now:yyyy-MM-dd HH:mm:ss.fff} {message}");
}

public static class Log
{
    public static FileLog App { get; } = new(AppPaths.AppLog);
    public static FileLog Engine { get; } = new(AppPaths.EngineLog);
    public static void Info(string message) => App.Info(message);
}
