using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Postern.Core.Settings;

namespace Postern.App.Views.Settings;

/// <summary>
/// Settings → Captured mail (web: RulePages.tsx CapturedSettings): mail rules took out of a mailbox
/// and kept on the Hub. A row opens the reader (a sub-page) to read, download or put it back.
/// </summary>
public sealed class CapturedPage : SettingsPage
{
    internal static string KindLabel(string kind) => kind switch
    {
        "capture" => "Captured",
        "redirect_source" => "Redirected",
        "deleted" => "Deleted for good",
        "outgoing" => "Sent by a rule",
        _ => kind,
    };

    private readonly Loader<PagedList> _load;
    private readonly SelectorBar _tools;
    private string _kind = "all";
    private int _gen;
    private bool _shownOnce;
    private bool _backFromReader;

    public CapturedPage(SettingsContext ctx) : base(ctx)
    {
        var p = NewPage("Captured mail", "Mail your rules took out of a mailbox and kept on your Hub. Read it, download it, or put it back.");
        var section = SettingsUi.Section(p.Body, null, id: "captured-list");
        _tools = RulePagesKit.Segmented(
            [("all", "All"), ("capture", "Captured"), ("redirect_source", "Redirected"), ("deleted", "Deleted for good")],
            _kind, v =>
            {
                _kind = v;
                _gen++;
                _load!.Reload();
            }, "Show", "captured-kind", out _);
        _tools.Margin = new Thickness(-8, 0, 0, 8);
        section.Children.Add(_tools);
        _load = new Loader<PagedList>(ctx, "captured mail", () => FetchAsync(null), Render, notAvailable: "captured mail");
        section.Children.Add(_load.View);
        _load.Reload();
    }

    public override void OnShown()
    {
        if (!_shownOnce || _backFromReader)
        {
            _shownOnce = true;
            _backFromReader = false;
            return;
        }
        _load.Reload();
    }

    private async Task<PagedList> FetchAsync(string? cursor)
    {
        try
        {
            var q = RulePagesKit.Query(("kind", _kind == "all" ? null : _kind), ("cursor", cursor), ("limit", "50"));
            var r = RulePagesKit.ToPage(await Ctx.Api.GetJsonAsync("/api/v1/rules/captured" + q));
            if (cursor is null) _tools.Visibility = Visibility.Visible;
            return r;
        }
        catch (Exception e) when (cursor is null && SettingsText.IsNotImplemented(e))
        {
            _tools.Visibility = Visibility.Collapsed;
            throw;
        }
    }

    private UIElement Render(PagedList d)
    {
        if (d.Items.Count == 0)
            return SettingsUi.Empty(_kind == "all" ? "Nothing here. A rule with “Capture” keeps mail here instead of in the mailbox." : "Nothing of this kind.", Glyphs.Archive);
        var list = new StackPanel { Spacing = 4 };
        AutomationProperties.SetName(list, "Captured mail");
        foreach (var c in d.Items) list.Children.Add(Row(c));
        var gen = _gen;
        if (RulePagesKit.ShowOlder(d, () => RulePagesKit.LoadMoreAsync(Ctx, _load, FetchAsync, () => gen == _gen), "captured-more") is { } more)
            list.Children.Add(more);
        return list;
    }

    private UIElement Row(JsonObject c)
    {
        var id = RuleModel.Str(c, "id");
        var kind = RuleModel.Str(c, "kind");
        var subject = RulePagesKit.Subject(c);
        var from = c["from"] as JsonObject;
        var sender = RuleModel.Str(from, "name") is { Length: > 0 } n ? n : RuleModel.Str(from, "email");
        var rule = RuleModel.Str(c, "ruleName");
        var header = RulePagesKit.HeaderLine(subject,
            kind != "capture" ? SettingsUi.Badge(KindLabel(kind)) : null,
            RuleModel.Str(c, "restoredAt").Length > 0 ? SettingsUi.Badge("Put back", Tone.Success) : null);
        var lines = new StackPanel { Spacing = 2 };
        lines.Children.Add(SettingsUi.Caption(sender));
        lines.Children.Add(SettingsUi.Caption(RulePagesKit.MailboxEmail(Ctx, RuleModel.Str(c, "mailboxId")) + (rule.Length > 0 ? $" · {rule}" : "")));
        lines.Children.Add(SettingsUi.Caption(RuleModel.Str(c, "expiresAt").Length > 0 ? $"Kept until {RulePagesKit.ListDate(c["expiresAt"])}" : "Kept until you delete it"));

        var side = SettingsUi.HStack(12, RulePagesKit.Time(c["createdAt"]), SettingsUi.Icon(Glyphs.ChevronRight, 12));
        var card = SettingsUi.Card(header, lines, side);
        var content = card.Child;
        card.Child = null;
        var b = new Button
        {
            Content = content,
            HorizontalAlignment = HorizontalAlignment.Stretch,
            HorizontalContentAlignment = HorizontalAlignment.Stretch,
            Padding = new Thickness(16, 12, 16, 12),
            MinHeight = 68,
            CornerRadius = new CornerRadius(4),
            Background = SettingsUi.Res("CardBackgroundFillColorDefaultBrush"),
            BorderBrush = SettingsUi.Res("CardStrokeColorDefaultBrush"),
        };
        AutomationProperties.SetName(b, subject);
        AutomationProperties.SetAutomationId(b, $"captured-row-{id}");
        b.Click += (s, e) => Open(c);
        return b;
    }

    private void Open(JsonObject item)
    {
        _backFromReader = true;
        var reader = new CapturedReaderView(Ctx, item,
            restored: r => _load.Update(d => d.Replace(r)),
            deleted: id => _load.Update(d => d.Drop(id)));
        Ctx.Push(RulePagesKit.Subject(item), reader);
    }
}
