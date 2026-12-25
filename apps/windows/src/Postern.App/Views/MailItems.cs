using System.Collections.ObjectModel;
using System.Globalization;
using Microsoft.UI;
using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Data;
using Microsoft.UI.Xaml.Media;
using Postern.Core.Api;
using Postern.Core.Localization;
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

    /// <summary>"12 KB", or "about 12 KB" for a size that is only estimated.</summary>
    public static string SizeText(bool estimated, long bytes) => estimated ? Loc.Format("MailRead_SizeAbout", Size(bytes)) : Size(bytes);

    public static string People(IEnumerable<Address> list) => string.Join(", ", list.Select(a => a.Display));
}

public enum NavKind { Section, View, Space, Mailbox, Folder, Tag, Favorite }

/// <summary>One row of the navigation pane.</summary>
public sealed class NavItem : System.ComponentModel.INotifyPropertyChanged
{
    public event System.ComponentModel.PropertyChangedEventHandler? PropertyChanged;

    /// <summary>
    /// Takes the changing parts (counts, names, colours) of the same row, newly built: the
    /// sidebar updates rows in place instead of rebuilding the list, which made it jump while
    /// mail synced and whenever a conversation was opened (its unread count changed).
    /// </summary>
    public void Take(NavItem o)
    {
        Label = o.Label; Title = o.Title; Glyph = o.Glyph; Marker = o.Marker; Unread = o.Unread; CountKind = o.CountKind;
        Tip = o.Tip; Problem = o.Problem; ProblemIsError = o.ProblemIsError; Query = o.Query; Expanded = o.Expanded; Tint = o.Tint; Dimmed = o.Dimmed;
        PropertyChanged?.Invoke(this, new System.ComponentModel.PropertyChangedEventArgs(string.Empty));
    }

    public NavKind Kind { get; init; }
    public string Key { get; init; } = "";
    public string Label { get; set; } = "";
    /// <summary>Segoe Fluent Icons glyph (views and folders).</summary>
    public string Glyph { get; set; } = "";
    public Brush Marker { get; set; } = Ui.Transparent;
    public string Unread { get; set; } = "";
    public Thickness Indent { get; init; }
    /// <summary>What is wrong with a mailbox, in words (the "!" after its name); null when nothing is.</summary>
    public string? Problem { get; set; }
    /// <summary>The problem needs the person (sign in again): the mark is red, else amber.</summary>
    public bool ProblemIsError { get; set; }
    public Visibility ProblemVisibility => Problem is null ? Visibility.Collapsed : Visibility.Visible;
    public Visibility ErrorMarkVisibility => Problem is not null && ProblemIsError ? Visibility.Visible : Visibility.Collapsed;
    public Visibility WarningMarkVisibility => Problem is not null && !ProblemIsError ? Visibility.Visible : Visibility.Collapsed;
    public string ProblemName => Problem is null ? "" : Loc.Format("MailNav_ProblemAutomation", Label);
    public bool Expandable { get; init; }
    public bool Expanded { get; set; }
    public string? MailboxId { get; init; }
    public string? TagId { get; init; }
    /// <summary>Thread list for this row; null for section headers.</summary>
    public ThreadListQuery? Query { get; set; }
    public string Title { get; set; } = "";

