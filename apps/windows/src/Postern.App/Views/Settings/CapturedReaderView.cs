using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Postern.Core.Settings;
using Postern.Core.Localization;

namespace Postern.App.Views.Settings;

/// <summary>
/// Captured mail → one message (web: RulePages.tsx CapturedReader): its headers, attachments and
/// plain text, with Restore to mailbox, Download .eml and Delete. Opened as a sub-page.
/// </summary>
internal sealed class CapturedReaderView : UserControl
{
    private readonly SettingsContext _ctx;
    private readonly JsonObject _item;
    private readonly Action<JsonObject> _restored;
    private readonly Action<string> _deleted;
    private readonly string _id;

    public CapturedReaderView(SettingsContext ctx, JsonObject item, Action<JsonObject> restored, Action<string> deleted)
    {
        _ctx = ctx;
        _item = item;
        _restored = restored;
        _deleted = deleted;
        _id = RuleModel.Str(item, "id");
        AutomationProperties.SetAutomationId(this, "captured-reader");

        var kindLabel = CapturedPage.KindLabel(RuleModel.Str(item, "kind"));
        var p = SettingsUi.Page(RulePagesKit.Subject(item),
            RuleModel.Str(item, "ruleName") is { Length: > 0 } rule ? Loc.Format("Captured_KindByRule", kindLabel, rule) : Loc.Format("Captured_KindByAnyRule", kindLabel));
        Content = p.Root;

        var del = SettingsUi.Button(Loc.Get("Captured_Delete"), () => _ = DeleteAsync(), glyph: Glyphs.Delete, id: "captured-delete");
        del.Foreground = SettingsUi.Res("SystemFillColorCriticalBrush");
        p.Actions.Children.Add(del);
        p.Actions.Children.Add(SettingsUi.AsyncButton(Loc.Get("Captured_DownloadEml"),
            () => RulePagesKit.DownloadEmlAsync(_ctx, $"/api/v1/rules/captured/{RulePagesKit.Enc(_id)}/eml", RuleModel.Str(_item, "subject"), _id),
            glyph: Glyphs.Download, id: "captured-download"));
        var already = RuleModel.Str(item, "restoredAt").Length > 0;
        var restore = SettingsUi.AsyncButton(already ? Loc.Get("Captured_AlreadyPutBack") : Loc.Get("Captured_Restore"), RestoreAsync, ButtonKind.Accent, Glyphs.Undo, "captured-restore");
        if (already) restore.IsEnabled = false;
        p.Actions.Children.Add(restore);

        var load = new Loader<JsonObject>(ctx, Loc.Get("Captured_ThisMessage"),
            async () => await ctx.Api.GetJsonAsync($"/api/v1/rules/captured/{RulePagesKit.Enc(_id)}") as JsonObject ?? throw new InvalidOperationException(Loc.Get("Alerts_Unexpected")),
            Render, notAvailable: Loc.Get("Captured_LoadWhat"));
        p.Body.Children.Add(load.View);
        load.Reload();
    }

    private string Mailbox(string id) => RulePagesKit.MailboxEmail(_ctx, id);

    private static string Addr(JsonObject a) =>
        RuleModel.Str(a, "name") is { Length: > 0 } n ? $"{n} <{RuleModel.Str(a, "email")}>" : RuleModel.Str(a, "email");

    private UIElement Render(JsonObject d)
    {
        var sp = new StackPanel { Spacing = 16 };

        var grid = new Grid { ColumnSpacing = 16, RowSpacing = 6 };
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        void Header(string label, string value)
        {
            var row = grid.RowDefinitions.Count;
            grid.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
            var l = SettingsUi.Caption(label);
            Grid.SetRow(l, row);
            grid.Children.Add(l);
            var v = SettingsUi.Text(value);
            v.IsTextSelectionEnabled = true;
            AutomationProperties.SetName(v, $"{label}: {value}");
            Grid.SetRow(v, row);
            Grid.SetColumn(v, 1);
            grid.Children.Add(v);
        }
        Header(Loc.Get("Captured_HeaderFrom"), Addr(d["from"] as JsonObject ?? new JsonObject()));
        var to = RuleModel.ObjList(d["to"]);
        if (to.Count > 0) Header(Loc.Get("Captured_HeaderTo"), string.Join(", ", to.Select(Addr)));
        var cc = RuleModel.ObjList(d["cc"]);
        if (cc.Count > 0) Header(Loc.Get("Captured_HeaderCc"), string.Join(", ", cc.Select(Addr)));
        if (SettingsText.Date(d["receivedAt"]) is { } received) Header(Loc.Get("Captured_HeaderReceived"), SettingsText.FullDate(received));
        Header(Loc.Get("Captured_HeaderMailbox"), Mailbox(RuleModel.Str(d, "mailboxId")));
        sp.Children.Add(SettingsUi.CardBorder(grid));

        var atts = RuleModel.ObjList(d["attachments"]);
        if (atts.Count > 0)
        {
            var wrap = new StackPanel { Spacing = 6 };
            AutomationProperties.SetName(wrap, Loc.Get("Captured_Attachments"));
            foreach (var a in atts)
                wrap.Children.Add(SettingsUi.HStack(8, SettingsUi.Icon(Glyphs.Attach, 14), SettingsUi.Text(RuleModel.Str(a, "filename"))));
            sp.Children.Add(SettingsUi.CardBorder(wrap));
        }

        var text = RuleModel.Str(d, "text");
        var body = SettingsUi.Text(text.Length > 0 ? text : Loc.Get("Captured_NoPlainText"));
        body.IsTextSelectionEnabled = true;
        if (text.Length == 0) body.Foreground = SettingsUi.Res("TextFillColorSecondaryBrush");
        AutomationProperties.SetAutomationId(body, "captured-text");
        sp.Children.Add(SettingsUi.CardBorder(body, new Thickness(20, 16, 20, 16)));
        return sp;
    }

    private async Task RestoreAsync()
    {
        var mailbox = Mailbox(RuleModel.Str(_item, "mailboxId"));
        try
        {
            var r = await _ctx.Api.SendJsonAsync(HttpMethod.Post, $"/api/v1/rules/captured/{RulePagesKit.Enc(_id)}/restore");
            if (r is JsonObject o) _restored(o);
            _ctx.Toast(Loc.Format("Captured_PutBackIn", mailbox));
            _ctx.Pop();
        }
        catch (Exception e)
        {
            _ctx.Toast(Loc.Format("Captured_NotPutBack", SettingsText.ErrorText(e)), error: true);
        }
    }

    private Task DeleteAsync() =>
        RulePagesKit.ConfirmRunAsync(_ctx, Loc.Get("Captured_DeleteTitle"), Loc.Get("Captured_DeleteBody"), Loc.Get("Captured_Delete"), true, Loc.Get("Captured_Deleted"), async () =>
        {
            await _ctx.Api.SendJsonAsync(HttpMethod.Delete, $"/api/v1/rules/captured/{RulePagesKit.Enc(_id)}");
            _deleted(_id);
            _ctx.Pop();
        });
}
