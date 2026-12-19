using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Postern.Core.Localization;
using Postern.Core.Settings;

namespace Postern.App.Views.Settings;

/// <summary>
/// Settings → Keyboard shortcuts (web: General.tsx ShortcutSettings): single-key shortcuts on or
/// off, and every action's keys, which can be changed (recorded in a dialog), removed or reset.
/// </summary>
public sealed class ShortcutsPage : SettingsPage
{
    private readonly LiveSettings _live = new();
    private readonly PageBuilder _page;
    private bool _built;

    public ShortcutsPage(SettingsContext ctx) : base(ctx)
    {
        _page = NewPage(Loc.Get("Shortcuts_Title"), Loc.Get("Shortcuts_Description"));
        Hook(() => Ctx.SettingsChanged += OnSettings, () => Ctx.SettingsChanged -= OnSettings);
        if (Ctx.SettingsLoaded) Build();
        else _page.Body.Children.Add(SettingsUi.Spinner());
    }

    private void OnSettings()
    {
        if (!_built)
        {
            if (Ctx.SettingsLoaded) Build();
            return;
        }
        _live.Refresh();
    }

    private Dictionary<string, string> Custom() => GeneralUi.StringMap(Ctx.Account, "customShortcuts");

    /// <summary>Saves one action's keys: a combo, "" (removed) or null (back to the default).</summary>
    private Task SetKeys(string id, string? keys)
    {
        var next = new JsonObject();
        foreach (var (k, v) in Custom()) if (k != id) next[k] = v;
        if (keys is not null) next[id] = keys;
        return Ctx.SetAccountAsync("customShortcuts", next);
    }

    private static string GroupLabel(string group) => group switch
    {
        "Navigation" => Loc.Get("Shortcuts_GroupNavigation"),
        "Conversation" => Loc.Get("Shortcuts_GroupConversation"),
        "Compose" => Loc.Get("Shortcuts_GroupCompose"),
        "Go to" => Loc.Get("Shortcuts_GroupGoTo"),
        "App" => Loc.Get("Shortcuts_GroupApp"),
        _ => group,
    };

    private static string Safe(string id) => id.Replace('.', '-');

    private void Build()
    {
        _built = true;
        _page.Body.Children.Clear();

        var top = SettingsUi.Section(_page.Body, null, id: "shortcuts-section");
        // Gmail's keys (single letters), Outlook's (Ctrl+R, Delete, Insert…), or none but Ctrl combinations.
        top.Children.Add(SettingsUi.Card(Loc.Get("Shortcuts_Set"), _live.Caption(() => Loc.Get(Ctx.A("shortcuts", "default") switch
            {
                "outlook" => "Shortcuts_SetOutlookHelp",
                "off" => "Shortcuts_SetOffHelp",
                _ => "Shortcuts_SetGmailHelp",
            })),
            _live.Choice([("default", Loc.Get("Shortcuts_SetGmail")), ("outlook", Loc.Get("Shortcuts_SetOutlook")), ("off", Loc.Get("Shortcuts_SetOff"))],
                () => Ctx.A("shortcuts", "default"), v => _ = Ctx.SetAccountAsync("shortcuts", v), Loc.Get("Shortcuts_Set"), "shortcuts-set"),
            Glyphs.Keyboard, "shortcuts-single-key-card"));

        foreach (var g in ShortcutModel.Groups)
        {
            var section = SettingsUi.Section(_page.Body, GroupLabel(g), id: "shortcuts-group-" + g.ToLowerInvariant().Replace(' ', '-'));
            foreach (var x in ShortcutModel.All.Where(x => x.Group == g))
                section.Children.Add(x.Rebindable ? Row(x) : SendRow(x));
            foreach (var f in ShortcutModel.Fixed.Where(f => f.Group == g))
                section.Children.Add(SettingsUi.Card(f.Label, Loc.Get("Shortcuts_AlwaysThisKey"), GeneralUi.Keys(f.Keys), id: "shortcuts-row-" + Safe(f.Id)));
            if (g == "Conversation")
            {
                // Tags 1–9: the digit toggles the tag at that place in the sidebar (not when shortcuts are off).
                var digits = SettingsUi.HStack(4, GeneralUi.Keys("1"), SettingsUi.Caption("…"), GeneralUi.Keys("9"));
                section.Children.Add(SettingsUi.Card(Loc.Get("Shortcuts_TagDigits"), Loc.Get("Shortcuts_TagDigitsHelp"), digits, id: "shortcuts-row-tag-digits"));
            }
        }
    }