    public Visibility GlyphVisibility => Kind is NavKind.View or NavKind.Folder && Tint is null ? Visibility.Visible : Visibility.Collapsed;
    /// <summary>A folder's own colour (Folder.color): its icon in that colour; null for none.</summary>
    public Brush? Tint { get; set; }
    public Visibility TintVisibility => Kind == NavKind.Folder && Tint is not null ? Visibility.Visible : Visibility.Collapsed;
    /// <summary>A hidden folder, listed because "Show hidden folders" is on: drawn faded.</summary>
    public bool Dimmed { get; set; }
    public double RowOpacity => Dimmed ? 0.5 : 1;
    /// <summary>A colour dot instead of an icon: mailboxes, spaces, tags and favourite folders (their mailbox's colour).</summary>
    public Visibility MarkerVisibility => Kind is NavKind.Mailbox or NavKind.Space or NavKind.Tag or NavKind.Favorite ? Visibility.Visible : Visibility.Collapsed;
    /// <summary>The folder a favourite opens (folder id).</summary>
    public string? FolderId { get; init; }
    /// <summary>Tooltip (a favourite's path and mailbox); null for none.</summary>
    public string? Tip { get; set; }
    public Visibility SectionActionVisibility => SectionAction is null ? Visibility.Collapsed : Visibility.Visible;
    /// <summary>A section header's button ("+" after Mailboxes): its accessible name.</summary>
    public string? SectionAction { get; init; }
    public Visibility ChevronVisibility => Expandable ? Visibility.Visible : Visibility.Collapsed;
    public string Chevron => Expanded ? "" : "";
    public FontWeight Weight => Kind == NavKind.Mailbox ? FontWeights.SemiBold : FontWeights.Normal;
    /// <summary>What the number means (web sidebarModel NavCount): unread (accent), items (quiet: Drafts, Scheduled), failed (red).</summary>
    public string CountKind { get; set; } = "unread";
    public string UnreadText => CountKind == "unread" ? Unread : "";
    public string ItemsText => CountKind == "items" ? Unread : "";
    public string FailedText => CountKind == "failed" ? Unread : "";
    public override string ToString() => AutomationName;
    public string AutomationName => Problem is null ? CountName : $"{CountName}, {Problem}";
    private string CountName => string.IsNullOrEmpty(Unread) ? Shown : CountKind switch
    {
        "items" => $"{Shown}, {Unread}",
        "failed" => Loc.Format("MailNav_AutomationFailed", Shown, Unread),
        _ => Loc.Format("MailNav_AutomationUnread", Shown, Unread),
    };
    private string Shown => Dimmed ? Loc.Format("Folder_HiddenAutomation", Label) : Label;
}

public sealed class NavTemplateSelector : DataTemplateSelector
{
    public DataTemplate? Section { get; set; }
    public DataTemplate? Item { get; set; }

    protected override DataTemplate SelectTemplateCore(object item) => ((NavItem)item).Kind == NavKind.Section ? Section! : Item!;
    protected override DataTemplate SelectTemplateCore(object item, DependencyObject container) => SelectTemplateCore(item);
}

/// <summary>
/// One conversation in the list (one message, in message lists), or a section header ("Pinned",
/// "Everything else", "Today", "Last Week"…) between them.
/// </summary>
public sealed class ThreadItem(ThreadSummary t, Brush marker, string mailboxLabel)
{
    public ThreadSummary Summary { get; } = t;
    /// <summary>The conversation.</summary>
    public string Id => Summary.Id;
    /// <summary>The row: the message in message lists (conversations off), else the conversation.</summary>
    public string Key => Summary.RowKey;
    /// <summary>The row stands for one message (conversations off).</summary>
    public bool IsMessage => Summary.MessageId is not null;

    /// <summary>The inbox's section headers (web listModel buildItems): not conversations, never selected.</summary>
    public static ThreadItem Header(string key, string label) =>
        new(new ThreadSummary { Id = HeaderPrefix + key }, Ui.Transparent, "") { HeaderLabel = label };

    private const string HeaderPrefix = "\u0001section:";
    public string? HeaderLabel { get; private init; }
    public bool IsHeader => HeaderLabel is not null;

