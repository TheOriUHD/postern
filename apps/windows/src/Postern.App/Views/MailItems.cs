using System.Collections.ObjectModel;
using System.Globalization;
using Microsoft.UI;
using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Data;
using Microsoft.UI.Xaml.Media;
using Postern.Core.Api;
using Postern.Core.Models;
using Windows.Foundation;
using Windows.UI.Text;

namespace Postern.App.Views;

internal static class Ui
{
    private static readonly Dictionary<string, SolidColorBrush> Brushes = [];

    /// <summary>A brush for a mailbox or space colour ("#2f5fe8"); grey for anything unreadable.</summary>
    public static SolidColorBrush Brush(string? hex)
    {
        hex = (hex ?? "").Trim();
        if (Brushes.TryGetValue(hex, out var b)) return b;
        var c = Windows.UI.Color.FromArgb(255, 0x8a, 0x8f, 0x98);
        var h = hex.TrimStart('#');
        if (h.Length == 3) h = string.Concat(h.Select(ch => $"{ch}{ch}"));
        if (h.Length == 6 && uint.TryParse(h, NumberStyles.HexNumber, CultureInfo.InvariantCulture, out var v))
            c = Windows.UI.Color.FromArgb(255, (byte)(v >> 16), (byte)(v >> 8), (byte)v);
        b = new SolidColorBrush(c);
        Brushes[hex] = b;
        return b;
    }

    /// <summary>The colour with an opacity (tag chip backgrounds).</summary>
    public static SolidColorBrush Brush(string? hex, double opacity) => new(Brush(hex).Color) { Opacity = opacity };

    public static readonly SolidColorBrush Transparent = new(Colors.Transparent);

    /// <summary>"14:05" today, "Tue" this week, "5 Dec" this year, else the short date.</summary>
    public static string ShortDate(DateTimeOffset when, DateTimeOffset? now = null)
    {
        var local = when.ToLocalTime();
        var today = (now ?? DateTimeOffset.Now).ToLocalTime().Date;
        var c = CultureInfo.CurrentCulture;
        if (local.Date == today) return local.ToString("t", c);
        if (local.Date > today.AddDays(-6) && local.Date < today) return local.ToString("ddd", c);
        if (local.Year == today.Year) return local.ToString(c.DateTimeFormat.MonthDayPattern.Replace("MMMM", "MMM"), c);
        return local.ToString("d", c);
    }

    public static string LongDate(DateTimeOffset when) => when.ToLocalTime().ToString("f", CultureInfo.CurrentCulture);

    public static string Size(long bytes) => bytes switch
    {
        < 1024 => $"{bytes} B",
        < 1024 * 1024 => $"{bytes / 1024.0:0} KB",
        _ => $"{bytes / (1024.0 * 1024):0.#} MB",
    };

    public static string People(IEnumerable<Address> list) => string.Join(", ", list.Select(a => a.Display));
}

public enum NavKind { Section, View, Space, Mailbox, Folder, Tag }

/// <summary>One row of the navigation pane.</summary>
public sealed class NavItem
{
    public NavKind Kind { get; init; }
    public string Key { get; init; } = "";
    public string Label { get; init; } = "";
    /// <summary>Segoe Fluent Icons glyph (views and folders).</summary>
    public string Glyph { get; init; } = "";
    public Brush Marker { get; init; } = Ui.Transparent;
    public string Unread { get; init; } = "";
    public Thickness Indent { get; init; }
    public bool Expandable { get; init; }
    public bool Expanded { get; set; }
    public string? MailboxId { get; init; }
    public string? TagId { get; init; }
    /// <summary>Thread list for this row; null for section headers.</summary>
    public ThreadListQuery? Query { get; init; }
    public string Title { get; init; } = "";

    public Visibility GlyphVisibility => Kind is NavKind.View or NavKind.Folder ? Visibility.Visible : Visibility.Collapsed;
    public Visibility MarkerVisibility => Kind is NavKind.Mailbox or NavKind.Space or NavKind.Tag ? Visibility.Visible : Visibility.Collapsed;
    public Visibility ChevronVisibility => Expandable ? Visibility.Visible : Visibility.Collapsed;
    public string Chevron => Expanded ? "" : "";
    public FontWeight Weight => Kind == NavKind.Mailbox ? FontWeights.SemiBold : FontWeights.Normal;
    /// <summary>What the number means (web sidebarModel NavCount): unread (accent), items (quiet: Drafts, Scheduled), failed (red).</summary>
    public string CountKind { get; init; } = "unread";
    public string UnreadText => CountKind == "unread" ? Unread : "";
    public string ItemsText => CountKind == "items" ? Unread : "";
    public string FailedText => CountKind == "failed" ? Unread : "";
    public override string ToString() => AutomationName;
    public string AutomationName => string.IsNullOrEmpty(Unread) ? Label : CountKind switch
    {
        "items" => $"{Label}, {Unread}",
        "failed" => $"{Label}, {Unread} not sent",
        _ => $"{Label}, {Unread} unread",
    };
}

