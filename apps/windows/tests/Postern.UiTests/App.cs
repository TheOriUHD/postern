using System.Diagnostics;
using FlaUI.Core;
using FlaUI.Core.AutomationElements;
using FlaUI.Core.Capturing;
using FlaUI.Core.Conditions;
using FlaUI.Core.Input;
using FlaUI.Core.Tools;
using FlaUI.UIA3;

namespace Postern.UiTests;

/// <summary>
/// The app under test, started against the dev Hub that scripts/dev-hub.ps1 runs (env
/// POSTERN_UI_EXE, POSTERN_UI_HUB, POSTERN_UI_TOKEN_FILE, POSTERN_APP_DATA, POSTERN_UI_SHOTS).
/// Each test starts its own instance and closes it.
/// </summary>
public sealed class App : IDisposable
{
    public static string? Exe => Environment.GetEnvironmentVariable("POSTERN_UI_EXE");
    public static string Shots => Environment.GetEnvironmentVariable("POSTERN_UI_SHOTS") ?? Path.GetTempPath();
    public static string DevMail => Environment.GetEnvironmentVariable("POSTERN_UI_DEVMAIL") ?? "http://127.0.0.1:21080";
    /// <summary>The fake SMTP of this dev Hub instance (dev-hub.ps1 -Instance moves all its ports).</summary>
    public static int SmtpPort => int.TryParse(Environment.GetEnvironmentVariable("POSTERN_UI_SMTP"), out var p) ? p : 21025;
    public static bool Configured => !string.IsNullOrEmpty(Exe) && File.Exists(Exe);

    private readonly Application _app;
    public UIA3Automation Automation { get; } = new();
    public Window Window { get; private set; }
    public ConditionFactory By => Automation.ConditionFactory;

    /// <summary>A conversation row of the list: a list item that can be selected (not a "Pinned" / "Everything else" heading).</summary>
    public ConditionBase Conversation => By.ByControlType(FlaUI.Core.Definitions.ControlType.ListItem).And(new PropertyCondition(Automation.PropertyLibrary.Element.IsEnabled, true));
    public string Theme { get; }

    /// <param name="theme">light or dark</param>
    /// <param name="open">--open target (settings[:section], compose, palette) or null</param>
    /// <param name="keepLocalDrafts">Keep the copies of unsaved compose text an earlier run left behind
    /// (they would open again at start); by default every test starts without them.</param>
    /// <param name="env">Extra environment variables for the app (POSTERN_UPDATE_FEED for the updater tests).</param>
    public App(string theme = "light", string? open = null, bool signedIn = true, IEnumerable<string>? extra = null, bool keepLocalDrafts = false, IDictionary<string, string>? env = null, string? lang = null)
    {
        Theme = theme;
        if (!keepLocalDrafts && Directory.Exists(LocalDraftsFolder)) Directory.Delete(LocalDraftsFolder, true);
        var args = new List<string> { "--theme", theme, "--lang", lang ?? Environment.GetEnvironmentVariable("POSTERN_UITEST_LANG") ?? "en" };
        if (signedIn)
        {
            args.AddRange(["--dev-hub", Environment.GetEnvironmentVariable("POSTERN_UI_HUB")!, "--dev-token-file", Environment.GetEnvironmentVariable("POSTERN_UI_TOKEN_FILE")!]);
            Directory.CreateDirectory(Path.GetDirectoryName(EngineFile)!);
            File.Delete(EngineFile);
            args.AddRange(["--dev-engine-file", EngineFile]);
        }
        if (open is not null) args.AddRange(["--open", open]);
        if (extra is not null) args.AddRange(extra);
        var psi = new ProcessStartInfo(Exe!) { UseShellExecute = false };
        foreach (var a in args) psi.ArgumentList.Add(a);
        // Most tests write in a window of its own; the ones about the other places say so.
        psi.Environment["POSTERN_COMPOSE_PLACE"] = "window";
        if (env is not null) foreach (var (k, v) in env) psi.Environment[k] = v;
        _app = Application.Launch(psi);
        Window = Retry.WhileNull(() => _app.GetMainWindow(Automation, TimeSpan.FromSeconds(2)), TimeSpan.FromSeconds(40), TimeSpan.FromMilliseconds(250)).Result
            ?? throw new InvalidOperationException("the app's window did not appear");
        Window.SetForeground();
    }

    public int ProcessId => _app.ProcessId;

    /// <summary>The app's copies of unsaved compose text (AppPaths.ComposeDrafts in the test data folder).</summary>
    public static string LocalDraftsFolder => Path.Combine(Environment.GetEnvironmentVariable("POSTERN_APP_DATA") ?? Path.GetTempPath(), "compose-drafts");

    /// <summary>Ends the app and its engine at once, like a crash or a power cut (nothing gets to save).</summary>
    public void Crash()
    {
        try
        {
            using var p = Process.GetProcessById(_app.ProcessId);
            p.Kill(entireProcessTree: true);
            p.WaitForExit(10_000);
        }
        catch (ArgumentException)
        {
            // already gone
        }
    }

