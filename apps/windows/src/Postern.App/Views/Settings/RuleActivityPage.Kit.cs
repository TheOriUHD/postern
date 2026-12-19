using System.Text;
using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Postern.Core.Localization;
using Postern.Core.Settings;

namespace Postern.App.Views.Settings;

/// <summary>A page of a list from the Hub (web: usePaged): the items so far and the cursor of the next, older page.</summary>
internal sealed class PagedList
{
    public List<JsonObject> Items { get; init; } = [];
    public string? Next { get; init; }

    public PagedList With(List<JsonObject> items, string? next) => new() { Items = items, Next = next };

    public PagedList Replace(JsonObject item)
    {
        var id = RuleModel.Str(item, "id");
        return With([.. Items.Select(x => RuleModel.Str(x, "id") == id ? item : x)], Next);
    }

    public PagedList Drop(string id) => With([.. Items.Where(x => RuleModel.Str(x, "id") != id)], Next);
}

/// <summary>
/// What Rule activity, Captured mail and Sending queue share (web: RulePages.tsx shared bits):
/// paged loading with "Show older", the time column, mailbox names, confirmations that run
/// their work while the dialog stays open, and .eml downloads.
/// </summary>
internal static class RulePagesKit
{
    /// <summary>"?a=1&amp;b=2" from the pairs that have a value.</summary>
    public static string Query(params (string Key, string? Value)[] pairs)
    {
        var sb = new StringBuilder();
        foreach (var (k, v) in pairs)
        {
            if (string.IsNullOrEmpty(v)) continue;
            sb.Append(sb.Length == 0 ? '?' : '&').Append(Uri.EscapeDataString(k)).Append('=').Append(Uri.EscapeDataString(v));
        }
        return sb.ToString();
    }

    public static string Enc(string id) => Uri.EscapeDataString(id);

    public static PagedList ToPage(JsonNode? r) => new()
    {
        Items = RuleModel.ObjList(r?["items"]),
        Next = RuleModel.Str(r, "nextCursor") is { Length: > 0 } n ? n : null,
    };

    /// <summary>Appends the next page to the loader's list (no duplicates); "Couldn't load more" when it fails.</summary>
    public static async Task LoadMoreAsync(SettingsContext ctx, Loader<PagedList> load, Func<string, Task<PagedList>> fetch, Func<bool> stillCurrent)
    {
        var d = load.Data;
        if (d?.Next is not { } next) return;
        try
        {
            var r = await fetch(next);
            if (!stillCurrent() || load.Data is not { } now) return;
            var have = now.Items.Select(x => RuleModel.Str(x, "id")).ToHashSet();
            load.SetData(now.With([.. now.Items, .. r.Items.Where(x => !have.Contains(RuleModel.Str(x, "id")))], r.Next));
        }
        catch (Exception e)
        {
            ctx.Toast(Loc.Format("RuleKit_LoadMoreFailed", SettingsText.ErrorText(e)), error: true);
        }
    }

    /// <summary>The "Show older" button under a list, or null when there is nothing older.</summary>
    public static UIElement? ShowOlder(PagedList d, Func<Task> loadMore, string id)
    {
        if (d.Next is null) return null;
        var b = SettingsUi.AsyncButton(Loc.Get("RuleKit_ShowOlder"), loadMore, id: id);
        b.HorizontalAlignment = HorizontalAlignment.Center;
        b.Margin = new Thickness(0, 8, 0, 0);
        return b;
    }

    /// <summary>The list date with the full date and time as its tooltip.</summary>
    public static TextBlock Time(JsonNode? at)
    {
        var d = SettingsText.Date(at);
        var t = SettingsUi.Caption(d is { } v ? SettingsText.ListDate(v) : "");
        t.TextWrapping = TextWrapping.NoWrap;
        t.HorizontalAlignment = HorizontalAlignment.Right;
        if (d is { } full)
        {
            ToolTipService.SetToolTip(t, SettingsText.FullDate(full));
            AutomationProperties.SetHelpText(t, SettingsText.FullDate(full));
        }
        return t;
    }

    public static string ListDate(JsonNode? at) => SettingsText.Date(at) is { } d ? SettingsText.ListDate(d) : "";

    public static string MailboxEmail(SettingsContext ctx, string id) => ctx.State.Mailbox(id)?.Email ?? Loc.Get("RuleKit_RemovedMailbox");