    /// <summary>Content identity (records with lists compare by reference): unchanged rows are left alone.</summary>
    public string Fingerprint => _fingerprint ??= IsHeader ? Id : System.Text.Json.JsonSerializer.Serialize(Summary, Postern.Core.Json.PosternJsonContext.Default.ThreadSummary) + "|" + MailboxLabel + "|" + PreviewLines + "|" + ShowAvatar + "|" + DateOverride + "|" + Risk + "|" + (Recipients is not null);
    private string? _fingerprint;
    public Brush Marker { get; } = marker;
    public string MailboxLabel { get; } = mailboxLabel;
    public bool IsUnread => Summary.UnreadCount > 0;
    public string Sender => Recipients is { } to ? Names(to)
        : Summary.Participants.Count > 1
            ? string.Join(", ", Summary.Participants.TakeLast(3).Select(p => FirstName(p)))
            : Summary.LastFrom.Display;
    private static string Names(IReadOnlyList<Address> people) =>
        people.Count == 1 ? people[0].Display : string.Join(", ", people.Take(3).Select(FirstName));
    public string Subject => string.IsNullOrWhiteSpace(Summary.Subject) ? Loc.Get("Mail_NoSubject") : Summary.Subject;
    public string Snippet => Summary.Snippet;
    /// <summary>The conversation looks fake ("scamCheck"; set only while the Hub has it).</summary>
    public string? Risk { get; init; }
    /// <summary>In Sent: who the message went to (ThreadSummary.sentTo), shown in place of the sender; null elsewhere and from older Hubs.</summary>
    public IReadOnlyList<Address>? Recipients { get; init; }
    public string SizeText => Summary.Size is { } bytes ? Ui.Size(bytes) : "";
    /// <summary>Lines of preview text (Settings → Appearance → Preview); 0 hides it.</summary>
    public int PreviewLines { get; init; } = 2;
    public int PreviewMaxLines => Math.Max(1, PreviewLines);
    public Visibility SnippetVisibility => PreviewLines > 0 && Snippet.Length > 0 ? Visibility.Visible : Visibility.Collapsed;
    /// <summary>The compact row's snippet after the subject (empty without preview).</summary>
    public string CompactSnippet => PreviewLines > 0 && Snippet.Length > 0 ? "  " + Snippet : "";
    /// <summary>Sender pictures (initials) in rows (Settings → Appearance → Sender pictures).</summary>
    public bool ShowAvatar { get; init; }
    public Visibility AvatarVisibility => ShowAvatar ? Visibility.Visible : Visibility.Collapsed;
    public Address AvatarAddress => Recipients?[0] ?? Summary.LastFrom;
    public string? DateOverride { get; set; }
    public string Date => DateOverride ?? Ui.ShortDate(Summary.SortKey ?? Summary.LastMessageAt);
    public string Count => Summary.MessageCount > 1 ? Summary.MessageCount.ToString(CultureInfo.CurrentCulture) : "";
    public FontWeight SenderWeight => IsUnread ? FontWeights.Bold : FontWeights.Normal;
    public FontWeight SubjectWeight => IsUnread ? FontWeights.SemiBold : FontWeights.Normal;
    public Visibility UnreadDot => IsUnread ? Visibility.Visible : Visibility.Collapsed;
    public Visibility AttachmentIcon => Summary.HasAttachments ? Visibility.Visible : Visibility.Collapsed;
    public Visibility FlagIcon => Summary.Flagged ? Visibility.Visible : Visibility.Collapsed;
    /// <summary>The flag in its colour (Apple's seven); amber like before when the Hub sends none.</summary>
    public Brush FlagBrush => Summary.FlagColor is { } c ? Ui.Brush(Postern.Core.State.FlagColors.HexOf(c)) : Ui.Brush("#E8A317");
    public string FlagName => Summary.FlagColor is { } c ? Postern.Core.State.FlagColors.Name(c) : "";
    /// <summary>"Due Tue" while the flag has a due date; red once it is past.</summary>
    public string DueText => Summary.Flagged && Summary.FlagDueAt is { } d ? Postern.Core.State.FlagDue.Label(d, DateTime.Now) : "";
    public Visibility DueVisibility => DueText.Length > 0 ? Visibility.Visible : Visibility.Collapsed;
    public Brush DueBrush => Summary.FlagDueAt is { } d && Postern.Core.State.FlagDue.Overdue(d, DateTimeOffset.Now)
        ? (Brush)Application.Current.Resources["SystemFillColorCriticalBrush"]
        : (Brush)Application.Current.Resources["TextFillColorSecondaryBrush"];
    /// <summary>The row's colour (set by a rule or by hand), or null. Painted by MailPage.PaintRow.</summary>
    public Windows.UI.Color? RowColor => Summary.Color is { } c ? Ui.Brush(Postern.Core.State.FlagColors.HexOf(c)).Color : null;
    public string RowColorName => Summary.Color is { } c ? Postern.Core.State.FlagColors.Name(c) : "";
    public Visibility PinIcon => Summary.Pinned ? Visibility.Visible : Visibility.Collapsed;
    public Visibility MuteIcon => Summary.Muted ? Visibility.Visible : Visibility.Collapsed;
    /// <summary>"Notify me about replies" is on (never shown for a muted conversation: muting wins).</summary>
    public Visibility NotifyIcon => Summary.NotifyReplies == true && !Summary.Muted ? Visibility.Visible : Visibility.Collapsed;
    public Visibility FollowUpIcon => Summary.FollowUpAt is not null ? Visibility.Visible : Visibility.Collapsed;
    public Visibility DraftChip => Summary.DraftCount > 0 ? Visibility.Visible : Visibility.Collapsed;
    public Visibility VipChip => Summary.IsVip ? Visibility.Visible : Visibility.Collapsed;
    /// <summary>Up to two tag chips (comfortable density).</summary>
    public List<TagChip> TagChips { get; init; } = [];
    public Visibility TagVisibility => TagChips.Count > 0 ? Visibility.Visible : Visibility.Collapsed;
    public string AutomationName => IsHeader ? HeaderLabel! :
        string.Join(", ", new[]
        {
            IsUnread ? Loc.Get("MailList_Unread") : null,
            (Recipients is { } to ? Names(to) : Summary.LastFrom.Display) + (Summary.IsVip ? ", " + Loc.Get("MailList_Vip") : ""),
            Risk is null ? null : RiskMark.Word(Risk),
            Subject,
            Date,
            Summary.HasAttachments ? Loc.Get("MailList_HasAttachments") : null,
            Summary.Flagged ? (FlagName.Length > 0 ? Loc.Format("MailList_FlaggedColor", FlagName) : Loc.Get("MailList_Flagged")) : null,
            DueText.Length > 0 ? DueText : null,
            RowColorName.Length > 0 ? Loc.Format("MailList_Colored", RowColorName) : null,
        }.Where(p => p is not null));

