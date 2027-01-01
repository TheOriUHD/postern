using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Postern.Core.Compose;
using Postern.Core.Localization;
using Postern.Core.Models;
using Postern.Core.Settings;

namespace Postern.App.Views.Settings;

/// <summary>The library and the addresses, loaded together.</summary>
public sealed record SignatureData(List<LibrarySignature> Library, List<Identity> Identities)
{
    public static async Task<SignatureData> LoadAsync(SettingsContext ctx)
    {
        var library = SignatureLibrary.Parse(await ctx.Api.GetJsonAsync("/api/v1/signatures"));
        var answer = await ctx.Api.GetJsonAsync("/api/v1/identities");
        var identities = (answer?["identities"] as JsonArray ?? []).Select(IdentitySignatures.Parse).OfType<Identity>()
            .OrderBy(i => i.SortOrder).ToList();
        return new SignatureData(library, identities);
    }
}

/// <summary>
/// Settings → Signatures (web: Signatures.tsx): each signature once, with a small true picture of
/// it, its name and the addresses that use it; new, drawn, duplicated, renamed, edited, deleted
/// (with Undo). `--open settings:signatures/new` starts a new one.
/// </summary>
public sealed partial class SignaturesPage : SettingsPage, ISettingsTarget
{
    private readonly Loader<SignatureData>? _loader;

    public SignaturesPage(SettingsContext ctx) : base(ctx)
    {
        var p = NewPage(Loc.Get("Signatures_Title"), Loc.Get("Signatures_Description"));
        var section = SettingsUi.Section(p.Body, null, id: "signatures-list");
        if (!Ctx.Has(Caps.SignatureLibrary))
        {
            section.Children.Add(SettingsUi.Empty(Loc.Get("Signatures_OldHub"), Glyphs.Signature));
            return;
        }
        p.Actions.Children.Add(SettingsUi.Button(Loc.Get("Signatures_Draw"), () => Edit(null, SignatureStart.Handwritten), ButtonKind.Standard, Glyphs.Signature, "signatures-draw"));
        var add = new DropDownButton { Content = Loc.Get("Signatures_New"), Flyout = StartMenu() };
        SettingsUi.WithId(add, "signatures-new", Loc.Get("Signatures_New"));
        p.Actions.Children.Add(add);
        _loader = new Loader<SignatureData>(Ctx, Loc.Get("Signatures_LoadWhat"), () => SignatureData.LoadAsync(Ctx), Render);
        section.Children.Add(_loader.View);
        _loader.Reload();
    }

    public override void OnShown()
    {
        if (_loader is { Loading: false }) _loader.Reload();
    }

    public void OpenTarget(string target)
    {
        if (target == "new") Edit(null, SignatureStart.Closing);
    }

    private MenuFlyout StartMenu()
    {
        var menu = new MenuFlyout();
        foreach (var start in Enum.GetValues<SignatureStart>())
        {
            var item = new MenuFlyoutItem { Text = SignatureLibrary.StartLabel(start) };
            SettingsUi.WithId(item, "signatures-start-" + start, SignatureLibrary.StartLabel(start));
            item.Click += (_, _) => Edit(null, start);
            menu.Items.Add(item);
        }
        return menu;
    }

    private void Edit(LibrarySignature? signature, SignatureStart start = SignatureStart.Empty)
    {
        var data = _loader?.Data ?? new SignatureData([], []);
        SignatureEditorPage.Open(Ctx, data, signature, start, assign: null, saved: () => _loader?.Reload());
    }

    private UIElement Render(SignatureData data)
    {
        var sp = new StackPanel { Spacing = 4 };
        if (data.Library.Count == 0)
        {
            sp.Children.Add(SettingsUi.Empty(Loc.Get("Signatures_None"), Glyphs.Signature));
            var create = new DropDownButton { Content = Loc.Get("Signatures_Create"), Flyout = StartMenu(), HorizontalAlignment = HorizontalAlignment.Center };
            SettingsUi.WithId(create, "signatures-create", Loc.Get("Signatures_Create"));
            sp.Children.Add(create);
            return sp;
        }
        foreach (var sg in data.Library) sp.Children.Add(Row(data, sg));
        return sp;
    }

