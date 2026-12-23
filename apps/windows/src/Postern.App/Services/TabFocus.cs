using System.Runtime.InteropServices;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Input;
using Windows.Foundation;

namespace Postern.App.Services;

/// <summary>
/// Focus rectangles only while the user moves around with Tab (the Mac's Support/TabFocus). WinUI
/// draws them after any key, also on focus moved by code. Tab and Shift+Tab turn them on; arrows,
/// Enter and Space keep things as they are; any other key and any press of the pointer turn them
/// off. Where the focus goes never changes: an element focused while off just has no rectangle
/// (its FocusVisual thicknesses are zero until Tab turns them on again).
///
/// Input is read with a message hook on the UI thread and focus with FocusManager's app-wide
/// events, so every window, flyout and dialog is covered without attaching to each.
/// </summary>
public static class TabFocus
{
    private sealed record Saved(object Primary, object Secondary);

    private static readonly DependencyProperty SavedProperty =
        DependencyProperty.RegisterAttached("Saved", typeof(object), typeof(TabFocus), new PropertyMetadata(null));

    /// <summary>The focused element of each window (and of popups outside one).</summary>
    private static readonly List<FrameworkElement> Focused = [];

    private static readonly HashSet<FrameworkElement> Nudged = [];

    private static HookProc? _proc;
    private static bool _active;

    /// <summary>Call once, on the UI thread.</summary>
    public static void Start()
    {
        if (_proc is not null) return;
        _proc = OnMessage;
        if (SetWindowsHookExW(WhGetMessage, _proc, 0, GetCurrentThreadId()) == 0)
        {
            Log.Info("focus: no input hook, focus rectangles stay as Windows draws them");
            return;
        }
        // GettingFocus comes before the rectangle is drawn; GotFocus catches a redirected focus.
        FocusManager.GettingFocus += (_, e) =>
        {
            if (e.FocusState == FocusState.Pointer) Set(false);
            Track(e.NewFocusedElement);
        };
        FocusManager.GotFocus += (_, e) => Track(e.NewFocusedElement);
    }

    private static void Track(DependencyObject? focused)
    {
        if (focused is not FrameworkElement el) return;
        Focused.RemoveAll(x => x.XamlRoot is null || Equals(x.XamlRoot, el.XamlRoot));
        Focused.Add(el);
        Apply(el);
    }

    private static void Set(bool active)
    {
        if (active == _active) return;
        _active = active;
        foreach (var el in Focused)
        {
            Apply(el);
            Repaint(el);
        }
    }

    /// <summary>A new thickness alone draws nothing while the focus stays put. A margin that
    /// changes, and changes back a few frames later, does (at once it does not).</summary>
    private static void Repaint(FrameworkElement el)
    {
        if (!Nudged.Add(el)) return;
        var property = FrameworkElement.FocusVisualMarginProperty;
        var local = el.ReadLocalValue(property);
        var m = el.FocusVisualMargin;
        el.FocusVisualMargin = new Thickness(m.Left + 1, m.Top, m.Right, m.Bottom);
        var timer = el.DispatcherQueue.CreateTimer();
        timer.Interval = TimeSpan.FromMilliseconds(50);
        timer.IsRepeating = false;
        timer.Tick += (_, _) =>
        {
            Restore(el, property, local);
            Nudged.Remove(el);
        };
        timer.Start();
    }

    private static void Apply(FrameworkElement el)
    {
        var saved = el.GetValue(SavedProperty) as Saved;
        if (_active)
        {
            if (saved is null) return;
            Restore(el, FrameworkElement.FocusVisualPrimaryThicknessProperty, saved.Primary);
            Restore(el, FrameworkElement.FocusVisualSecondaryThicknessProperty, saved.Secondary);
            el.ClearValue(SavedProperty);
        }
        else if (saved is null)
        {
            el.SetValue(SavedProperty, new Saved(
                el.ReadLocalValue(FrameworkElement.FocusVisualPrimaryThicknessProperty),
                el.ReadLocalValue(FrameworkElement.FocusVisualSecondaryThicknessProperty)));
            el.FocusVisualPrimaryThickness = new Thickness(0);
            el.FocusVisualSecondaryThickness = new Thickness(0);
        }
    }

    /// <summary>Back to the element's own local value, or to what its style says.</summary>
    private static void Restore(FrameworkElement el, DependencyProperty property, object local)
    {
        if (local is Thickness t) el.SetValue(property, t);
        else el.ClearValue(property);
    }

    private static nint OnMessage(int code, nint wParam, nint lParam)
    {
        // Only as the message leaves the queue (PM_REMOVE), before it is dispatched to XAML.
        if (code >= 0 && wParam == PmRemove)
        {
            try
            {
                var m = Marshal.PtrToStructure<Msg>(lParam);
                switch (m.Message)
                {
                    case WmKeyDown or WmSysKeyDown:
                        OnKey((int)m.WParam);
                        break;
                    case WmPointerDown or WmNcPointerDown or WmLButtonDown or WmRButtonDown or WmMButtonDown
                        or WmXButtonDown or WmNcLButtonDown or WmNcRButtonDown:
                        Set(false);
                        break;
                }
            }
            catch (Exception e)
            {
                // Nothing may be thrown into the message loop.
                Log.Info("focus: " + e.Message);
            }
        }
        return CallNextHookEx(0, code, wParam, lParam);
    }

    private static void OnKey(int key)
    {
        switch (key)
        {
            case VkTab:
                // Ctrl+Tab and Alt+Tab are commands: they change nothing.
                if (!Down(VkControl) && !Down(VkMenu)) Set(true);
                break;
            // Enter, Space and the arrows work on what Tab reached; a modifier alone (Shift before Tab) says nothing.
            case VkReturn or VkSpace or VkLeft or VkUp or VkRight or VkDown
                or VkShift or VkControl or VkMenu or VkLWin or VkRWin:
                break;
            default:
                Set(false);
                break;
        }
    }

    private static bool Down(int key) => GetKeyState(key) < 0;

    private const int WhGetMessage = 3;
    private const nint PmRemove = 1;
    private const uint WmNcLButtonDown = 0xA1, WmNcRButtonDown = 0xA4, WmKeyDown = 0x100, WmSysKeyDown = 0x104,
        WmLButtonDown = 0x201, WmRButtonDown = 0x204, WmMButtonDown = 0x207, WmXButtonDown = 0x20B,
        WmNcPointerDown = 0x242, WmPointerDown = 0x246;
    private const int VkTab = 0x09, VkReturn = 0x0D, VkShift = 0x10, VkControl = 0x11, VkMenu = 0x12, VkSpace = 0x20,
        VkLeft = 0x25, VkUp = 0x26, VkRight = 0x27, VkDown = 0x28, VkLWin = 0x5B, VkRWin = 0x5C;

    private delegate nint HookProc(int code, nint wParam, nint lParam);

    [StructLayout(LayoutKind.Sequential)]
    private struct Msg
    {
        public nint Hwnd;
        public uint Message;
        public nint WParam;
        public nint LParam;
        public uint Time;
        public int X;
        public int Y;
    }

    [DllImport("user32.dll")]
    private static extern nint SetWindowsHookExW(int id, HookProc proc, nint module, uint thread);

    [DllImport("user32.dll")]
    private static extern nint CallNextHookEx(nint hook, int code, nint wParam, nint lParam);

    [DllImport("user32.dll")]
    private static extern short GetKeyState(int key);

    [DllImport("kernel32.dll")]
    private static extern uint GetCurrentThreadId();
}
