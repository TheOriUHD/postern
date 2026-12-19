using System.Runtime.InteropServices;
using static Postern.App.Services.Desktop.Native;

namespace Postern.App.Services.Desktop;

/// <summary>
/// Postern's windows as a whole, for App Lock, screen-capture exclusion and the global shortcut.
/// A hidden top-level window receives the shortcut (RegisterHotKey), Windows locking
/// (WTSRegisterSessionNotification) and sleep (WM_POWERBROADCAST); WinEvent hooks report which app
/// is in front and every window of this process as it appears. Created and used on the UI thread
/// (its messages and hooks run on that thread's message loop).
/// </summary>
public sealed class DesktopGuard : IDisposable
{
    private const int HotkeyId = 0x504E; // "PN"
    private static int _classCount;

    private readonly WndProc _proc; // kept alive: Windows calls them
    private readonly WinEventProc _foregroundProc, _showProc;
    private readonly nint _hwnd, _foregroundHook, _showHook;
    private readonly uint _pid = (uint)Environment.ProcessId;
    private readonly List<nint> _hidden = [];
    private bool _hotkey;
    private bool _excludeFromCapture;
    private nint _keepVisible;
    private bool _hiding;

    /// <summary>The global "New message" shortcut was pressed.</summary>
    public event Action? HotkeyPressed;
    /// <summary>Windows locked, or the computer goes to sleep.</summary>
    public event Action? SessionLocking;
    /// <summary>Another app came to the front (false) or one of Postern's windows did (true).</summary>
    public event Action<bool>? ForegroundChanged;

    public DesktopGuard()
    {
        _proc = WindowProc;
        var cls = "PosternGuard" + Interlocked.Increment(ref _classCount);
        var wc = new WNDCLASSEX
        {
            cbSize = Marshal.SizeOf<WNDCLASSEX>(),
            lpfnWndProc = Marshal.GetFunctionPointerForDelegate(_proc),
            hInstance = GetModuleHandle(null),
            lpszClassName = cls,
        };
        RegisterClassEx(ref wc);
        // Hidden and top-level (not message-only): sleep notices are only broadcast to top-level windows.
        _hwnd = CreateWindowEx(0, cls, "Postern guard", 0, 0, 0, 0, 0, 0, 0, wc.hInstance, 0);
        if (_hwnd != 0 && !WTSRegisterSessionNotification(_hwnd, 0)) Log.Info("guard: no lock notices");
        _foregroundProc = OnForeground;
        _showProc = OnShow;
        _foregroundHook = SetWinEventHook(EVENT_SYSTEM_FOREGROUND, EVENT_SYSTEM_FOREGROUND, 0, _foregroundProc, 0, 0, WINEVENT_OUTOFCONTEXT);
        _showHook = SetWinEventHook(EVENT_OBJECT_SHOW, EVENT_OBJECT_SHOW, 0, _showProc, _pid, 0, WINEVENT_OUTOFCONTEXT);
        Log.Info($"guard: ready (window {(_hwnd != 0 ? "ok" : "missing")}, hooks {(_foregroundHook != 0 ? "ok" : "missing")}/{(_showHook != 0 ? "ok" : "missing")})");
    }

    /// <summary>Whether the window in front belongs to Postern.</summary>
    public bool OursInFront => IsOurs(GetForegroundWindow());

    private bool IsOurs(nint hwnd)
    {
        if (hwnd == 0) return false;
        GetWindowThreadProcessId(hwnd, out var pid);
        return pid == _pid;
    }

    // ───────────────────────────────────── global shortcut ──

    /// <summary>The chosen global shortcut is on but held by another app (Settings says so).</summary>
    public static bool HotkeyTaken { get; private set; }

    /// <summary>Registers (or removes) the global shortcut; false when another app holds it.</summary>
    public bool SetHotkey(bool on, uint modifiers, uint key)
    {
        if (_hotkey)
        {
            UnregisterHotKey(_hwnd, HotkeyId);
            _hotkey = false;
        }
        HotkeyTaken = false;
        if (!on || _hwnd == 0) return true;
        _hotkey = RegisterHotKey(_hwnd, HotkeyId, modifiers | Postern.Core.Desktop.GlobalHotkey.ModNoRepeat, key);
        HotkeyTaken = !_hotkey;
        Log.Info(_hotkey ? "guard: shortcut registered" : $"guard: shortcut taken (error {Marshal.GetLastWin32Error()})");
        return _hotkey;
    }

    // ───────────────────────────────────── screen capture ──

    /// <summary>Leaves every Postern window out of screenshots, recordings and sharing (Windows 10 2004 and later), or lets them back in.</summary>
    public void SetExcludeFromCapture(bool on)
    {
        _excludeFromCapture = on;
        foreach (var w in OurWindows(visibleOnly: false)) Affinity(w);
        Log.Info("guard: screen capture " + (on ? "excluded" : "allowed"));
    }

