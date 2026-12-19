using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Documents;
using Postern.Core.Settings;
using Postern.Core.Localization;

namespace Postern.App.Views.Settings;

/// <summary>
/// Controls of the account/device settings pages (Appearance, Reading &amp; sending, Notifications,
/// Keyboard shortcuts, AI assist) that follow the settings: built once, then brought up to date in
/// place when the settings change (saved here, put back after a failed save, or changed elsewhere),
/// so focus and scroll position stay where they are.
/// </summary>
internal sealed class LiveSettings
{
    private readonly List<Action> _refresh = [];

    public void Add(Action refresh) => _refresh.Add(refresh);

    public void Refresh()
    {
        foreach (var r in _refresh) r();
    }

    /// <summary>A drop-down that saves on change and follows the setting without saving again.</summary>
    public ComboBox Choice(IReadOnlyList<(string Value, string Label)> items, Func<string> get, Action<string> set, string name, string? id = null, double minWidth = 200)
    {
        var c = new ComboBox { MinWidth = minWidth };
        foreach (var (_, label) in items) c.Items.Add(label);
        int Index()
        {
            var v = get();
            for (var i = 0; i < items.Count; i++) if (items[i].Value == v) return i;
            return -1;
        }
        var quiet = false;
        c.SelectedIndex = Index();
        AutomationProperties.SetName(c, name);
        if (id is not null) AutomationProperties.SetAutomationId(c, id);
        c.SelectionChanged += (s, e) =>
        {
            if (quiet || c.SelectedIndex < 0) return;
            var v = items[c.SelectedIndex].Value;
            if (v != get()) set(v);
        };
        Add(() =>
        {
            var i = Index();
            if (c.SelectedIndex == i) return;
            quiet = true;
            c.SelectedIndex = i;
            quiet = false;
        });
        return c;
    }

    /// <summary>A time ("HH:MM") that saves on change and follows the setting; <paramref name="clock"/> is the 12/24-hour clock to show.</summary>
    public TimePicker Time(Func<string> get, Action<string> set, Func<string> clock, string name, string id)
    {
        static TimeSpan Span(string hhmm) => SettingsValidation.IsTime(hhmm) ? new(int.Parse(hhmm[..2]), int.Parse(hhmm[3..]), 0) : new(8, 0, 0);
        var tp = new TimePicker { MinuteIncrement = 5, ClockIdentifier = clock(), SelectedTime = Span(get()), MinWidth = 0 };
        SettingsUi.WithId(tp, id, name);
        var quiet = false;
        tp.SelectedTimeChanged += (s, e) =>
        {
            if (quiet || e.NewTime is not { } t) return;
            var v = $"{t.Hours:00}:{t.Minutes:00}";
            if (SettingsValidation.IsTime(v) && v != get()) set(v);
        };
        Add(() =>
        {
            var want = Span(get());
            var c = clock();
            if (tp.SelectedTime == want && tp.ClockIdentifier == c) return;
            quiet = true;
            tp.ClockIdentifier = c;
            tp.SelectedTime = want;
            quiet = false;
        });
        return tp;
    }

    /// <summary>A switch that saves on change and follows the setting.</summary>
    public ToggleSwitch Switch(Func<bool> get, Action<bool> set, string name, string? id = null)
    {
        var t = SettingsUi.Toggle(get(), set, name, id);
        Add(() => SettingsUi.SetQuietly(t, get()));
        return t;
    }

    /// <summary>Secondary text that follows the settings.</summary>
    public TextBlock Caption(Func<string> text)
    {
        var t = SettingsUi.Caption(text());
        Add(() => t.Text = text());
        return t;
    }

    /// <summary>Shows the element only while <paramref name="when"/> holds.</summary>
    public T Visible<T>(T e, Func<bool> when) where T : UIElement
    {
        e.Visibility = when() ? Visibility.Visible : Visibility.Collapsed;
        Add(() => e.Visibility = when() ? Visibility.Visible : Visibility.Collapsed);
        return e;
    }
}

/// <summary>Reading the settings objects and small pieces shared by these pages.</summary>
internal static class GeneralUi
{
    public static int Int(JsonObject o, string key, int fallback)
    {
        if (o[key] is not JsonValue v) return fallback;
        if (v.TryGetValue<int>(out var i)) return i;
        if (v.TryGetValue<double>(out var d)) return (int)d;
        return fallback;
    }

    public static Dictionary<string, string> StringMap(JsonObject o, string key)
    {
        var m = new Dictionary<string, string>();
        if (o[key] is JsonObject obj)
            foreach (var (k, v) in obj)
                if (v is JsonValue jv && jv.TryGetValue<string>(out var s)) m[k] = s;
        return m;
    }

    /// <summary>Caption text with a link at the end ("… Choose the tabs").</summary>
    public static TextBlock CaptionWithLink(string text, string link, Action onClick, string? id = null)
    {
        var t = SettingsUi.Caption("");
        t.Inlines.Add(new Run { Text = text + " " });
        var h = new Hyperlink();
        h.Inlines.Add(new Run { Text = link });
        h.Click += (s, e) => onClick();
        if (id is not null) AutomationProperties.SetAutomationId(h, id);
        t.Inlines.Add(h);
        return t;
    }

    /// <summary>Keys as key caps ("Ctrl" "K"; "G" then "I"), named for screen readers as "Ctrl+K".</summary>
    public static StackPanel Keys(string keys, string? id = null)
    {
        var sp = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 4, VerticalAlignment = VerticalAlignment.Center };
        var steps = ShortcutModel.Format(keys);
        for (var i = 0; i < steps.Count; i++)
        {
            if (i > 0)
            {
                var then = SettingsUi.Caption(Loc.Get("AppearanceLive_KeysThen"));
                then.VerticalAlignment = VerticalAlignment.Center;
                then.Margin = new Thickness(2, 0, 2, 0);
                sp.Children.Add(then);
            }
            foreach (var k in steps[i]) sp.Children.Add(Cap(k));
        }
        AutomationProperties.SetName(sp, keys.Length == 0 ? Loc.Get("AppearanceLive_KeysNone") : ShortcutModel.Display(keys));
        if (id is not null) AutomationProperties.SetAutomationId(sp, id);
        return sp;
    }

    private static Border Cap(string key) => new()
    {
        Background = SettingsUi.Res("ControlFillColorSecondaryBrush"),
        BorderBrush = SettingsUi.Res("ControlStrokeColorDefaultBrush"),
        BorderThickness = new Thickness(1, 1, 1, 2),
        CornerRadius = new CornerRadius(4),
        Padding = new Thickness(7, 1, 7, 2),
        MinWidth = 26,
        VerticalAlignment = VerticalAlignment.Center,
        Child = new TextBlock { Text = key, FontSize = 12, HorizontalAlignment = HorizontalAlignment.Center, Foreground = SettingsUi.Res("TextFillColorPrimaryBrush") },
    };
}