    /// <summary>Where the app (Debug) writes its engine's address and local token: tests read the app's own state there.</summary>
    public static string EngineFile => Path.Combine(Environment.GetEnvironmentVariable("POSTERN_APP_DATA") ?? Path.GetTempPath(), "dev-engine.json");

    /// <summary>A request to the dev Hub with the test device's token (cleanup after tests).</summary>
    public static System.Text.Json.Nodes.JsonNode? HubRequest(HttpMethod method, string path)
    {
        using var http = new HttpClient { BaseAddress = new Uri(Environment.GetEnvironmentVariable("POSTERN_UI_HUB")!), Timeout = TimeSpan.FromSeconds(30) };
        http.DefaultRequestHeaders.Authorization = new System.Net.Http.Headers.AuthenticationHeaderValue("Bearer", File.ReadAllText(Environment.GetEnvironmentVariable("POSTERN_UI_TOKEN_FILE")!).Trim());
        http.DefaultRequestHeaders.TryAddWithoutValidation("X-MC-Client", "desktop");
        var r = http.Send(new HttpRequestMessage(method, path));
        var text = r.Content.ReadAsStringAsync().Result;
        return r.IsSuccessStatusCode && text.Length > 0 ? System.Text.Json.Nodes.JsonNode.Parse(text) : null;
    }

    /// <summary>The app's log (POSTERN_APP_DATA\logs\app.log), shared for reading while the app writes it.</summary>
    public static string LogText()
    {
        var path = Path.Combine(Environment.GetEnvironmentVariable("POSTERN_APP_DATA") ?? "", "logs", "app.log");
        if (!File.Exists(path)) return "";
        using var f = new FileStream(path, FileMode.Open, FileAccess.Read, FileShare.ReadWrite | FileShare.Delete);
        using var r = new StreamReader(f);
        return r.ReadToEnd();
    }

    /// <summary>Waits until the log, after <paramref name="from"/> characters, has a line containing <paramref name="text"/>; returns that line.</summary>
    public static string WaitForLog(string text, int from, double seconds = 30)
    {
        var deadline = DateTime.UtcNow.AddSeconds(seconds);
        while (true)
        {
            var log = LogText();
            var tail = log.Length > from ? log[from..] : "";
            var line = tail.Split('\n').FirstOrDefault(l => l.Contains(text, StringComparison.Ordinal));
            if (line is not null) return line.TrimEnd();
            if (DateTime.UtcNow > deadline) throw new TimeoutException($"no log line with “{text}” (last lines: {string.Join(" | ", tail.Split('\n').TakeLast(8))})");
            Thread.Sleep(300);
        }
    }

    /// <summary>
    /// The first match. A search over the whole window ends at a shown web view, so what the page has after
    /// the open message (a message being written) is looked for part by part.
    /// </summary>
    private AutomationElement? First(FlaUI.Core.Conditions.ConditionBase cond, AutomationElement? root)
    {
        if ((root ?? Window).FindFirstDescendant(cond) is { } hit) return hit;
        if (root is not null || Window.FindFirstDescendant(By.ByClassName("InputSiteWindowClass")) is not { } page) return null;
        var walker = Automation.TreeWalkerFactory.GetRawViewWalker();
        var past = false;
        for (var part = walker.GetFirstChild(page); part is not null; part = walker.GetNextSibling(part))
        {
            if (past && (part.FindFirst(FlaUI.Core.Definitions.TreeScope.Element | FlaUI.Core.Definitions.TreeScope.Descendants, cond) is { } later)) return later;
            past |= part.Properties.ClassName.ValueOrDefault == "Microsoft.UI.Xaml.Controls.WebView2";
        }
        return null;
    }

    /// <summary>Waits for an element by AutomationId (or Name when <paramref name="byName"/>).</summary>
    public AutomationElement Find(string id, bool byName = false, AutomationElement? root = null, double seconds = 20)
    {
        var cond = byName ? By.ByName(id) : By.ByAutomationId(id);
        var found = Retry.WhileNull(() => First(cond, root), TimeSpan.FromSeconds(seconds), TimeSpan.FromMilliseconds(200)).Result;
        if (found is not null) return found;
        var shot = Shot("failure-" + id);
        var ids = string.Join(", ", (root ?? Window).FindAllDescendants().Select(e => { try { return e.Properties.AutomationId.ValueOrDefault + "/" + e.Properties.Name.ValueOrDefault; } catch { return "?"; } })
            .Where(x => x != "/").Take(80));
        throw new InvalidOperationException($"not found: {id} (screenshot {shot}; window '{Window.Title}' has: {ids})");
    }

    public AutomationElement? TryFind(string id, bool byName = false, AutomationElement? root = null, double seconds = 3) =>
        Retry.WhileNull(() => First(byName ? By.ByName(id) : By.ByAutomationId(id), root), TimeSpan.FromSeconds(seconds), TimeSpan.FromMilliseconds(200)).Result;