public sealed class NavTemplateSelector : DataTemplateSelector
{
    public DataTemplate? Section { get; set; }
    public DataTemplate? Item { get; set; }

    protected override DataTemplate SelectTemplateCore(object item) => ((NavItem)item).Kind == NavKind.Section ? Section! : Item!;
    protected override DataTemplate SelectTemplateCore(object item, DependencyObject container) => SelectTemplateCore(item);
}

/// <summary>One conversation in the list.</summary>
public sealed class ThreadItem(ThreadSummary t, Brush marker, string mailboxLabel)
{
    public ThreadSummary Summary { get; } = t;
    public string Id => Summary.Id;

    /// <summary>Content identity (records with lists compare by reference): unchanged rows are left alone.</summary>
    public string Fingerprint => _fingerprint ??= System.Text.Json.JsonSerializer.Serialize(Summary, Postern.Core.Json.PosternJsonContext.Default.ThreadSummary) + "|" + MailboxLabel;
    private string? _fingerprint;
    public Brush Marker { get; } = marker;
    public string MailboxLabel { get; } = mailboxLabel;
    public bool IsUnread => Summary.UnreadCount > 0;
    public string Sender => Summary.Participants.Count > 1
        ? string.Join(", ", Summary.Participants.TakeLast(3).Select(p => FirstName(p)))
        : Summary.LastFrom.Display;
    public string Subject => string.IsNullOrWhiteSpace(Summary.Subject) ? "(no subject)" : Summary.Subject;
    public string Snippet => Summary.Snippet;
    public string? DateOverride { get; set; }
    public string Date => DateOverride ?? Ui.ShortDate(Summary.SortKey ?? Summary.LastMessageAt);
    public string Count => Summary.MessageCount > 1 ? Summary.MessageCount.ToString(CultureInfo.CurrentCulture) : "";
    public FontWeight SenderWeight => IsUnread ? FontWeights.Bold : FontWeights.Normal;
    public FontWeight SubjectWeight => IsUnread ? FontWeights.SemiBold : FontWeights.Normal;
    public Visibility UnreadDot => IsUnread ? Visibility.Visible : Visibility.Collapsed;
    public Visibility AttachmentIcon => Summary.HasAttachments ? Visibility.Visible : Visibility.Collapsed;
    public Visibility FlagIcon => Summary.Flagged ? Visibility.Visible : Visibility.Collapsed;
    public Visibility PinIcon => Summary.Pinned ? Visibility.Visible : Visibility.Collapsed;
    public Visibility MuteIcon => Summary.Muted ? Visibility.Visible : Visibility.Collapsed;
    public Visibility FollowUpIcon => Summary.FollowUpAt is not null ? Visibility.Visible : Visibility.Collapsed;
    public Visibility DraftChip => Summary.DraftCount > 0 ? Visibility.Visible : Visibility.Collapsed;
    public Visibility VipChip => Summary.IsVip ? Visibility.Visible : Visibility.Collapsed;
    /// <summary>Up to two tag chips (comfortable density).</summary>
    public List<TagChip> TagChips { get; init; } = [];
    public Visibility TagVisibility => TagChips.Count > 0 ? Visibility.Visible : Visibility.Collapsed;
    public string AutomationName =>
        $"{(IsUnread ? "Unread, " : "")}{Summary.LastFrom.Display}{(Summary.IsVip ? ", VIP" : "")}, {Subject}, {Date}{(Summary.HasAttachments ? ", has attachments" : "")}";

    public override string ToString() => AutomationName;

    private static string FirstName(Address a)
    {
        var n = a.Display.Trim();
        var space = n.IndexOf(' ');
        return space > 0 && !n.Contains('@') ? n[..space] : n;
    }
}

/// <summary>One message in the reading pane's message list.</summary>
public sealed record TagChip(string Name, Brush Background, Brush Foreground);

