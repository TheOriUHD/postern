using System.Runtime.InteropServices;
using Microsoft.UI.Windowing;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using Postern.App.Services;
using Postern.App.Services.Desktop;
using Postern.Core.Localization;
using Windows.Graphics;

namespace Postern.App.Views;

/// <summary>
/// An attachment shown by Windows' own preview handler (Word, Excel, PowerPoint, text … as in
/// Explorer's preview pane), in a window of its own with Open and Save. The handler draws into a
/// plain child window below Postern's bar. AutomationIds: ShellPreviewTitle, ShellPreviewOpen,
/// ShellPreviewSave, ShellPreviewFailed.
/// </summary>
public sealed class ShellPreviewWindow : Window
{
    private const int BarHeight = 48;
    private static int _classCount;
    private static readonly List<ShellPreviewWindow> Open = [];

    private readonly ShellPreview _preview = new();
    private readonly Native.WndProc _proc; // kept alive: Windows calls it
    private readonly nint _hwnd;
    private nint _host;
    private readonly TextBlock _failed = new() { Visibility = Visibility.Collapsed, Margin = new Thickness(24), TextWrapping = TextWrapping.Wrap, HorizontalAlignment = HorizontalAlignment.Center, VerticalAlignment = VerticalAlignment.Center };

    /// <summary>Shows <paramref name="path"/> with <paramref name="handler"/>; Open and Save call back to the mail window.</summary>
    public static void Show(string path, string name, Guid handler, Func<Task> open, Func<Task> save)
    {
        var w = new ShellPreviewWindow(path, name, handler, open, save);
        Open.Add(w);
        w.Activate();
    }

    [DllImport("user32.dll")] private static extern uint GetDpiForWindow(nint hwnd);
    [DllImport("user32.dll")] private static extern bool MoveWindow(nint hwnd, int x, int y, int w, int h, bool repaint);
    [DllImport("user32.dll")] private static extern bool ClientToScreen(nint hwnd, ref Native.POINT p);

    private ShellPreviewWindow(string path, string name, Guid handler, Func<Task> open, Func<Task> save)
    {
        Title = Loc.Format("ShellPreview_WindowTitle", name);
        SystemBackdrop = new MicaBackdrop();
        ExtendsContentIntoTitleBar = true;
        AppWindow.TitleBar.PreferredHeightOption = TitleBarHeightOption.Tall;
        try
        {
            AppWindow.SetIcon(Path.Combine(AppContext.BaseDirectory, "Assets", "Postern.ico"));
        }
        catch
        {
            // no icon in a bare build
        }
        _hwnd = WinRT.Interop.WindowNative.GetWindowHandle(this);
        var scale = Scale;
        AppWindow.Resize(new SizeInt32((int)(980 * scale), (int)(760 * scale)));

        var root = new Grid();
        root.RowDefinitions.Add(new RowDefinition { Height = new GridLength(BarHeight) });
        root.RowDefinitions.Add(new RowDefinition { Height = new GridLength(1, GridUnitType.Star) });
        var bar = new Grid { Padding = new Thickness(16, 0, 0, 0), ColumnSpacing = 8 };
        foreach (var w in new[] { GridLength.Auto, new GridLength(1, GridUnitType.Star), GridLength.Auto, GridLength.Auto, new GridLength(150) })
            bar.ColumnDefinitions.Add(new ColumnDefinition { Width = w });
        var title = new TextBlock { Text = name, VerticalAlignment = VerticalAlignment.Center, TextTrimming = TextTrimming.CharacterEllipsis, Style = Settings.SettingsUi.StyleRes("BodyStrongTextBlockStyle") };
        AutomationProperties.SetAutomationId(title, "ShellPreviewTitle");
        Grid.SetColumn(title, 0);
        bar.Children.Add(title);
        Button Btn(string glyph, string text, string auto, Func<Task> act)
        {
            var c = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 6 };
            c.Children.Add(new FontIcon { Glyph = glyph, FontSize = 14 });
            c.Children.Add(new TextBlock { Text = text });
            var b = new Button { Content = c, VerticalAlignment = VerticalAlignment.Center };
            AutomationProperties.SetAutomationId(b, auto);
            b.Click += async (_, _) => await act();
            return b;
        }
        var openBtn = Btn("\uE8A7", Loc.Get("ShellPreview_Open"), "ShellPreviewOpen", open);
        var saveBtn = Btn("\uE74E", Loc.Get("ShellPreview_Save"), "ShellPreviewSave", save);
        Grid.SetColumn(openBtn, 2);
        Grid.SetColumn(saveBtn, 3);
        bar.Children.Add(openBtn);
        bar.Children.Add(saveBtn);
        root.Children.Add(bar);
        _failed.Text = Loc.Get("ShellPreview_Failed");
        AutomationProperties.SetAutomationId(_failed, "ShellPreviewFailed");
        Grid.SetRow(_failed, 1);
        root.Children.Add(_failed);
        Content = root;
        SetTitleBar(bar);