    // The quick actions over a row under the pointer (web ThreadRow RowActions).
    public string ReadLabel => IsUnread ? Loc.Get("MailList_MarkRead") : Loc.Get("MailList_MarkUnread");
    public string ReadGlyph => IsUnread ? Glyph.Read : Glyph.Unread;
    public string StarLabel => Summary.Flagged ? Loc.Get("MailList_Unstar") : Loc.Get("MailList_Star");
    public string StarGlyph => Summary.Flagged ? Glyph.StarFilled : Glyph.Star;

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
    public Address FromPerson => Message.From;
    public string To => Message.To.Count == 0 ? "" : Loc.Format("MailRead_To", Ui.People(Message.To)) + (Message.Cc.Count > 0 ? "; " + Loc.Format("MailRead_Cc", Ui.People(Message.Cc)) : "");
    public string Date => Ui.ShortDate(Message.Date);
    public string LongDate => Ui.LongDate(Message.Date);
    public string Snippet => Message.Snippet;
    public FontWeight Weight => Message.Seen ? FontWeights.Normal : FontWeights.SemiBold;
    public Visibility AttachmentIcon => Message.Attachments.Any(a => !a.Inline) ? Visibility.Visible : Visibility.Collapsed;
    public override string ToString() => $"{(Message.Seen ? "" : Loc.Get("MailList_Unread") + ", ")}{From}, {Date}, {Snippet}";
}

