using System.Runtime.InteropServices;
using Microsoft.UI.Input;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Input;
using Postern.Core.Localization;
using Postern.Core.Settings;
using Windows.System;
using Windows.UI.Core;

namespace Postern.App.Views.Settings;

/// <summary>
/// Records a shortcut (web: General.tsx Recorder). Any key can start a two-key sequence; keys already
/// used by another action are refused with the reason, and recording goes on until free keys are
/// pressed or Esc (or Cancel) stops it.
/// </summary>
internal static class ShortcutRecorderDialog
{
    [DllImport("user32.dll")]
    private static extern uint MapVirtualKeyW(uint code, uint mapType);

    private const uint MapVkToChar = 2;

    internal static readonly Dictionary<VirtualKey, string> Named = new()
    {
        [VirtualKey.Enter] = "enter", [VirtualKey.Escape] = "escape", [VirtualKey.Tab] = "tab", [VirtualKey.Back] = "backspace",
        [VirtualKey.Delete] = "delete", [VirtualKey.Space] = " ", [VirtualKey.Up] = "arrowup", [VirtualKey.Down] = "arrowdown",
        [VirtualKey.Left] = "arrowleft", [VirtualKey.Right] = "arrowright", [VirtualKey.Home] = "home", [VirtualKey.End] = "end",
        [VirtualKey.PageUp] = "pageup", [VirtualKey.PageDown] = "pagedown", [VirtualKey.Insert] = "insert",
    };

    internal static readonly HashSet<VirtualKey> Modifiers =
    [
        VirtualKey.Control, VirtualKey.LeftControl, VirtualKey.RightControl, VirtualKey.Shift, VirtualKey.LeftShift, VirtualKey.RightShift,
        VirtualKey.Menu, VirtualKey.LeftMenu, VirtualKey.RightMenu, VirtualKey.LeftWindows, VirtualKey.RightWindows, VirtualKey.CapitalLock,
        VirtualKey.NumberKeyLock, VirtualKey.Scroll,
    ];

    internal static bool Down(VirtualKey k) => InputKeyboardSource.GetKeyStateForCurrentThread(k).HasFlag(CoreVirtualKeyStates.Down);

    /// <summary>The name of a key pressed together with Ctrl or Alt (from the keyboard layout), or null.</summary>
    internal static string? KeyName(VirtualKey vk)
    {
        if (Named.TryGetValue(vk, out var n)) return n;
        if (vk is >= VirtualKey.F1 and <= VirtualKey.F24) return "f" + ((int)vk - (int)VirtualKey.F1 + 1);
        if (vk is >= VirtualKey.A and <= VirtualKey.Z) return ((char)('a' + (vk - VirtualKey.A))).ToString();
        if (vk is >= VirtualKey.Number0 and <= VirtualKey.Number9) return ((char)('0' + (vk - VirtualKey.Number0))).ToString();
        if (vk is >= VirtualKey.NumberPad0 and <= VirtualKey.NumberPad9) return ((char)('0' + (vk - VirtualKey.NumberPad0))).ToString();
        var ch = MapVirtualKeyW((uint)vk, MapVkToChar);
        if (ch == 0 || (ch & 0x80000000) != 0) return null;
        var c = (char)(ch & 0xFFFF);
        return char.IsControl(c) ? null : c.ToString().ToLowerInvariant();
    }