public sealed class MessageItem(Message m, Brush marker)
{
    public Message Message { get; } = m;
    public Brush Marker { get; } = marker;
    public string From => Message.From.Display;
    public string FromAddress => Message.From.Email;
    public string To => Message.To.Count == 0 ? "" : "To " + Ui.People(Message.To) + (Message.Cc.Count > 0 ? "; Cc " + Ui.People(Message.Cc) : "");
    public string Date => Ui.ShortDate(Message.Date);
    public string LongDate => Ui.LongDate(Message.Date);
    public string Snippet => Message.Snippet;
    public FontWeight Weight => Message.Seen ? FontWeights.Normal : FontWeights.SemiBold;
    public Visibility AttachmentIcon => Message.Attachments.Any(a => !a.Inline) ? Visibility.Visible : Visibility.Collapsed;
    public override string ToString() => $"{(Message.Seen ? "" : "Unread, ")}{From}, {Date}, {Snippet}";
}

/// <summary>Conversations, loaded page by page as the list scrolls (ISupportIncrementalLoading).</summary>
public sealed class ThreadCollection : ObservableCollection<ThreadItem>, ISupportIncrementalLoading
{
    private readonly Func<string?, CancellationToken, Task<ThreadPage>> _load;
    private readonly Func<ThreadSummary, ThreadItem> _wrap;
    private string? _next;
    private bool _loading;

    public ThreadCollection(Func<string?, CancellationToken, Task<ThreadPage>> load, Func<ThreadSummary, ThreadItem> wrap)
    {
        _load = load;
        _wrap = wrap;
    }

    public bool Loaded { get; private set; }
    public event Action<Exception>? LoadFailed;

    public bool HasMoreItems => Loaded && _next is not null && !_loading;

    /// <summary>The first page (and, on refresh, the changes against what is shown, so the list keeps its scroll position).</summary>
    public async Task RefreshAsync(CancellationToken ct)
    {
        var page = await _load(null, ct);
        ct.ThrowIfCancellationRequested();
        var fresh = page.Threads.Select(_wrap).ToList();
        if (!Loaded || page.NextCursor is null || Count <= page.Threads.Count)
        {
            _next = page.NextCursor;
        }
        else
        {
            // More than the first page is shown: keep that tail (and where it continues) so the list keeps its position.
            var ids = fresh.Select(f => f.Id).ToHashSet();
            var last = page.Threads[^1];
            var lastKey = last.SortKey ?? last.LastMessageAt;
            fresh.AddRange(this.Skip(page.Threads.Count).Where(x => !ids.Contains(x.Id) && (x.Summary.SortKey ?? x.Summary.LastMessageAt) <= lastKey));
        }
        Merge(fresh);
        Loaded = true;
    }

    private void Merge(List<ThreadItem> fresh)
    {
        for (var i = 0; i < fresh.Count; i++)
        {
            var f = fresh[i];
            if (i < Count && this[i].Id == f.Id)
            {
                if (this[i].Fingerprint != f.Fingerprint) this[i] = f;
                continue;
            }
            var j = -1;
            for (var k = i + 1; k < Count; k++)
                if (this[k].Id == f.Id) { j = k; break; }
            if (j >= 0)
            {
                Move(j, i);
                if (this[i].Fingerprint != f.Fingerprint) this[i] = f;
            }
            else Insert(i, f);
        }
        while (Count > fresh.Count) RemoveAt(Count - 1);
    }

    public IAsyncOperation<LoadMoreItemsResult> LoadMoreItemsAsync(uint count) =>
        System.Runtime.InteropServices.WindowsRuntime.AsyncInfo.Run(async ct =>
        {
            if (_loading || _next is null) return new LoadMoreItemsResult { Count = 0 };
            _loading = true;
            try
            {
                var page = await _load(_next, ct);
                var known = this.Select(t => t.Id).ToHashSet();
                var added = 0u;
                foreach (var t in page.Threads)
                {
                    if (!known.Add(t.Id)) continue;
                    Add(_wrap(t));
                    added++;
                }
                _next = page.NextCursor;
                return new LoadMoreItemsResult { Count = added };
            }
            catch (Exception e) when (e is PosternApiException or OperationCanceledException)
            {
                _next = null;
                if (e is PosternApiException) LoadFailed?.Invoke(e);
                return new LoadMoreItemsResult { Count = 0 };
            }
            finally
            {
                _loading = false;
            }
        });
}