    private UIElement Row(SignatureData data, LibrarySignature sg)
    {
        var preview = new HtmlEditor(Ctx, sg.Html, sg.Name, 64, "signatures-preview-" + sg.Id, pictures: true, preview: true)
        {
            MaxWidth = 320,
            HorizontalAlignment = HorizontalAlignment.Stretch,
        };
        var controls = SettingsUi.HStack(4,
            SettingsUi.Button(Loc.Get("Signatures_Edit"), () => Edit(sg), ButtonKind.Subtle, id: "signatures-edit-" + sg.Id),
            SettingsUi.MoreButton(Loc.Format("Signatures_MoreFor", sg.Name), "signatures-more-" + sg.Id,
                new SettingsUi.MenuItem(Loc.Get("Signatures_Rename"), () => _ = RenameAsync(sg), Glyphs.Edit, Id: "signatures-rename"),
                new SettingsUi.MenuItem(Loc.Get("Signatures_Duplicate"), () => _ = DuplicateAsync(data, sg), Glyphs.Copy, Id: "signatures-duplicate"),
                new SettingsUi.MenuItem(Loc.Get("Signatures_Delete"), () => _ = DeleteAsync(data, sg), Glyphs.Delete, Danger: true, Id: "signatures-delete")));
        var card = SettingsUi.Card(sg.Name, SignatureLibrary.UsedByText(data.Identities, sg.Id), controls);
        card.BorderThickness = new Thickness(0);
        card.Padding = new Thickness(0);
        card.Background = null;
        card.MinHeight = 0;
        var outer = SettingsUi.CardBorder(SettingsUi.VStack(8, preview, card));
        AutomationProperties.SetAutomationId(outer, "signatures-row-" + sg.Id);
        AutomationProperties.SetName(outer, sg.Name);
        return outer;
    }

    private async Task RenameAsync(LibrarySignature sg)
    {
        var box = new TextBox { Header = Loc.Get("Signatures_Name"), Text = sg.Name, MaxLength = 60 };
        SettingsUi.WithId(box, "signatures-rename-name", Loc.Get("Signatures_Name"));
        var d = SettingsUi.Dialog(Loc.Get("Signatures_RenameTitle"), box, Loc.Get("Signatures_RenameButton"), width: 380);
        if (await Ctx.ShowDialogAsync(d) != ContentDialogResult.Primary || box.Text.Trim().Length == 0) return;
        await RunAsync(() => Ctx.Api.SendJsonAsync(HttpMethod.Patch, $"/api/v1/signatures/{Uri.EscapeDataString(sg.Id)}", new JsonObject { ["name"] = box.Text.Trim() }));
    }

    private Task DuplicateAsync(SignatureData data, LibrarySignature sg) => RunAsync(() => Ctx.Api.SendJsonAsync(HttpMethod.Post, "/api/v1/signatures", new JsonObject
    {
        ["id"] = ClientIds.New("signature"),
        ["name"] = IdentitySignatures.FreeName(data.Library.Select(s => s.Name), Loc.Format("Signatures_CopyName", sg.Name)),
        ["html"] = sg.Html,
    }));

    private async Task RunAsync(Func<Task> work)
    {
        try
        {
            await work();
        }
        catch (Exception e)
        {
            Ctx.Toast(Loc.Format("Identities_SignatureNotSaved", SettingsText.ErrorText(e)), error: true);
        }
        _loader?.Reload();
    }

    private async Task DeleteAsync(SignatureData data, LibrarySignature sg)
    {
        var users = SignatureLibrary.Users(data.Identities, sg.Id);
        var error = SettingsUi.Info(null, "", InfoBarSeverity.Error, id: "signatures-confirm-error");
        error.IsOpen = false;
        var d = SettingsUi.Dialog(Loc.Format("Signatures_DeleteTitle", sg.Name),
            SettingsUi.VStack(12, SettingsUi.Text(SignatureLibrary.DeleteBody(data.Identities, sg.Id)), error),
            Loc.Get("Signatures_DeleteButton"), danger: true, width: 400);
        var gone = false;
        SettingsUi.OnPrimary(d, async () =>
        {
            try
            {
                await Ctx.Api.SendJsonAsync(HttpMethod.Delete, $"/api/v1/signatures/{Uri.EscapeDataString(sg.Id)}");
                gone = true;
                return true;
            }
            catch (Exception e)
            {
                error.Message = SettingsText.ErrorText(e);
                error.IsOpen = true;
                return false;
            }
        });
        await Ctx.ShowDialogAsync(d);
        if (!gone) return;
        _loader?.Reload();
        Ctx.Toast(Loc.Format("Signatures_WasDeleted", sg.Name), Loc.Get("Signatures_Undo"), () => RestoreAsync(sg, users));
    }