/// <summary>"{n} earlier messages" in a conversation's message list: a run of read messages folded away (web ThreadView msg-more).</summary>
public sealed class FoldItem(int count)
{
    public int Count { get; } = count;
    public string Text => Postern.Core.State.ListModel.EarlierText(Count);
    public override string ToString() => Text;
}

/// <summary>The message list's templates: a message, or the fold of earlier messages.</summary>
public sealed class MessageTemplateSelector : DataTemplateSelector
{
    public DataTemplate? Message { get; set; }
    public DataTemplate? Fold { get; set; }

    protected override DataTemplate SelectTemplateCore(object item) => item is FoldItem ? Fold! : Message!;
    protected override DataTemplate SelectTemplateCore(object item, DependencyObject container) => SelectTemplateCore(item);
}

/// <summary>
/// Conversations, loaded page by page as the list scrolls (ISupportIncrementalLoading). With
/// <see cref="Sections"/> the rows are grouped under headers the collection keeps in place itself:
/// in the inbox pinned conversations come first under "Pinned", and lists sorted by date get
/// "Today", "Yesterday", "Last Week"… (<see cref="Postern.Core.State.ListModel.Groups"/>). Rows are
/// told apart by <see cref="ThreadItem.Key"/> (messages, in message lists). A page that fails stays
/// failed (<see cref="LoadMoreError"/>) until <see cref="RetryLoadMoreAsync"/>.
/// </summary>
public sealed class ThreadCollection : ObservableCollection<ThreadItem>, ISupportIncrementalLoading
{
    private readonly Func<string?, CancellationToken, Task<ThreadPage>> _load;
    private readonly Func<ThreadSummary, ThreadItem> _wrap;
    private readonly Microsoft.UI.Dispatching.DispatcherQueue? _ui = Microsoft.UI.Dispatching.DispatcherQueue.GetForCurrentThread();
    private readonly Func<IReadOnlyList<ThreadSummary>, List<(int Row, string Key, string Label)>>? _groups;
    private readonly Dictionary<string, ThreadItem> _headers = [];
    private string? _next;
    private bool _loading;
    private bool _fixing, _fixQueued;

    /// <param name="groups">Where headers go among the rows (null: none).</param>
    public ThreadCollection(Func<string?, CancellationToken, Task<ThreadPage>> load, Func<ThreadSummary, ThreadItem> wrap,
        Func<IReadOnlyList<ThreadSummary>, List<(int Row, string Key, string Label)>>? groups = null)
    {
        _load = load;
        _wrap = wrap;
        _groups = groups;
    }

    /// <summary>Rows are grouped under headers (pinned in the inbox, dates).</summary>
    public bool Sections => _groups is not null;
    public bool Loaded { get; private set; }
    public event Action<Exception>? LoadFailed;
    /// <summary>Raised when <see cref="LoadingMore"/> or <see cref="LoadMoreError"/> change.</summary>
    public event Action? PagingChanged;

    /// <summary>The next page is on its way ("Loading older conversations").</summary>
    public bool LoadingMore => _loading;
    /// <summary>The last page failed; nothing more loads until a retry.</summary>
    public PosternApiException? LoadMoreError { get; private set; }
    /// <summary>Every conversation of the view is loaded.</summary>
    public bool Complete => Loaded && _next is null && LoadMoreError is null;

    /// <summary>Another page can be asked for (now or once the one on its way has come).</summary>
    public bool CanLoadMore => Loaded && _next is not null && LoadMoreError is null;

    public bool HasMoreItems => Loaded && _next is not null && !_loading && LoadMoreError is null;

    /// <summary>The conversations, without the section headers.</summary>
    public IEnumerable<ThreadItem> Rows => this.Where(t => !t.IsHeader);
    public int RowCount => this.Count(t => !t.IsHeader);

