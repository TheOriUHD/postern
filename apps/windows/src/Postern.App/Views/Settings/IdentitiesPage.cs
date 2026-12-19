using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Postern.Core.Models;
using Postern.Core.Settings;
using Postern.Core.Localization;

namespace Postern.App.Views.Settings;

/// <summary>
/// Settings → Identities &amp; signatures (web: Mail.tsx IdentitySettings): per mailbox the addresses
/// you send from, each with its name, reply-to and signature (rich text, saved with "Save
/// signature"); make one the default, delete the others, add an alias.
/// </summary>
public sealed class IdentitiesPage : SettingsPage
{
    private readonly ContentControl _body = new() { HorizontalContentAlignment = HorizontalAlignment.Stretch, IsTabStop = false };
    private readonly Loader<List<JsonObject>> _load;
    private readonly StackPanel _root = new() { Spacing = 28 };
    private readonly KeyedRows _sections;
    private readonly Dictionary<string, SectionView> _views = [];
    private readonly Dictionary<string, SignatureState> _signatures = [];
    private string _mailboxKey = "";
    private string? _adding;
    private bool _addBusy;

    private sealed class SignatureState
    {
        public required HtmlEditor Editor { get; init; }
        public string Shown { get; set; } = "";
        public bool Dirty { get; set; }
    }

    public IdentitiesPage(SettingsContext ctx) : base(ctx)
    {
        NewPage(Loc.Get("Identities_Title"), Loc.Get("Identities_Description"))
            .Body.Children.Add(_body);
        AutomationProperties.SetAutomationId(_root, "identities-list");
        _sections = new KeyedRows(_root);
        _load = new Loader<List<JsonObject>>(ctx, Loc.Get("Identities_LoadWhat"), FetchAsync, data =>
        {
            Sync(data);
            return _root;
        });
        Hook(() => Ctx.Session.NavigationChanged += OnNavigation, () => Ctx.Session.NavigationChanged -= OnNavigation);
        _mailboxKey = MailboxKey();
        Show();
        _load.Reload();
    }

    public override void OnShown()
    {
        Show();
        if (!_load.Loading) _load.Reload();
    }

    private async Task<List<JsonObject>> FetchAsync()
    {
        var r = await Ctx.Api.GetJsonAsync("/api/v1/identities");
        return (r?["identities"] as JsonArray)?.OfType<JsonObject>().Select(o => o.DeepClone().AsObject()).ToList() ?? [];
    }

    private static string MailboxKey(IReadOnlyList<Mailbox> ms) => string.Join(",", ms.Select(m => $"{m.Id}:{m.Email}:{m.DisplayName}"));
    private string MailboxKey() => MailboxKey(Ctx.State.Mailboxes);

    private void OnNavigation()
    {
        var key = MailboxKey();
        Show();
        if (key == _mailboxKey) return;
        // A new mailbox brings its address along: load them again.
        _mailboxKey = key;
        _load.Reload();
    }

    private void Show()
    {
        if (Ctx.State.User is null)
        {
            _body.Content = SettingsUi.Spinner();
            return;
        }
        if (Ctx.State.Mailboxes.Count == 0)
        {
            var text = SettingsUi.Text(Loc.Get("Identities_AddMailboxFirst"));
            text.Foreground = SettingsUi.Res("TextFillColorSecondaryBrush");
            text.HorizontalAlignment = HorizontalAlignment.Center;
            var link = SettingsUi.Link(Loc.Get("Identities_GoToMailboxes"), () => Ctx.Navigate("mailboxes"), "identities-go-mailboxes");
            link.HorizontalAlignment = HorizontalAlignment.Center;
            var empty = SettingsUi.CardBorder(SettingsUi.VStack(8, text, link), new Thickness(24));
            AutomationProperties.SetAutomationId(empty, "settings-empty");
            _body.Content = empty;
            return;
        }
        if (!ReferenceEquals(_body.Content, _load.View)) _body.Content = _load.View;
        if (_load.Data is not null) _load.Render();
    }

    // ───────────────────────────── data helpers ──

    private static string S(JsonObject o, string key) => o[key] is JsonValue v && v.TryGetValue<string>(out var s) ? s : "";
    private static bool B(JsonObject o, string key) => o[key] is JsonValue v && v.TryGetValue<bool>(out var b) && b;
    private static int I(JsonObject o, string key) => o[key] is JsonValue v && v.TryGetValue<int>(out var i) ? i : 0;

    private JsonObject? Find(string id) => _load.Data?.FirstOrDefault(o => S(o, "id") == id);

