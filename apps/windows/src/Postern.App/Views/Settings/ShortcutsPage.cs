using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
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
        _page = NewPage("Keyboard shortcuts", "Press ? on any screen to see them all. Ctrl+K opens the command palette.");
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

    private static string Safe(string id) => id.Replace('.', '-');

    private void Build()
    {
        _built = true;
        _page.Body.Children.Clear();

        var top = SettingsUi.Section(_page.Body, null, id: "shortcuts-section");
        top.Children.Add(SettingsUi.Card("Single-key shortcuts", "Turn off if you use a screen reader or keyboard tools that use the same keys. Shortcuts with Ctrl keep working.",
            _live.Switch(() => Ctx.A("shortcuts", "default") == "default", v => _ = Ctx.SetAccountAsync("shortcuts", v ? "default" : "off"), "Single-key shortcuts", "shortcuts-single-key"),
            Glyphs.Keyboard, "shortcuts-single-key-card"));

        foreach (var g in ShortcutModel.Groups)
        {
            var section = SettingsUi.Section(_page.Body, g, id: "shortcuts-group-" + g.ToLowerInvariant().Replace(' ', '-'));
            foreach (var x in ShortcutModel.All.Where(x => x.Group == g))
                section.Children.Add(x.Rebindable ? Row(x) : SendRow(x));
            foreach (var f in ShortcutModel.Fixed.Where(f => f.Group == g))
                section.Children.Add(SettingsUi.Card(f.Label, "Always this key.", GeneralUi.Keys(f.Keys), id: "shortcuts-row-" + Safe(f.Id)));
        }
    }

    /// <summary>Send follows the "Send with" setting of Reading &amp; sending.</summary>
    private Border SendRow(ShortcutDef x)
    {
        var keys = new ContentControl { IsTabStop = false, Content = GeneralUi.Keys(Ctx.A("sendShortcut", "mod+enter")) };
        _live.Add(() => keys.Content = GeneralUi.Keys(Ctx.A("sendShortcut", "mod+enter")));
        return SettingsUi.Card(x.Label,
            GeneralUi.CaptionWithLink("Follows “Send with”.", "Change it in Reading & sending", () => Ctx.Navigate("reading"), "shortcuts-send-with-link"),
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
            var keys = ShortcutModel.Resolve(custom)[x.Id];
            var isCustom = custom.ContainsKey(x.Id);
            // Bindings saved before conflicts were refused can still overlap.
            var clash = ShortcutModel.FindConflict(x.Id, keys, custom);
            SettingsUi.SetError(clashText, clash is null ? null : $"Also used by “{ShortcutModel.Label(clash)}”: only one of them works. Change one.");

            // Rebuilt only when this row's keys changed, so focus stays put otherwise.
            var sig = keys + "|" + isCustom;
            if (sig == drawn) return;
            drawn = sig;
            controls.Children.Clear();
            var shown = SettingsUi.HStack(6, GeneralUi.Keys(keys, "shortcuts-keys-" + sid));
            if (!isCustom)
                foreach (var alt in (x.Alt ?? []).Take(1))
                {
                    var or = SettingsUi.Caption("or");
                    or.VerticalAlignment = VerticalAlignment.Center;
                    shown.Children.Add(or);
                    shown.Children.Add(GeneralUi.Keys(alt));
                }
            shown.Margin = new Thickness(0, 0, 8, 0);
            controls.Children.Add(shown);
            controls.Children.Add(SettingsUi.Button("Change", () => _ = Change(x), ButtonKind.Subtle, id: "shortcuts-change-" + sid));
            if (keys.Length > 0)
                controls.Children.Add(SettingsUi.Button("Remove", () => _ = SetKeys(x.Id, ""), ButtonKind.Subtle, id: "shortcuts-remove-" + sid));
            if (isCustom)
                controls.Children.Add(SettingsUi.Button("Reset", () => _ = SetKeys(x.Id, null), ButtonKind.Subtle, id: "shortcuts-reset-" + sid));
        }

        Render();
        _live.Add(Render);
        return SettingsUi.Card(x.Label, clashText, controls, id: "shortcuts-row-" + sid);
    }

    private async Task Change(ShortcutDef x)
    {
        var keys = await ShortcutRecorderDialog.RecordAsync(Ctx, x.Id, Custom());
        if (keys is null) return;
        Ctx.Saved("Shortcut changed");
        await SetKeys(x.Id, keys);
    }
}
