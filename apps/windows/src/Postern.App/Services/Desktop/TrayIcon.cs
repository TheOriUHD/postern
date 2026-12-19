using System.Runtime.InteropServices;
using static Postern.App.Services.Desktop.Native;
using Postern.Core.Localization;

namespace Postern.App.Services.Desktop;

/// <summary>
/// Postern's icon in the notification area (Shell_NotifyIcon), shown while "Keep running in the
/// background" is on: a click opens the window, the menu has Open Postern, New message and Quit.
/// It owns a hidden window for the icon's messages, and adds the icon again when Explorer restarts.
/// Must be created and used on the UI thread.
/// </summary>
public sealed class TrayIcon : IDisposable
{
    private const int CallbackMessage = WM_APP + 1;
    private const uint IdOpen = 1, IdCompose = 2, IdQuit = 3, IdUpdate = 4;
    private static int _classCount;

    private readonly WndProc _proc; // kept alive: Windows calls it
    private readonly nint _hwnd;
    private readonly uint _taskbarCreated;
    private nint _icon;
    private bool _shown;
    private string _tip = "Postern";

    public event Action? OpenRequested;
    public event Action? ComposeRequested;
    public event Action? QuitRequested;
    public event Action? UpdateRequested;

    /// <summary>A downloaded update waits: the menu offers Loc.Get("Tray_RestartToUpdate").</summary>
    public bool UpdateReady { get; set; }

    public TrayIcon()
    {
        _proc = WindowProc;
        var cls = "PosternTray" + Interlocked.Increment(ref _classCount);
        var wc = new WNDCLASSEX
        {
            cbSize = Marshal.SizeOf<WNDCLASSEX>(),
            lpfnWndProc = Marshal.GetFunctionPointerForDelegate(_proc),
            hInstance = GetModuleHandle(null),
            lpszClassName = cls,
        };
        RegisterClassEx(ref wc);
        // A hidden top-level window (not message-only): it gets the "TaskbarCreated" broadcast.
        _hwnd = CreateWindowEx(0, cls, "Postern tray", 0, 0, 0, 0, 0, 0, 0, wc.hInstance, 0);
        _taskbarCreated = RegisterWindowMessage("TaskbarCreated");
        var path = Path.Combine(AppContext.BaseDirectory, "Assets", "Postern.ico");
        _icon = LoadImage(0, path, IMAGE_ICON, GetSystemMetrics(SM_CXSMICON), GetSystemMetrics(SM_CYSMICON), LR_LOADFROMFILE);
    }

    public bool IsShown => _shown;

    public void Show()
    {
        if (_shown || _hwnd == 0) return;
        var d = Data(NIF_MESSAGE | NIF_ICON | NIF_TIP | NIF_SHOWTIP);
        _shown = Shell_NotifyIcon(NIM_ADD, ref d);
        d.uVersion = NOTIFYICON_VERSION_4;
        Shell_NotifyIcon(NIM_SETVERSION, ref d);
        Log.Info("tray: icon " + (_shown ? "shown" : "could not be added"));
    }

    public void Hide()
    {
        if (!_shown) return;
        var d = Data(0);
        Shell_NotifyIcon(NIM_DELETE, ref d);
        _shown = false;
        Log.Info("tray: icon removed");
    }

    public void SetTooltip(string tip)
    {
        _tip = tip.Length > 127 ? tip[..127] : tip;
        if (!_shown) return;
        var d = Data(NIF_TIP | NIF_SHOWTIP);
        Shell_NotifyIcon(NIM_MODIFY, ref d);
    }

    private NOTIFYICONDATA Data(int flags) => new()
    {
        cbSize = Marshal.SizeOf<NOTIFYICONDATA>(),
        hWnd = _hwnd,
        uID = 1,
        uFlags = flags,
        uCallbackMessage = CallbackMessage,
        hIcon = _icon,
        szTip = _tip,
        szInfo = "",
        szInfoTitle = "",
    };

    private nint WindowProc(nint hwnd, uint msg, nint wParam, nint lParam)
    {
        if (msg == CallbackMessage)
        {
            var ev = (int)(lParam & 0xFFFF);
            switch (ev)
            {
                case WM_LBUTTONUP:
                case NIN_SELECT:
                case NIN_KEYSELECT:
                    OpenRequested?.Invoke();
                    break;
                case WM_CONTEXTMENU:
                case WM_RBUTTONUP:
                    ShowMenu();
                    break;
            }
            return 0;
        }
        if (msg == _taskbarCreated && _taskbarCreated != 0 && _shown)
        {
            // Explorer restarted: the icon is gone; add it again.
            _shown = false;
            Show();
            return 0;
        }
        return DefWindowProc(hwnd, msg, wParam, lParam);
    }

    private void ShowMenu()
    {
        var menu = CreatePopupMenu();
        AppendMenu(menu, MF_STRING, IdOpen, Loc.Get("Tray_Open"));
        AppendMenu(menu, MF_STRING, IdCompose, Loc.Get("Tray_NewMessage"));
        AppendMenu(menu, MF_SEPARATOR, 0, null);
        if (UpdateReady) AppendMenu(menu, MF_STRING, IdUpdate, Loc.Get("Tray_RestartToUpdate"));
        AppendMenu(menu, MF_STRING, IdQuit, Loc.Get("Tray_Quit"));
        SetMenuDefaultItem(menu, IdOpen, 0);
        GetCursorPos(out var p);
        // The menu closes when clicked elsewhere only if its owner is the foreground window.
        SetForegroundWindow(_hwnd);
        var cmd = (uint)TrackPopupMenuEx(menu, TPM_RETURNCMD | TPM_RIGHTBUTTON | TPM_BOTTOMALIGN | TPM_RIGHTALIGN, p.X, p.Y, _hwnd, 0);
        PostMessage(_hwnd, WM_NULL, 0, 0);
        DestroyMenu(menu);
        switch (cmd)
        {
            case IdOpen: OpenRequested?.Invoke(); break;
            case IdCompose: ComposeRequested?.Invoke(); break;
            case IdQuit: QuitRequested?.Invoke(); break;
            case IdUpdate: UpdateRequested?.Invoke(); break;
        }
    }

    public void Dispose()
    {
        Hide();
        if (_icon != 0) DestroyIcon(_icon);
        _icon = 0;
        if (_hwnd != 0) DestroyWindow(_hwnd);
    }
}