    private void Replace(JsonObject next)
    {
        var id = S(next, "id");
        _load.Update(list =>
        {
            var copy = list.ToList();
            var at = copy.FindIndex(o => S(o, "id") == id);
            if (at >= 0) copy[at] = next;
            else copy.Add(next);
            return copy;
        });
    }

    private void Remove(string id) => _load.Update(list => [.. list.Where(o => S(o, "id") != id)]);

    private async Task<JsonObject> PatchAsync(string id, JsonObject change)
    {
        var r = await Ctx.Api.SendJsonAsync(HttpMethod.Patch, $"/api/v1/identities/{Uri.EscapeDataString(id)}", change);
        if (r is JsonObject o)
        {
            Replace(o);
            return o;
        }
        return Find(id) ?? new JsonObject();
    }

    // ───────────────────────────── drawing ──

    private sealed class SectionView
    {
        public SectionView(string email)
        {
            Heading = SettingsUi.Text(email, "BodyStrongTextBlockStyle");
            AutomationProperties.SetHeadingLevel(Heading, Microsoft.UI.Xaml.Automation.Peers.AutomationHeadingLevel.Level2);
            Heading.Margin = new Thickness(1, 0, 0, 4);
            Identities = new StackPanel { Spacing = 16 };
            Rows = new KeyedRows(Identities);
            Root = SettingsUi.VStack(4, Heading, Identities, AddHost);
        }

        public StackPanel Root { get; }
        public TextBlock Heading { get; }
        public StackPanel Identities { get; }
        public KeyedRows Rows { get; }
        public ContentControl AddHost { get; } = new() { HorizontalContentAlignment = HorizontalAlignment.Stretch, IsTabStop = false, Margin = new Thickness(0, 8, 0, 0) };
        public Dictionary<string, KeyedRows> Parts { get; } = [];
        public string AddSig { get; set; } = "";
    }

    private void Sync(List<JsonObject> identities)
    {
        var mailboxes = Ctx.State.Mailboxes;
        foreach (var gone in _views.Keys.Except(mailboxes.Select(m => m.Id)).ToList()) _views.Remove(gone);
        var alive = identities.Select(i => S(i, "id")).ToHashSet();
        foreach (var gone in _signatures.Keys.Where(k => !alive.Contains(k)).ToList()) _signatures.Remove(gone);
        _sections.Sync(mailboxes.Select(mb => (mb.Id, "", (Func<FrameworkElement>)(() => Section(mb).Root))));
        foreach (var mb in mailboxes)
        {
            var v = Section(mb);
            v.Heading.Text = mb.Email;
            AutomationProperties.SetName(v.Root, mb.Email);
            var mine = identities.Where(i => S(i, "mailboxId") == mb.Id)
                .OrderBy(i => I(i, "sortOrder")).ThenBy(i => S(i, "email"), StringComparer.OrdinalIgnoreCase).ToList();
            foreach (var gone in v.Parts.Keys.Except(mine.Select(i => S(i, "id"))).ToList()) v.Parts.Remove(gone);
            v.Rows.Sync(mine.Select(i =>
            {
                var id = S(i, "id");
                return (id, "", (Func<FrameworkElement>)(() =>
                {
                    var panel = new StackPanel { Spacing = 4 };
                    AutomationProperties.SetAutomationId(panel, "identities-identity-" + id);
                    v.Parts[id] = new KeyedRows(panel);
                    return panel;
                }));
            }));
            foreach (var i in mine) UpdateIdentity(v, i);
            UpdateAdd(v, mb);
        }
    }

    private SectionView Section(Mailbox mb)
    {
        if (!_views.TryGetValue(mb.Id, out var v)) _views[mb.Id] = v = new SectionView(mb.Email);
        return v;
    }

    private void UpdateIdentity(SectionView v, JsonObject i)
    {
        var id = S(i, "id");
        if (!v.Parts.TryGetValue(id, out var parts)) return;
        var email = S(i, "email");
        var isDefault = B(i, "isDefault");
        parts.Sync(
        [
            ("head", $"{email}|{isDefault}", () => Header(id, email, isDefault)),
            ("name", S(i, "name"), () => NameRow(id, S(i, "name"))),
            ("reply", S(i, "replyTo"), () => ReplyRow(id, S(i, "replyTo"))),
            ("font", $"{S(i, "composeFont")}|{I(i, "composeFontSize")}", () => FontRow(id, S(i, "composeFont"), I(i, "composeFontSize"))),
            ("signature", "", () => SignatureRow(id, S(i, "signatureHtml"))),
        ]);
        // A signature changed elsewhere shows here, unless this one has unsaved changes.
        if (_signatures.TryGetValue(id, out var sig) && !sig.Dirty && sig.Shown != S(i, "signatureHtml"))
        {
            sig.Shown = S(i, "signatureHtml");
            sig.Editor.SetHtml(sig.Shown.Length > 0 ? sig.Shown : "");
        }
    }