        _proc = (h, m, w, l) => Native.DefWindowProc(h, m, w, l);
        AppWindow.Changed += (_, e) =>
        {
            if (e.DidSizeChange || e.DidPositionChange || e.DidPresenterChange || e.DidVisibilityChange) Layout();
        };
        Closed += (_, _) =>
        {
            _preview.Dispose();
            if (_host != 0) Native.DestroyWindow(_host);
            Open.Remove(this);
        };
        root.Loaded += (_, _) => Start(handler, path);
    }

    private double Scale => GetDpiForWindow(_hwnd) is var dpi && dpi > 0 ? dpi / 96.0 : 1;

    private (int W, int H, int Top) Area()
    {
        var size = AppWindow.ClientSize;
        var top = (int)Math.Round(BarHeight * Scale);
        return (Math.Max(1, size.Width), Math.Max(1, size.Height - top), top);
    }

    private void Start(Guid handler, string path)
    {
        var cls = "PosternPreviewHost" + Interlocked.Increment(ref _classCount);
        var wc = new Native.WNDCLASSEX
        {
            cbSize = Marshal.SizeOf<Native.WNDCLASSEX>(),
            lpfnWndProc = Marshal.GetFunctionPointerForDelegate(_proc),
            hInstance = Native.GetModuleHandle(null),
            lpszClassName = cls,
        };
        Native.RegisterClassEx(ref wc);
        var (w, h, top) = Area();
        var at = new Native.POINT { X = 0, Y = top };
        ClientToScreen(_hwnd, ref at);
        // A borderless window owned by this one, over its content: a child window would be drawn
        // under the XAML content. Owned, it stays above this window and minimizes and closes with it.
        const int WS_POPUP = unchecked((int)0x80000000), WS_VISIBLE = 0x10000000, WS_CLIPCHILDREN = 0x02000000, WS_EX_TOOLWINDOW = 0x80, WS_EX_NOACTIVATE = 0x08000000;
        _host = Native.CreateWindowEx(WS_EX_TOOLWINDOW | WS_EX_NOACTIVATE, cls, "", WS_POPUP | WS_VISIBLE | WS_CLIPCHILDREN, at.X, at.Y, w, h, _hwnd, 0, wc.hInstance, 0);
        if (_host == 0 || !_preview.Show(handler, path, _host, w, h))
        {
            if (_host != 0) Native.DestroyWindow(_host);
            _host = 0;
            _failed.Visibility = Visibility.Visible;
        }
    }

    private void Layout()
    {
        if (_host == 0) return;
        var (w, h, top) = Area();
        var at = new Native.POINT { X = 0, Y = top };
        ClientToScreen(_hwnd, ref at);
        var shown = AppWindow.IsVisible && AppWindow.Presenter is not OverlappedPresenter { State: OverlappedPresenterState.Minimized };
        Native.ShowWindow(_host, shown ? 8 /* SW_SHOWNA */ : 0 /* SW_HIDE */);
        MoveWindow(_host, at.X, at.Y, w, h, true);
        _preview.Resize(w, h);
    }
}