    private void Affinity(nint hwnd)
    {
        if (hwnd == _hwnd) return;
        if (!SetWindowDisplayAffinity(hwnd, _excludeFromCapture ? WDA_EXCLUDEFROMCAPTURE : WDA_NONE) && _excludeFromCapture)
            Log.Info($"guard: capture affinity refused (error {Marshal.GetLastWin32Error()})");
    }

    // ───────────────────────────────────── locking ──

    /// <summary>Hides every Postern window but <paramref name="keep"/> (the main window, which shows the lock screen).</summary>
    public void HideAllBut(nint keep)
    {
        _keepVisible = keep;
        _hiding = true;
        foreach (var w in OurWindows(visibleOnly: true))
        {
            if (w == keep || w == _hwnd || !IsAppWindow(w)) continue;
            ShowWindow(w, SW_HIDE);
            if (!_hidden.Contains(w)) _hidden.Add(w);
        }
        Log.Info($"guard: {_hidden.Count} window(s) hidden");
    }

    /// <summary>Shows the windows <see cref="HideAllBut"/> hid again (those still there), without taking the focus.</summary>
    public void RestoreHidden()
    {
        _hiding = false;
        foreach (var w in _hidden)
            if (IsWindow(w)) ShowWindow(w, SW_SHOWNA);
        _hidden.Clear();
    }

    /// <summary>A window of Postern's own (compose, conversation, settings, an attachment preview …), not a menu, tooltip or the tray's.</summary>
    private static bool IsAppWindow(nint hwnd)
    {
        var sb = new System.Text.StringBuilder(64);
        if (GetClassName(hwnd, sb, sb.Capacity) <= 0) return false;
        var cls = sb.ToString();
        // The attachment preview's own window (ShellPreviewWindow) shows mail content too.
        return cls == "WinUIDesktopWin32WindowClass" || cls.StartsWith("PosternPreviewHost", StringComparison.Ordinal);
    }

    private List<nint> OurWindows(bool visibleOnly)
    {
        var list = new List<nint>();
        EnumWindows((h, _) =>
        {
            if (IsOurs(h) && (!visibleOnly || IsWindowVisible(h))) list.Add(h);
            return true;
        }, 0);
        return list;
    }

    // ───────────────────────────────────── messages and hooks ──

    private void OnForeground(nint hook, uint ev, nint hwnd, int idObject, int idChild, uint thread, uint time)
    {
        try
        {
            ForegroundChanged?.Invoke(IsOurs(hwnd));
        }
        catch (Exception e)
        {
            Log.Info("guard: foreground: " + e.Message);
        }
    }

    /// <summary>A window of this process appeared: give it the capture setting, and keep it hidden while locked.</summary>
    private void OnShow(nint hook, uint ev, nint hwnd, int idObject, int idChild, uint thread, uint time)
    {
        if (idObject != OBJID_WINDOW || idChild != 0 || hwnd == 0 || hwnd == _hwnd) return;
        if (GetAncestor(hwnd, GA_ROOT) != hwnd) return;
        try
        {
            if (_excludeFromCapture) Affinity(hwnd);
            if (_hiding && hwnd != _keepVisible && IsAppWindow(hwnd))
            {
                ShowWindow(hwnd, SW_HIDE);
                if (!_hidden.Contains(hwnd)) _hidden.Add(hwnd);
            }
        }
        catch (Exception e)
        {
            Log.Info("guard: show: " + e.Message);
        }
    }

    private nint WindowProc(nint hwnd, uint msg, nint wParam, nint lParam)
    {
        try
        {
            switch ((int)msg)
            {
                case WM_HOTKEY when (int)wParam == HotkeyId:
                    Log.Info("guard: shortcut pressed");
                    HotkeyPressed?.Invoke();
                    return 0;
                case WM_WTSSESSION_CHANGE when (int)wParam == WTS_SESSION_LOCK:
                    Log.Info("guard: Windows locked");
                    SessionLocking?.Invoke();
                    return 0;
                case WM_POWERBROADCAST when (int)wParam == PBT_APMSUSPEND:
                    Log.Info("guard: going to sleep");
                    SessionLocking?.Invoke();
                    return 1;
            }
        }
        catch (Exception e)
        {
            Log.Info("guard: " + e.Message);
        }
        return DefWindowProc(hwnd, msg, wParam, lParam);
    }

    public void Dispose()
    {
        if (_hotkey) UnregisterHotKey(_hwnd, HotkeyId);
        if (_foregroundHook != 0) UnhookWinEvent(_foregroundHook);
        if (_showHook != 0) UnhookWinEvent(_showHook);
        if (_hwnd != 0)
        {
            WTSUnRegisterSessionNotification(_hwnd);
            DestroyWindow(_hwnd);
        }
    }
}