    /// <summary>The first page (and, on refresh, the changes against what is shown, so the list keeps its scroll position).</summary>
    public async Task RefreshAsync(CancellationToken ct)
    {
        var page = await _load(null, ct);
        ct.ThrowIfCancellationRequested();
        var fresh = page.Threads.Select(_wrap).ToList();
        if (!Loaded || page.NextCursor is null || RowCount <= page.Threads.Count)
        {
            _next = page.NextCursor;
            if (LoadMoreError is not null)
            {
                LoadMoreError = null;
                PagingChanged?.Invoke();
            }
        }
        else
        {
            // More than the first page is shown: keep that tail (and where it continues) so the list keeps its position.
            var ids = fresh.Select(f => f.Key).ToHashSet();
            var last = page.Threads[^1];
            var lastKey = last.SortKey ?? last.LastMessageAt;
            // In another order than newest first the tail can't be placed by date: it is kept as it is.
            fresh.AddRange(Rows.Skip(page.Threads.Count).Where(x => !ids.Contains(x.Key) && (!ByDateDesc || (x.Summary.SortKey ?? x.Summary.LastMessageAt) <= lastKey)));
        }
        _fixing = true;
        try
        {
            Merge(WithSections(fresh));
        }
        finally
        {
            _fixing = false;
        }
        Loaded = true;
    }

    /// <summary>The rows with the section headers where they belong (the same header objects every time).</summary>
    private List<ThreadItem> WithSections(List<ThreadItem> rows)
    {
        if (_groups is null) return rows;
        var list = new List<ThreadItem>(rows);
        var headers = _groups(rows.Select(r => r.Summary).ToList());
        // From the end, so the row indexes stay right.
        foreach (var (row, key, label) in headers.OrderByDescending(h => h.Row))
        {
            if (!_headers.TryGetValue(key, out var h) || h.HeaderLabel != label) _headers[key] = h = ThreadItem.Header(key, label);
            list.Insert(row, h);
        }
        return list;
    }

    /// <summary>The list is in the Hub's default order (newest first), so a page's tail can be placed by date.</summary>
    public bool ByDateDesc { get; init; } = true;

    private void Merge(List<ThreadItem> fresh)
    {
        for (var i = 0; i < fresh.Count; i++)
        {
            var f = fresh[i];
            if (i < Count && this[i].Key == f.Key)
            {
                if (this[i].Fingerprint != f.Fingerprint) this[i] = f;
                continue;
            }
            var j = -1;
            for (var k = i + 1; k < Count; k++)
                if (this[k].Key == f.Key) { j = k; break; }
            if (j >= 0)
            {
                Move(j, i);
                if (this[i].Fingerprint != f.Fingerprint) this[i] = f;
            }
            else Insert(i, f);
        }
        while (Count > fresh.Count) RemoveAt(Count - 1);
    }

    protected override void OnCollectionChanged(System.Collections.Specialized.NotifyCollectionChangedEventArgs e)
    {
        base.OnCollectionChanged(e);
        // Rows removed, added or re-pinned by an action: put the headers right once it is done.
        if (!Sections || _fixing || _fixQueued || _ui is null) return;
        _fixQueued = true;
        _ui.TryEnqueue(FixSections);
    }

    /// <summary>Moves, adds or removes the section headers so they match the rows (nothing when they already do).</summary>
    public void FixSections()
    {
        _fixQueued = false;
        if (!Sections) return;
        var rows = Rows.ToList();
        var want = WithSections(rows);
        if (want.Count == Count && want.Select((x, i) => ReferenceEquals(x, this[i])).All(x => x)) return;
        _fixing = true;
        try
        {
            for (var i = Count - 1; i >= 0; i--) if (this[i].IsHeader && !want.Contains(this[i])) RemoveAt(i);
            for (var i = 0; i < want.Count; i++)
            {
                if (!want[i].IsHeader) continue;
                var at = IndexOf(want[i]);
                if (at == i) continue;
                if (at >= 0) Move(at, i);
                else Insert(i, want[i]);
            }
        }
        finally
        {
            _fixing = false;
        }
    }