    /// <summary>Send follows the "Send with" setting of Reading &amp; sending.</summary>
    private Border SendRow(ShortcutDef x)
    {
        var keys = new ContentControl { IsTabStop = false, Content = GeneralUi.Keys(Ctx.A("sendShortcut", "mod+enter")) };
        _live.Add(() => keys.Content = GeneralUi.Keys(Ctx.A("sendShortcut", "mod+enter")));
        return SettingsUi.Card(x.Label,
            GeneralUi.CaptionWithLink(Loc.Get("Shortcuts_FollowsSendWith"), Loc.Get("Shortcuts_ChangeInReading"), () => Ctx.Navigate("reading"), "shortcuts-send-with-link"),
            keys, id: "shortcuts-row-" + Safe(x.Id));
    }

    private Border Row(ShortcutDef x)
    {
        var sid = Safe(x.Id);
        var clashText = SettingsUi.FieldError(null, "shortcuts-clash-" + sid);
        var controls = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 4, VerticalAlignment = VerticalAlignment.Center };
        string? drawn = null;

        void Render()
        {
            var custom = Custom();
            var set = ShortcutModel.SetOf(Ctx.A("shortcuts", "default"));
            var keys = ShortcutModel.Resolve(custom, set)[x.Id];
            var isCustom = custom.ContainsKey(x.Id);
            // Bindings saved before conflicts were refused can still overlap.
            var clash = ShortcutModel.FindConflict(x.Id, keys, custom, set);
            SettingsUi.SetError(clashText, clash is null ? null : Loc.Format("Shortcuts_Clash", ShortcutModel.Label(clash)));

            // Rebuilt only when this row's keys changed, so focus stays put otherwise.
            var sig = keys + "|" + isCustom + "|" + set;
            if (sig == drawn) return;
            drawn = sig;
            controls.Children.Clear();
            var shown = SettingsUi.HStack(6, GeneralUi.Keys(keys, "shortcuts-keys-" + sid));
            if (!isCustom)
                foreach (var alt in x.AltIn(set).Take(1))
                {
                    var or = SettingsUi.Caption(Loc.Get("Shortcuts_Or"));
                    or.VerticalAlignment = VerticalAlignment.Center;
                    shown.Children.Add(or);
                    shown.Children.Add(GeneralUi.Keys(alt));
                }
            shown.Margin = new Thickness(0, 0, 8, 0);
            controls.Children.Add(shown);
            controls.Children.Add(SettingsUi.Button(Loc.Get("Shortcuts_Change"), () => _ = Change(x), ButtonKind.Subtle, id: "shortcuts-change-" + sid));
            if (keys.Length > 0)
                controls.Children.Add(SettingsUi.Button(Loc.Get("Shortcuts_Remove"), () => _ = SetKeys(x.Id, ""), ButtonKind.Subtle, id: "shortcuts-remove-" + sid));
            if (isCustom)
                controls.Children.Add(SettingsUi.Button(Loc.Get("Shortcuts_Reset"), () => _ = SetKeys(x.Id, null), ButtonKind.Subtle, id: "shortcuts-reset-" + sid));
        }

        Render();
        _live.Add(Render);
        return SettingsUi.Card(x.Label, clashText, controls, id: "shortcuts-row-" + sid);
    }

    private async Task Change(ShortcutDef x)
    {
        var keys = await ShortcutRecorderDialog.RecordAsync(Ctx, x.Id, Custom());
        if (keys is null) return;
        Ctx.Saved(Loc.Get("Shortcuts_Changed"));
        await SetKeys(x.Id, keys);
    }
}