    /// <summary>Back as it was: the same entry, and the addresses that used it use it again.</summary>
    private Task RestoreAsync(LibrarySignature sg, List<Identity> users) => RunAsync(async () =>
    {
        await Ctx.Api.SendJsonAsync(HttpMethod.Post, "/api/v1/signatures",
            new JsonObject { ["id"] = sg.Id, ["name"] = sg.Name, ["html"] = sg.Html, ["sortOrder"] = sg.SortOrder });
        foreach (var i in users)
        {
            var was = SignatureLibrary.Uses(i, sg.Id);
            var patch = new JsonObject();
            if (was.New) patch["signatureNewId"] = sg.Id;
            if (was.Reply) patch["signatureReplyId"] = sg.Id;
            await Ctx.Api.SendJsonAsync(HttpMethod.Patch, $"/api/v1/identities/{Uri.EscapeDataString(i.Id)}", patch);
        }
    });
}

/// <summary>
/// One signature: its name, its text (with pictures and handwriting) and which addresses use it.
/// A page over the section, not a dialog: "Draw signature" is a dialog of its own.
/// </summary>
internal static class SignatureEditorPage
{
    public static void Open(SettingsContext ctx, SignatureData data, LibrarySignature? signature, SignatureStart start,
        (string IdentityId, bool Reply)? assign, Action saved)
    {
        var initialName = signature?.Name ?? IdentitySignatures.FreeName(data.Library.Select(s => s.Name), SignatureLibrary.StartName(start));
        var initialHtml = signature?.Html ?? SignatureLibrary.StartHtml(start, ctx.State.User?.Name ?? "");
        var name = new TextBox { Header = Loc.Get("Signatures_Name"), Text = initialName, MaxLength = 60 };
        SettingsUi.WithId(name, "signatures-editor-name", Loc.Get("Signatures_Name"));
        var editor = new HtmlEditor(ctx, initialHtml, Loc.Get("Identities_SignaturePlaceholder"), 220, "signatures-editor-text", pictures: true, paper: true)
        {
            HorizontalAlignment = HorizontalAlignment.Stretch,
        };
        var shared = SettingsUi.Caption(Loc.Get("Signatures_Shared"));
        AutomationProperties.SetAutomationId(shared, "signatures-editor-shared");
        var boxes = new Dictionary<string, (CheckBox New, CheckBox Reply)>();
        var changed = signature is null;
        var done = false;
        Button save = null!, all = null!;

        void Refresh()
        {
            shared.Visibility = boxes.Values.Count(b => b.New.IsChecked == true || b.Reply.IsChecked == true) > 1 ? Visibility.Visible : Visibility.Collapsed;
            all.IsEnabled = boxes.Values.Any(b => b.New.IsChecked != true || b.Reply.IsChecked != true);
        }
        void Touch()
        {
            changed = true;
            if (save is not null) save.IsEnabled = true;
        }

        var uses = new StackPanel { Spacing = 8 };
        foreach (var i in data.Identities)
        {
            var was = signature is null
                ? new SignatureUses(assign is { Reply: false } a && a.IdentityId == i.Id, assign is { Reply: true } r && r.IdentityId == i.Id)
                : SignatureLibrary.Uses(i, signature.Id);
            var forNew = new CheckBox { Content = Loc.Get("Signatures_NewMail"), IsChecked = was.New, MinWidth = 0 };
            var forReply = new CheckBox { Content = Loc.Get("Signatures_Replies"), IsChecked = was.Reply, MinWidth = 0 };
            SettingsUi.WithId(forNew, "signatures-use-new-" + i.Id, $"{i.Email}: {Loc.Get("Signatures_NewMail")}");
            SettingsUi.WithId(forReply, "signatures-use-reply-" + i.Id, $"{i.Email}: {Loc.Get("Signatures_Replies")}");
            foreach (var box in new[] { forNew, forReply })
            {
                box.Checked += (_, _) => { Touch(); Refresh(); };
                box.Unchecked += (_, _) => { Touch(); Refresh(); };
            }
            boxes[i.Id] = (forNew, forReply);
            uses.Children.Add(SettingsUi.CardBorder(SettingsUi.VStack(4, SettingsUi.Strong(i.Email), SettingsUi.HStack(16, forNew, forReply)), new Thickness(12, 8, 12, 8)));
        }
        all = SettingsUi.Button(Loc.Get("Signatures_UseForAll"), () =>
        {
            foreach (var b in boxes.Values) { b.New.IsChecked = true; b.Reply.IsChecked = true; }
        }, ButtonKind.Subtle, id: "signatures-use-all");

        async Task SaveAsync()
        {
            save.IsEnabled = false;
            try
            {
                var body = new JsonObject
                {
                    ["name"] = name.Text.Trim().Length > 0 ? name.Text.Trim() : Loc.Get("Identities_SignatureDefaultName"),
                    ["html"] = await editor.GetHtmlAsync(),
                };
                var id = signature?.Id ?? ClientIds.New("signature");
                if (signature is null)
                {
                    body["id"] = id;
                    await ctx.Api.SendJsonAsync(HttpMethod.Post, "/api/v1/signatures", body);
                }
                else await ctx.Api.SendJsonAsync(HttpMethod.Patch, $"/api/v1/signatures/{Uri.EscapeDataString(id)}", body);
                foreach (var i in data.Identities)
                {
                    var (forNew, forReply) = boxes[i.Id];
                    if (SignatureLibrary.AssignmentPatch(i, id, new SignatureUses(forNew.IsChecked == true, forReply.IsChecked == true)) is { } patch)
                        await ctx.Api.SendJsonAsync(HttpMethod.Patch, $"/api/v1/identities/{Uri.EscapeDataString(i.Id)}", patch);
                }
                done = true;
                ctx.CanLeave = null;
                ctx.Saved(Loc.Get("Identities_SignatureSaved"));
                ctx.Pop();
                saved();
            }
            catch (Exception e)
            {
                save.IsEnabled = true;
                ctx.Toast(Loc.Format("Identities_SignatureNotSaved", SettingsText.ErrorText(e)), error: true);
            }
        }

        save = SettingsUi.Button(Loc.Get("Signatures_Save"), () => _ = SaveAsync(), ButtonKind.Accent, id: "signatures-editor-save");
        save.IsEnabled = changed;
        var cancel = SettingsUi.Button(Loc.Get("Identities_Cancel"), () => { done = true; ctx.CanLeave = null; ctx.Pop(); }, id: "signatures-editor-cancel");
        name.TextChanged += (_, _) => Touch();
        editor.Changed += Touch;

        var title = Loc.Get(signature is null ? "Signatures_New" : "Signatures_EditTitle");
        var page = SettingsUi.Page(title);
        page.Body.Spacing = 16;
        page.Body.Children.Add(SettingsUi.VStack(8, name, shared, editor));
        if (data.Identities.Count > 0)
        {
            var head = new SettingsRow(null, SettingsUi.Strong(Loc.Get("Signatures_UsedBy")), all, stack: false);
            page.Body.Children.Add(SettingsUi.VStack(8, head, uses));
        }
        var actions = SettingsUi.HStack(8, cancel, save);
        actions.HorizontalAlignment = HorizontalAlignment.Right;
        page.Body.Children.Add(actions);
        Refresh();
        ctx.Push(title, page.Root);
        // Unsaved changes ask before the page is left by its breadcrumb or the sidebar.
        ctx.CanLeave = async () => done || signature is not null && !changed
            || await ctx.ConfirmAsync(Loc.Get("Signatures_DiscardTitle"), Loc.Get("Signatures_DiscardBody"), Loc.Get("Signatures_Discard"), danger: true);
        if (signature is null && start == SignatureStart.Handwritten) editor.DrawFirst();
    }
}