    public IAsyncOperation<LoadMoreItemsResult> LoadMoreItemsAsync(uint count) =>
        System.Runtime.InteropServices.WindowsRuntime.AsyncInfo.Run(async ct =>
        {
            if (_loading || _next is null || LoadMoreError is not null) return new LoadMoreItemsResult { Count = 0 };
            _loading = true;
            PagingChanged?.Invoke();
            var cursor = _next;
            try
            {
                var page = await _load(cursor, ct);
                var known = this.Select(t => t.Key).ToHashSet();
                var added = 0u;
                foreach (var t in page.Threads)
                {
                    if (!known.Add(t.RowKey)) continue;
                    Add(_wrap(t));
                    added++;
                }
                _next = page.NextCursor;
                return new LoadMoreItemsResult { Count = added };
            }
            catch (OperationCanceledException)
            {
                // The list was replaced or scrolled away: the same page can be asked for again.
                return new LoadMoreItemsResult { Count = 0 };
            }
            catch (PosternApiException e)
            {
                LoadMoreError = e;
                LoadFailed?.Invoke(e);
                return new LoadMoreItemsResult { Count = 0 };
            }
            finally
            {
                _loading = false;
                PagingChanged?.Invoke();
            }
        });

    /// <summary>"Try again" after a page failed.</summary>
    public async Task RetryLoadMoreAsync()
    {
        if (LoadMoreError is null || _loading) return;
        LoadMoreError = null;
        await LoadMoreItemsAsync(50).AsTask();
    }
}

/// <summary>The list's row templates: comfortable or compact (Settings → Appearance → Density), and section headers.</summary>
public sealed class ThreadTemplateSelector : DataTemplateSelector
{
    public DataTemplate? Row { get; set; }
    public DataTemplate? Header { get; set; }

    protected override DataTemplate SelectTemplateCore(object item) => item is ThreadItem { IsHeader: true } ? Header! : Row!;
    protected override DataTemplate SelectTemplateCore(object item, DependencyObject container) => SelectTemplateCore(item);
}

/// <summary>
/// A round avatar with the initials of a person, in a colour from their address (web components/ui.tsx
/// Avatar; Postern.Core.Display.Avatar). Follows the app theme.
/// </summary>
public sealed class AvatarView : Grid
{
    private readonly TextBlock _text = new()
    {
        HorizontalAlignment = HorizontalAlignment.Center,
        VerticalAlignment = VerticalAlignment.Center,
        FontWeight = FontWeights.SemiBold,
        CharacterSpacing = 10,
        TextLineBounds = TextLineBounds.Tight,
        IsTextScaleFactorEnabled = false,
    };
    private Address? _address;
    private double _size = 32;

    public AvatarView()
    {
        Children.Add(_text);
        Microsoft.UI.Xaml.Automation.AutomationProperties.SetAccessibilityView(this, Microsoft.UI.Xaml.Automation.Peers.AccessibilityView.Raw);
        ActualThemeChanged += (_, _) => Update();
        Loaded += (_, _) => Update();
        Update();
    }

    public Address? Address
    {
        get => _address;
        set
        {
            _address = value;
            Update();
        }
    }

    public double Size
    {
        get => _size;
        set
        {
            _size = value;
            Update();
        }
    }

    /// <summary>The initials shown (UI tests read it).</summary>
    public string Initials => _text.Text;

    private void Update()
    {
        Width = Height = _size;
        CornerRadius = new CornerRadius(_size / 2);
        _text.FontSize = Math.Round(_size * 0.38);
        _text.Text = Postern.Core.Display.Avatar.Initials(_address);
        var (bg, fg) = Postern.Core.Display.Avatar.Colors(_address, ActualTheme == ElementTheme.Dark);
        Background = new SolidColorBrush(Windows.UI.Color.FromArgb(255, bg.R, bg.G, bg.B));
        _text.Foreground = new SolidColorBrush(Windows.UI.Color.FromArgb(255, fg.R, fg.G, fg.B));
    }
}