    private FrameworkElement Header(string id, string email, bool isDefault)
    {
        UIElement? controls = null;
        if (!isDefault)
        {
            var make = SettingsUi.Button(Loc.Get("Identities_MakeDefault"), () => _ = MakeDefaultAsync(id), ButtonKind.Subtle, id: "identities-make-default-" + id);
            var del = SettingsUi.IconButton(Glyphs.Delete, Loc.Format("Identities_DeleteNamed", email), () => _ = DeleteAsync(id), "identities-delete-" + id);
            ToolTipService.SetToolTip(del, Loc.Get("Identities_DeleteAddressTip"));
            controls = SettingsUi.HStack(4, make, del);
        }
        var card = SettingsUi.Card(email, isDefault ? Loc.Get("Identities_DefaultFor") : null, controls, Glyphs.Mail, "identities-row-" + id);
        return card;
    }

    private FrameworkElement NameRow(string id, string name)
    {
        var box = SettingsUi.SavedTextBox(Ctx, name, v => PatchAsync(id, new JsonObject { ["name"] = v }), Loc.Get("Identities_Name"), id: "identities-name-" + id);
        return SettingsUi.Card(Loc.Get("Identities_Name"), null, box, Glyphs.Contact);
    }

    private FrameworkElement ReplyRow(string id, string replyTo)
    {
        var box = SettingsUi.SavedTextBox(Ctx, replyTo, async v =>
        {
            if (v.Length > 0 && !SettingsValidation.IsValidEmail(v)) throw new InvalidOperationException(Loc.Get("Identities_ReplyToInvalid"));
            // An empty address clears it.
            await PatchAsync(id, new JsonObject { ["replyTo"] = v });
        }, Loc.Get("Identities_ReplyTo"), id: "identities-reply-to-" + id);
        box.InputScope = new Microsoft.UI.Xaml.Input.InputScope { Names = { new Microsoft.UI.Xaml.Input.InputScopeName(Microsoft.UI.Xaml.Input.InputScopeNameValue.EmailSmtpAddress) } };
        return SettingsUi.Card(Loc.Get("Identities_ReplyTo"), Loc.Get("Identities_ReplyToDescription"), box, Glyphs.Reply);
    }

    /// <summary>The default compose font and size (COMPOSE-HTML.md §5), with a preview line.</summary>
    private FrameworkElement FontRow(string id, string font, int size)
    {
        var fonts = new List<(string Value, string Label)> { ("", Loc.Get("Identities_FontDefault")) };
        fonts.AddRange(Postern.Core.Compose.ComposeFonts.All.Select(f => (f.Key, ComposeWindow.FontName(f))));
        var sizes = Postern.Core.Compose.ComposeFonts.Sizes.Select(z => (z.Px.ToString(System.Globalization.CultureInfo.InvariantCulture), ComposeWindow.SizeName(z))).ToList();
        var preview = new TextBlock { Text = Loc.Get("Identities_FontPreview"), TextWrapping = TextWrapping.Wrap };
        AutomationProperties.SetAutomationId(preview, "identities-font-preview-" + id);
        void Show(string f, int px)
        {
            preview.FontFamily = Postern.Core.Compose.ComposeFonts.ByKey(f) is { } cf
                ? new Microsoft.UI.Xaml.Media.FontFamily(string.Join(", ", cf.Stack.Split(',').Select(x => x.Trim().Trim('\''))))
                : new Microsoft.UI.Xaml.Media.FontFamily("Segoe UI Variable Text, Segoe UI");
            preview.FontSize = px > 0 ? px : 14;
        }
        var current = (Font: Postern.Core.Compose.ComposeFonts.ByKey(font) is null ? "" : font, Size: Postern.Core.Compose.ComposeFonts.IsKnownSize(size) ? size : 0);
        Show(current.Font, current.Size);
        async Task Save(string f, int px)
        {
            var before = current;
            current = (f, px);
            Show(f, px);
            try
            {
                var saved = await Ctx.Api.SetIdentityComposeFontAsync(id, f, px);
                if (Find(id) is { } o)
                {
                    var next = o.DeepClone().AsObject();
                    next["composeFont"] = saved.ComposeFont;
                    next["composeFontSize"] = saved.ComposeFontSize;
                    Replace(next);
                }
                Ctx.Saved();
            }
            catch (Exception e) when (e is Postern.Core.Api.PosternApiException or ArgumentException)
            {
                current = before;
                Show(before.Font, before.Size);
                Ctx.Toast(SettingsText.ErrorText(e), error: true);
            }
        }
        var fontBox = SettingsUi.Choice(fonts, current.Font, v => _ = Save(v, current.Size), Loc.Get("Identities_Font"), "identities-font-" + id, 180);
        var sizeBox = SettingsUi.Choice(sizes, current.Size.ToString(System.Globalization.CultureInfo.InvariantCulture),
            v => _ = Save(current.Font, int.Parse(v, System.Globalization.CultureInfo.InvariantCulture)), Loc.Get("Identities_FontSize"), "identities-font-size-" + id, 120);
        var content = SettingsUi.VStack(8, SettingsUi.HStack(8, fontBox, sizeBox), preview);
        return SettingsUi.Card(Loc.Get("Identities_Font"), Loc.Get("Identities_FontHelp"), content, Glyphs.Of(0xE8D2), stack: true);
    }