    public static string Subject(JsonObject o) => RuleModel.Str(o, "subject") is { Length: > 0 } s ? s : Loc.Get("RuleKit_NoSubject");

    /// <summary>A line of secondary text, red when it reports a failure.</summary>
    public static TextBlock Detail(string text, bool error = false)
    {
        var t = SettingsUi.Caption(text);
        if (error) t.Foreground = SettingsUi.Res("SystemFillColorCriticalBrush");
        return t;
    }

    /// <summary>
    /// A confirmation whose action runs while the dialog stays open (web: useConfirm): it closes and
    /// shows <paramref name="done"/> when it worked; on failure it says why and stays open.
    /// </summary>
    public static async Task ConfirmRunAsync(SettingsContext ctx, string title, string body, string primary, bool danger, string? done, Func<Task> run)
    {
        var d = SettingsUi.Dialog(title, SettingsUi.Text(body), primary, danger: danger, width: 420);
        SettingsUi.OnPrimary(d, async () =>
        {
            try
            {
                await run();
                if (done is not null) ctx.Toast(done);
                return true;
            }
            catch (Exception e)
            {
                ctx.Toast(SettingsText.ErrorText(e), error: true);
                return false;
            }
        });
        await ctx.ShowDialogAsync(d);
    }

    /// <summary>Downloads a message as .eml into a file the person picks (web: downloadEml).</summary>
    public static async Task DownloadEmlAsync(SettingsContext ctx, string apiPath, string subject, string id)
    {
        var file = await ctx.PickSaveFileAsync(SettingsText.EmlName(subject, id), ".eml", Loc.Get("RuleKit_EmlType"));
        if (file is null) return;
        try
        {
            using var mem = new MemoryStream();
            await ctx.Api.DownloadAsync(apiPath, mem);
            await using (var s = await file.OpenStreamForWriteAsync())
            {
                s.SetLength(0);
                mem.Position = 0;
                await mem.CopyToAsync(s);
            }
            ctx.Toast(Loc.Format("RuleKit_Saved", file.Name));
        }
        catch (Exception e)
        {
            try
            {
                if ((await file.GetBasicPropertiesAsync()).Size == 0) await file.DeleteAsync();
            }
            catch
            {
                // the empty file stays; nothing else to do
            }
            ctx.Toast(SettingsText.IsNotImplemented(e) ? Loc.Get("RuleKit_HubCannot") : Loc.Format("RuleKit_DownloadFailed", SettingsText.ErrorText(e)), error: true);
        }
    }

    /// <summary>A list row: header line (with labels), lines under it, the time on the right.</summary>
    public static Border Row(UIElement header, UIElement details, UIElement? side, string id, string name)
    {
        var b = SettingsUi.Card(header, details, side);
        AutomationProperties.SetAutomationId(b, id);
        AutomationProperties.SetName(b, name);
        return b;
    }

    /// <summary>The header line of a row: bold-ish title and small labels after it.</summary>
    public static StackPanel HeaderLine(string title, params UIElement?[] labels)
    {
        var t = SettingsUi.Text(title);
        t.FontWeight = Microsoft.UI.Text.FontWeights.SemiBold;
        t.MaxWidth = 560;
        var sp = SettingsUi.HStack(8, [t, .. labels]);
        return sp;
    }

    /// <summary>A filter bar (web: Segmented) as a SelectorBar.</summary>
    public static SelectorBar Segmented(IReadOnlyList<(string Value, string Label)> options, string current, Action<string> changed, string name, string id, out Dictionary<string, SelectorBarItem> items)
    {
        var bar = new SelectorBar();
        AutomationProperties.SetName(bar, name);
        AutomationProperties.SetAutomationId(bar, id);
        var map = new Dictionary<string, SelectorBarItem>();
        foreach (var (v, l) in options)
        {
            var it = new SelectorBarItem { Text = l, Tag = v };
            AutomationProperties.SetAutomationId(it, $"{id}-{v.Replace('_', '-')}");
            bar.Items.Add(it);
            map[v] = it;
        }
        bar.SelectedItem = map.GetValueOrDefault(current);
        var last = current;
        bar.SelectionChanged += (s, e) =>
        {
            if (bar.SelectedItem?.Tag is not string v || v == last) return;
            last = v;
            changed(v);
        };
        items = map;
        return bar;
    }
}