    /// <summary>Records keys for action <paramref name="id"/>; returns the combo, or null when cancelled.</summary>
    public static async Task<string?> RecordAsync(SettingsContext ctx, string id, IReadOnlyDictionary<string, string> custom)
    {
        string? first = null;
        string? result = null;
        DispatcherTimer? timer = null;

        var keysView = new ContentControl { IsTabStop = false, HorizontalAlignment = HorizontalAlignment.Center };
        var status = new TextBlock { TextWrapping = TextWrapping.Wrap, TextAlignment = TextAlignment.Center, HorizontalAlignment = HorizontalAlignment.Center, Style = SettingsUi.StyleRes("BodyTextBlockStyle") };
        AutomationProperties.SetAutomationId(status, "shortcuts-recorder-status");
        AutomationProperties.SetLiveSetting(status, Microsoft.UI.Xaml.Automation.Peers.AutomationLiveSetting.Assertive);
        var inner = new StackPanel { Spacing = 10, VerticalAlignment = VerticalAlignment.Center, HorizontalAlignment = HorizontalAlignment.Center };
        inner.Children.Add(keysView);
        inner.Children.Add(status);
        var surface = new Border
        {
            Child = inner,
            MinHeight = 110,
            Padding = new Thickness(16),
            CornerRadius = new CornerRadius(8),
            BorderThickness = new Thickness(1),
            BorderBrush = SettingsUi.Res("ControlStrokeColorDefaultBrush"),
            Background = SettingsUi.Res("ControlFillColorSecondaryBrush"),
        };
        var catcher = new UserControl { Content = surface, IsTabStop = true, UseSystemFocusVisuals = true };
        AutomationProperties.SetName(catcher, Loc.Get("Shortcuts_PressKeys"));
        AutomationProperties.SetAutomationId(catcher, "shortcuts-recorder-keys");

        var d = new ContentDialog
        {
            Title = ShortcutModel.Label(id),
            Content = catcher,
            CloseButtonText = Loc.Get("SettingsUi_Cancel"),
            DefaultButton = ContentDialogButton.None,
        };
        AutomationProperties.SetAutomationId(d, "shortcuts-recorder");

        void Show(string? keys, string text, bool clash)
        {
            keysView.Content = keys is null ? null : GeneralUi.Keys(keys);
            keysView.Visibility = keys is null ? Visibility.Collapsed : Visibility.Visible;
            status.Text = text;
            status.Foreground = clash ? SettingsUi.Res("SystemFillColorCriticalBrush") : SettingsUi.Res("TextFillColorPrimaryBrush");
            AutomationProperties.SetName(catcher, keys is null ? text : $"{ShortcutModel.Display(keys)} {text}");
        }

        void Finish(string keys)
        {
            timer?.Stop();
            first = null;
            var other = ShortcutModel.FindConflict(id, keys, custom, ShortcutModel.SetOf(ctx.A("shortcuts", "default")));
            if (other is not null)
            {
                Show(keys, Loc.Format("Shortcuts_UsedBy", ShortcutModel.Label(other)), true);
                return;
            }
            result = keys;
            d.Hide();
        }

        void Step(string combo)
        {
            timer?.Stop();
            var step = ShortcutModel.Record(first, combo);
            switch (step.Kind)
            {
                case "cancel":
                    d.Hide();
                    break;
                case "done":
                    Finish(step.Keys!);
                    break;
                default:
                    first = step.First;
                    Show(first, Loc.Get("Shortcuts_Then"), false);
                    // No second key: the first one alone is the shortcut.
                    timer = new DispatcherTimer { Interval = TimeSpan.FromMilliseconds(900) };
                    timer.Tick += (s, e) =>
                    {
                        timer.Stop();
                        if (first is { } f) Finish(f);
                    };
                    timer.Start();
                    break;
            }
        }

        d.PreviewKeyDown += (s, e) =>
        {
            var vk = e.Key;
            if (Modifiers.Contains(vk))
            {
                e.Handled = true;
                return;
            }
            var ctrl = Down(VirtualKey.Control);
            var alt = Down(VirtualKey.Menu);
            var shift = Down(VirtualKey.Shift);
            var altGr = ctrl && alt;
            // Named keys (Enter, Esc, arrows, F-keys…) and keys pressed with Ctrl or Alt are read here;
            // typed characters arrive in CharacterReceived (that gives "#" for Shift+3 on any layout).
            if (Named.ContainsKey(vk) || vk is >= VirtualKey.F1 and <= VirtualKey.F24 || ((ctrl || alt) && !altGr))
            {
                e.Handled = true;
                if (KeyName(vk) is { } name) Step(ShortcutModel.Combo(name, ctrl, alt, shift));
            }
        };
        d.CharacterReceived += (s, e) =>
        {
            var c = e.Character;
            if (char.IsControl(c) || char.IsWhiteSpace(c) || char.IsSurrogate(c)) return;
            var ctrl = Down(VirtualKey.Control);
            var alt = Down(VirtualKey.Menu);
            if ((ctrl || alt) && !(ctrl && alt)) return;
            e.Handled = true;
            Step(ShortcutModel.Combo(c.ToString(), ctrl, alt, Down(VirtualKey.Shift), altGr: ctrl && alt));
        };
        d.Opened += (s, e) => catcher.Focus(FocusState.Programmatic);
        d.Closed += (s, e) => timer?.Stop();

        Show(null, Loc.Get("Shortcuts_PressKeys"), false);
        await ctx.ShowDialogAsync(d);
        return result;
    }
}