    private FrameworkElement SignatureRow(string id, string html)
    {
        var editor = new HtmlEditor(Ctx, html.Length > 0 ? html : "", Loc.Get("Identities_SignaturePlaceholder"), 180, "identities-signature-" + id) { HorizontalAlignment = HorizontalAlignment.Stretch };
        var state = new SignatureState { Editor = editor, Shown = html };
        _signatures[id] = state;
        var notSaved = SettingsUi.Caption(Loc.Get("Identities_NotSavedYet"));
        notSaved.Visibility = Visibility.Collapsed;
        notSaved.VerticalAlignment = VerticalAlignment.Center;
        AutomationProperties.SetAutomationId(notSaved, "identities-signature-unsaved-" + id);
        AutomationProperties.SetLiveSetting(notSaved, Microsoft.UI.Xaml.Automation.Peers.AutomationLiveSetting.Polite);
        Button save = null!;
        void SetDirty(bool dirty)
        {
            state.Dirty = dirty;
            notSaved.Visibility = dirty ? Visibility.Visible : Visibility.Collapsed;
            save.IsEnabled = dirty;
        }
        save = SettingsUi.Button(Loc.Get("Identities_SaveSignature"), () => _ = SaveAsync(), ButtonKind.Accent, id: "identities-save-signature-" + id);
        save.IsEnabled = false;
        editor.Changed += () => SetDirty(true);

        async Task SaveAsync()
        {
            var next = await editor.GetHtmlAsync();
            SetDirty(false);
            try
            {
                await PatchAsync(id, new JsonObject { ["signatureHtml"] = next });
                state.Shown = Find(id) is { } o ? S(o, "signatureHtml") : next;
                Ctx.Saved(Loc.Get("Identities_SignatureSaved"));
            }
            catch (Exception e)
            {
                SetDirty(true);
                Ctx.Toast(Loc.Format("Identities_SignatureNotSaved", SettingsText.ErrorText(e)), error: true);
            }
        }

        var actions = SettingsKit.RightRow(12, notSaved, save);
        var content = SettingsUi.VStack(8, editor, actions);
        content.HorizontalAlignment = HorizontalAlignment.Stretch;
        return SettingsUi.Card(Loc.Get("Identities_Signature"), null, content, Glyphs.Signature, stack: true);
    }

    private void UpdateAdd(SectionView v, Mailbox mb)
    {
        var adding = _adding == mb.Id;
        var sig = $"{adding}|{(adding && _addBusy)}";
        if (v.AddSig == sig && v.AddHost.Content is not null) return;
        v.AddSig = sig;
        v.AddHost.Content = adding ? AddForm(mb) : AddButton(mb);
    }

    private FrameworkElement AddButton(Mailbox mb)
    {
        var b = SettingsUi.Button(Loc.Get("Identities_AddAddress"), () =>
        {
            _adding = mb.Id;
            _addBusy = false;
            if (_load.Data is not null) _load.Render();
        }, ButtonKind.Standard, Glyphs.Add, "identities-add-" + mb.Id);
        b.HorizontalAlignment = HorizontalAlignment.Right;
        return b;
    }