    /// <summary>Another top-level window of the app (compose, settings), by title prefix.</summary>
    public Window FindWindow(string titleStartsWith, double seconds = 20)
    {
        // The settings open in the main window.
        if (titleStartsWith != "Settings") return OwnWindow(titleStartsWith, seconds);
        Find("settings-nav", seconds: seconds);
        return Window;
    }

    /// <summary>Leaves the settings, back to the mail.</summary>
    public void CloseSettings()
    {
        Window.SetForeground();
        FlaUI.Core.Input.Keyboard.TypeSimultaneously(FlaUI.Core.WindowsAPI.VirtualKeyShort.CONTROL, FlaUI.Core.WindowsAPI.VirtualKeyShort.KEY_W);
        Retry.WhileNotNull(() => Window.FindFirstDescendant(By.ByAutomationId("settings-nav")), TimeSpan.FromSeconds(10));
    }

    private Window OwnWindow(string titleStartsWith, double seconds) =>
        Retry.WhileNull(() => _app.GetAllTopLevelWindows(Automation).FirstOrDefault(w => w.Title.StartsWith(titleStartsWith, StringComparison.Ordinal)),
            TimeSpan.FromSeconds(seconds), TimeSpan.FromMilliseconds(250)).Result ?? throw new InvalidOperationException("no window " + titleStartsWith);

    /// <summary>Another top-level window of the app that matches <paramref name="match"/> (the main window excluded).</summary>
    public Window FindWindowWhere(Func<Window, bool> match, double seconds = 20) =>
        Retry.WhileNull(() => _app.GetAllTopLevelWindows(Automation).FirstOrDefault(w => w.Properties.NativeWindowHandle.ValueOrDefault != Window.Properties.NativeWindowHandle.ValueOrDefault && match(w)),
            TimeSpan.FromSeconds(seconds), TimeSpan.FromMilliseconds(250)).Result ?? throw new InvalidOperationException("no such window");

    /// <summary>Top-level windows of the app right now (titles), for checks that one closed.</summary>
    public IReadOnlyList<string> WindowTitles() => _app.GetAllTopLevelWindows(Automation).Select(w => w.Title).ToList();

    /// <summary>The first element whose name contains <paramref name="text"/>.</summary>
    public AutomationElement? TryFindText(string text, AutomationElement? root = null, double seconds = 3) =>
        Retry.WhileNull(() => (root ?? Window).FindFirstDescendant(By.ByName(text, FlaUI.Core.Definitions.PropertyConditionFlags.MatchSubstring)), TimeSpan.FromSeconds(seconds), TimeSpan.FromMilliseconds(200)).Result;

    public void Click(string id, bool byName = false) => Find(id, byName).Click();

    public static void Keys(params FlaUI.Core.WindowsAPI.VirtualKeyShort[] keys) => Keyboard.TypeSimultaneously(keys);

    public static void Type(string text) => Keyboard.Type(text);

    public static void Wait(int ms) => Thread.Sleep(ms);

    [System.Runtime.InteropServices.DllImport("user32.dll")]
    private static extern void mouse_event(uint flags, int dx, int dy, uint data, nuint extra);

    [System.Runtime.InteropServices.DllImport("user32.dll")]
    private static extern int GetSystemMetrics(int index);

    /// <summary>Moves the pointer there and says so to the window: setting the position alone is silent on a PC without a mouse.</summary>
    public static void Point(System.Drawing.Point to)
    {
        // Absolute positions run from 0 to 65535 over the screen.
        void Send(int x, int y) => mouse_event(0x8001, (int)((x + 0.5) * 65536 / GetSystemMetrics(0)), (int)((y + 0.5) * 65536 / GetSystemMetrics(1)), 0, 0);
        Send(to.X + 2, to.Y);
        Thread.Sleep(15);
        Send(to.X, to.Y);
    }

    /// <summary>Saves a PNG of the window (or another window) as &lt;name&gt;-&lt;theme&gt;.png in the screenshot folder.</summary>
    public string Shot(string name, Window? w = null)
    {
        w ??= Window;
        w.SetForeground();
        Thread.Sleep(600);
        var path = Path.Combine(Shots, $"{name}-{Theme}.png");
        Capture.Element(w).ToFile(path);
        return path;
    }

    public void Dispose()
    {
        try
        {
            _app.Close();
            if (!_app.WaitWhileMainHandleIsMissing(TimeSpan.Zero)) { }
            _app.WaitWhileBusy(TimeSpan.FromSeconds(2));
            Thread.Sleep(1500);
            if (!_app.HasExited) _app.Kill();
            // The next test's app would hand over to this one while it is still going away.
            using var p = Process.GetProcessById(_app.ProcessId);
            if (!p.WaitForExit(20_000)) Console.WriteLine($"ui test: Postern {p.Id} is still running after Kill");
        }
        catch (Exception)
        {
            // already gone
        }
        _app.Dispose();
        Automation.Dispose();
    }
}