    private FrameworkElement AddForm(Mailbox mb)
    {
        var email = new TextBox { PlaceholderText = "alias@example.com", Width = 240, IsSpellCheckEnabled = false };
        email.InputScope = new Microsoft.UI.Xaml.Input.InputScope { Names = { new Microsoft.UI.Xaml.Input.InputScopeName(Microsoft.UI.Xaml.Input.InputScopeNameValue.EmailSmtpAddress) } };
        AutomationProperties.SetName(email, Loc.Get("Identities_Address"));
        AutomationProperties.SetAutomationId(email, "identities-new-email");
        var name = new TextBox { PlaceholderText = Loc.Get("Identities_NameOptional"), Width = 200 };
        AutomationProperties.SetName(name, Loc.Get("Identities_Name"));
        AutomationProperties.SetAutomationId(name, "identities-new-name");
        var cancel = SettingsUi.Button(Loc.Get("Identities_Cancel"), StopAdding, ButtonKind.Subtle, id: "identities-new-cancel");
        Button add = null!;
        add = SettingsUi.Button(Loc.Get("Identities_Add"), () => _ = AddAliasAsync(mb, email.Text, name.Text, add), ButtonKind.Accent, id: "identities-new-add");
        add.IsEnabled = false;
        email.TextChanged += (_, _) => add.IsEnabled = !_addBusy && email.Text.Trim().Length > 0;
        void Submit()
        {
            if (add.IsEnabled) _ = AddAliasAsync(mb, email.Text, name.Text, add);
        }
        SettingsUi.OnEnter(email, Submit);
        SettingsUi.OnEnter(name, Submit);
        email.Loaded += (_, _) => email.Focus(FocusState.Programmatic);
        var row = SettingsUi.HStack(8, email, name, cancel, add);
        var card = SettingsUi.CardBorder(row);
        AutomationProperties.SetAutomationId(card, "identities-new-form-" + mb.Id);
        AutomationProperties.SetName(card, Loc.Get("Identities_AddAddress"));
        return card;
    }

    private void StopAdding()
    {
        _adding = null;
        _addBusy = false;
        if (_load.Data is not null) _load.Render();
    }

    // ───────────────────────────── actions ──

    private async Task AddAliasAsync(Mailbox mb, string emailText, string nameText, Button add)
    {
        if (_addBusy) return;
        var email = emailText.Trim();
        if (!SettingsValidation.IsValidEmail(email))
        {
            Ctx.Toast(Loc.Get("Identities_EnterFullEmail"), error: true);
            return;
        }
        _addBusy = true;
        add.IsEnabled = false;
        try
        {
            var body = new JsonObject
            {
                ["id"] = ClientIds.New("identity"),
                ["mailboxId"] = mb.Id,
                ["email"] = email,
                ["name"] = nameText.Trim().Length > 0 ? nameText.Trim() : mb.DisplayName,
                ["signatureHtml"] = "",
                ["isDefault"] = false,
            };
            var r = await Ctx.Api.SendJsonAsync(HttpMethod.Post, "/api/v1/identities", body);
            var added = r as JsonObject;
            _adding = null;
            _addBusy = false;
            if (added is not null) Replace(added);
            else _load.Reload();
            Ctx.Toast(Loc.Format("Identities_WasAdded", added is null ? email : S(added, "email")));
        }
        catch (Exception e)
        {
            _addBusy = false;
            add.IsEnabled = true;
            Ctx.Toast(Loc.Format("Identities_NotAdded", SettingsText.ErrorText(e)), error: true);
        }
    }

    private async Task MakeDefaultAsync(string id)
    {
        if (Find(id) is not { } i) return;
        var email = S(i, "email");
        try
        {
            await PatchAsync(id, new JsonObject { ["isDefault"] = true });
            // The old default isn't one any more: take the list as the Hub has it now.
            _load.Update(list => [.. list.Select(o => S(o, "id") != id && S(o, "mailboxId") == S(i, "mailboxId") && B(o, "isDefault") ? With(o, "isDefault", false) : o)]);
            Ctx.Toast(Loc.Format("Identities_IsNowDefault", email));
            _load.Reload();
        }
        catch (Exception e)
        {
            Ctx.Toast(Loc.Format("Identities_NotSaved", SettingsText.ErrorText(e)), error: true);
        }
    }

    private static JsonObject With(JsonObject o, string key, JsonNode? value)
    {
        var c = o.DeepClone().AsObject();
        c[key] = value;
        return c;
    }

    private async Task DeleteAsync(string id)
    {
        if (Find(id) is not { } i) return;
        var email = S(i, "email");
        await SettingsKit.ConfirmRunAsync(Ctx,
            Loc.Format("Identities_DeleteTitle", email),
            Loc.Get("Identities_DeleteBody"),
            Loc.Get("Identities_DeleteAddress"), danger: true,
            Loc.Format("Identities_WasDeleted", email),
            async () =>
            {
                await Ctx.Api.SendJsonAsync(HttpMethod.Delete, $"/api/v1/identities/{Uri.EscapeDataString(id)}");
                Remove(id);
            });
    }
}
