using Postern.Core.Models;
using Postern.Core.Localization;

namespace Postern.Core.State;

/// <summary>What an empty conversation list says (web listModel.ts <c>EmptyKind</c>).</summary>
public enum EmptyKind { Loading, NoMailboxes, Syncing, Reconnect, Filtered, Zero, Split, Plain }

/// <summary>
/// The conversation list's rules without UI, ported from the web (apps/web features/mail/listModel.ts
/// and the spectrum names of ThreadList.tsx): section headers for pinned conversations, which empty
/// state a list deserves, how Shift extends a selection, and the unread spectrum's legend names.
/// </summary>
public static class ListModel
{
    /// <summary>How many rows at the top are pinned (the inbox shows them under their own heading).</summary>
    public static int PinnedPrefix<T>(IEnumerable<T> rows, Func<T, bool> isPinned)
    {
        var n = 0;
        foreach (var r in rows)
        {
            if (!isPinned(r)) break;
            n++;
        }
        return n;
    }

    /// <summary>
    /// Where the section headers go among <paramref name="rowCount"/> rows of which the first
    /// <paramref name="pinned"/> are pinned: "Pinned" before the first row and "Everything else"
    /// before the first unpinned one, only when there are pinned rows (web buildItems). Positions
    /// are indexes in the list with the headers in it.
    /// </summary>
    public static List<(int Index, string Key)> SectionHeaders(int rowCount, int pinned)
    {
        var list = new List<(int, string)>();
        if (pinned <= 0 || rowCount <= 0) return list;
        list.Add((0, "pinned"));
        if (pinned < rowCount) list.Add((pinned + 1, "rest"));
        return list;
    }

    /// <summary>
    /// All the headers of a list, as (row index, key, label): the header goes right before that row.
    /// <paramref name="pinnedSections"/> (the inbox): "Pinned" over the pinned rows at the top; the rest
    /// gets date headers when <paramref name="dateGroups"/>, else "Everything else" (only when there
    /// are pinned rows). Without pinned sections: date headers or none.
    /// </summary>
    public static List<(int Row, string Key, string Label)> Groups(IReadOnlyList<ThreadSummary> rows, bool pinnedSections, bool dateGroups, DateTime now, DayOfWeek firstDay)
    {
        var o = new List<(int, string, string)>();
        if (rows.Count == 0) return o;
        var pinned = pinnedSections ? PinnedPrefix(rows, r => r.Pinned) : 0;
        if (pinned > 0) o.Add((0, "pinned", Loc.Get("MailList_Pinned")));
        if (pinned >= rows.Count) return o;
        if (dateGroups)
        {
            var dates = rows.Skip(pinned).Select(DateGroups.KeyOf).ToList();
            foreach (var (row, b) in DateGroups.Headers(dates, now, firstDay)) o.Add((row + pinned, "date:" + b.Key, b.Label));
        }
        else if (pinned > 0) o.Add((pinned, "rest", Loc.Get("MailList_EverythingElse")));
        return o;
    }

    /// <summary>
    /// Which empty state an empty list deserves. The celebration ("Nothing left to sort") is only
    /// for an inbox that really was sorted: not for an account without mailboxes, a mailbox that is
    /// still downloading or cannot sign in, or a view narrowed to one mailbox.
    /// </summary>
    /// <param name="ready">The account's data is here (first sync done).</param>
    /// <param name="mailboxStatuses">Status of the mailboxes that feed this list (the space's, or the one in the filter).</param>
    public static EmptyKind EmptyKindFor(string view, string? split, bool ready, IReadOnlyList<string> mailboxStatuses, bool filtered)
    {
        if (!ready) return EmptyKind.Loading;
        if (view != "inbox") return EmptyKind.Plain;
        if (mailboxStatuses.Count == 0 && !filtered) return EmptyKind.NoMailboxes;
        if (mailboxStatuses.Any(s => s is "connecting" or "backfilling")) return EmptyKind.Syncing;
        if (mailboxStatuses.Count > 0 && mailboxStatuses.All(s => s == "auth_error")) return EmptyKind.Reconnect;
        if (!string.IsNullOrEmpty(split)) return EmptyKind.Split;
        if (filtered) return EmptyKind.Filtered;
        return EmptyKind.Zero;
    }

    /// <summary>Average download progress (0–100) of the mailboxes still downloading, for "Downloading your mail".</summary>
    public static int SyncPercent(IReadOnlyList<Mailbox> mailboxes)
    {
        var busy = mailboxes.Where(m => m.Status is "connecting" or "backfilling").ToList();
        if (busy.Count == 0) return 0;
        return (int)Math.Round(busy.Sum(m => m.Backfill.Progress) / busy.Count * 100, MidpointRounding.AwayFromZero);
    }

    /// <summary>Shift-click / Shift-X: the selection grows by everything between the anchor and <paramref name="id"/>.</summary>
    public static HashSet<string> ExtendSelection(IReadOnlyList<string> listIds, IEnumerable<string> selection, string? anchor, string id)
    {
        var next = new HashSet<string>(selection, StringComparer.Ordinal);
        var a = anchor is null ? -1 : IndexOf(listIds, anchor);
        var b = IndexOf(listIds, id);
        if (a < 0 || b < 0)
        {
            next.Add(id);
            return next;
        }
        var (lo, hi) = a < b ? (a, b) : (b, a);
        for (var i = lo; i <= hi; i++) next.Add(listIds[i]);
        return next;
    }

    /// <summary>The select menu's "Select the first" counts (web, Mac SelectMenu).</summary>
    public static readonly int[] SelectFirstCounts = [10, 25, 50, 100];

    /// <summary>"Select all" loads at most this many more pages first (web, Mac selectEverything).</summary>
    public const int SelectAllMaxPages = 100;

    /// <summary>"Select the first n" loads at most this many more pages first (Mac selectFirst).</summary>
    public const int SelectFirstMaxPages = 20;

    /// <summary>Contiguous runs of the given indices as (start, length), for selecting rows in ranges around section headers.</summary>
    public static List<(int Start, int Length)> IndexRanges(IEnumerable<int> indices)
    {
        var ranges = new List<(int, int)>();
        int start = -1, prev = -2;
        foreach (var i in indices.Distinct().Order())
        {
            if (i == prev + 1)
            {
                prev = i;
                continue;
            }
            if (start >= 0) ranges.Add((start, prev - start + 1));
            start = prev = i;
        }
        if (start >= 0) ranges.Add((start, prev - start + 1));
        return ranges;
    }

    /// <summary>A row is "visible" for Select visible only when it is wholly inside the list's viewport.</summary>
    public static bool FullyVisible(double top, double height, double viewportHeight) =>
        height > 0 && top >= -0.5 && top + height <= viewportHeight + 0.5;

    /// <summary>
    /// Loads pages until <paramref name="done"/> or the list has no more, at most <paramref name="maxPages"/>;
    /// stops when a page adds nothing (it failed or held only duplicates). Waits while a page is already
    /// on its way (the list's own scrolling), up to <paramref name="maxWaits"/> times. Returns the pages loaded
    /// (Mac WindowModel.loadMore(until:maxPages:)).
    /// </summary>
    public static async Task<int> LoadUntilAsync(Func<bool> done, Func<bool> canLoadMore, Func<bool> busy, Func<Task<int>> loadPage,
        int maxPages, Func<Task>? wait = null, int maxWaits = 300)
    {
        var pages = 0;
        var waits = 0;
        while (!done() && canLoadMore() && pages < maxPages)
        {
            if (busy())
            {
                if (++waits > maxWaits) break;
                await (wait?.Invoke() ?? Task.Delay(100));
                continue;
            }
            var added = await loadPage();
            pages++;
            if (added == 0) break;
        }
        return pages;
    }

    private static int IndexOf(IReadOnlyList<string> list, string id)
    {
        for (var i = 0; i < list.Count; i++) if (list[i] == id) return i;
        return -1;
    }

    /// <summary>
    /// Short legend names that still tell mailboxes apart: the domain when it is unique, otherwise the
    /// part before the @, and the provider too when the same address is connected twice.
    /// </summary>
    public static Dictionary<string, string> SpectrumNames(IReadOnlyList<Mailbox> mailboxes)
    {
        static Dictionary<string, int> Count(IEnumerable<string> keys)
        {
            var d = new Dictionary<string, int>(StringComparer.Ordinal);
            foreach (var k in keys) d[k] = d.GetValueOrDefault(k) + 1;
            return d;
        }
        static string Domain(string e) => e.Split('@') is { Length: > 1 } p ? p[1] : e;
        static string Local(string e) => e.Split('@')[0];
        var lower = mailboxes.Select(m => m.Email.ToLowerInvariant()).ToList();
        // Count distinct addresses: one address connected twice still has a unique name.
        var distinct = lower.Distinct(StringComparer.Ordinal).ToList();
        var domains = Count(distinct.Select(Domain));
        var locals = Count(distinct.Select(Local));
        var emails = Count(lower);
        var output = new Dictionary<string, string>(StringComparer.Ordinal);
        for (var i = 0; i < mailboxes.Count; i++)
        {
            var m = mailboxes[i];
            var e = lower[i];
            var name = domains.GetValueOrDefault(Domain(e)) == 1 ? Domain(m.Email)
                : locals.GetValueOrDefault(Local(e)) == 1 ? Local(m.Email)
                : m.Email;
            if (emails.GetValueOrDefault(e) > 1) name = $"{name} · {m.ProviderLabel}";
            output[m.Id] = name;
        }
        return output;
    }

    /// <summary>
    /// How wide each band of the unread spectrum is (web: flex-grow): its unread count, at least 4 %
    /// of the total so an empty mailbox still shows; equal bands when nothing is unread.
    /// </summary>
    public static double SpectrumWeight(int unread, int total) => total > 0 ? Math.Max(unread, total * 0.04) : 1;

    // ───────────────────────────── reading pane: position, neighbours, replies ──

    /// <summary>The conversations right after and before <paramref name="id"/>, for fetching them ahead (web neighbours).</summary>
    public static List<string> Neighbours(IReadOnlyList<string> listIds, string? id)
    {
        if (string.IsNullOrEmpty(id)) return [];
        var idx = IndexOf(listIds, id);
        if (idx < 0) return [];
        var o = new List<string>();
        if (idx + 1 < listIds.Count) o.Add(listIds[idx + 1]);
        if (idx > 0) o.Add(listIds[idx - 1]);
        return o;
    }

    /// <summary>
    /// How many conversations a view holds in all, when that is known: from the counters for the
    /// unified views, or from the list itself once its last page is loaded. null: not known (web viewTotal).
    /// </summary>
    public static int? ViewTotal(string view, string? split, string? mailbox, Counts? counts, int loaded, bool complete)
    {
        if (complete) return loaded;
        if (counts is null || !string.IsNullOrEmpty(mailbox)) return null;
        if (view == "inbox" && !string.IsNullOrEmpty(split)) return counts.Splits.GetValueOrDefault(split)?.Total;
        if (view.StartsWith("tag:", StringComparison.Ordinal)) return counts.Tags.GetValueOrDefault(view[4..])?.Total;
        return counts.Views.GetValueOrDefault(view)?.Total;
    }

    /// <summary>
    /// "2 of 10,995", or "2 of 450+" while the total is not known (web positionOf). null when the
    /// conversation is not in the list. A counter can lag behind the list for a moment: never "451 of 450".
    /// </summary>
    public static (int At, int Of, bool More)? PositionOf(int index, int loaded, int? total, bool complete)
    {
        if (index < 0 || loaded <= 0) return null;
        if (total is { } t && t >= loaded) return (index + 1, t, false);
        return (index + 1, loaded, !complete);
    }

    /// <summary>The position as the reading pane shows it: "{at} of {of}", with "+" when more exist.</summary>
    public static string PositionText((int At, int Of, bool More) p, System.Globalization.CultureInfo? culture = null)
    {
        culture ??= Loc.Culture;
        return Loc.Format("List_Position", p.At.ToString("N0", culture), p.Of.ToString("N0", culture) + (p.More ? "+" : ""));
    }

    private static readonly System.Text.RegularExpressions.Regex ReplyPrefix = new(@"^\s*((re|fwd?|aw|wg|sv|antw)\s*:\s*)+", System.Text.RegularExpressions.RegexOptions.IgnoreCase);

    private static string BareSubject(string? s) => ReplyPrefix.Replace(s ?? "", "").Trim().ToLowerInvariant();

    /// <summary>
    /// Is this outgoing message a reply in the conversation? By its draft when that is still known
    /// (<paramref name="draftThreadId"/> found), else by subject (web replyBelongsTo).
    /// </summary>
    /// <param name="draftKnown">The draft the outbox item came from is still among the drafts.</param>
    public static bool ReplyBelongsTo(string? outboxSubject, bool draftKnown, string? draftThreadId, string threadId, string? threadSubject)
    {
        if (draftKnown) return draftThreadId == threadId;
        var a = BareSubject(outboxSubject);
        return a.Length > 0 && a == BareSubject(threadSubject);
    }

    /// <summary>One entry of a conversation as the reading pane lists it: a message, or "{n} earlier messages".</summary>
    public readonly record struct FoldEntry(int Index, int More)
    {
        public bool IsMore => More > 0;
    }

    /// <summary>
    /// Long runs of read, collapsed messages fold into "{n} earlier message(s)" (web ThreadView):
    /// a run of 3 or more keeps its first message and folds the rest. The last message is never
    /// part of a run. Nothing folds when <paramref name="showAll"/>.
    /// </summary>
    /// <param name="collapsed">Per message: shown collapsed (read, not open).</param>
    public static List<FoldEntry> Fold(IReadOnlyList<bool> collapsed, bool showAll)
    {
        var o = new List<FoldEntry>();
        var run = new List<int>();
        void Flush()
        {
            if (run.Count >= 3 && !showAll)
            {
                o.Add(new FoldEntry(run[0], 0));
                o.Add(new FoldEntry(-1, run.Count - 1));
            }
            else o.AddRange(run.Select(i => new FoldEntry(i, 0)));
            run.Clear();
        }
        for (var i = 0; i < collapsed.Count; i++)
        {
            if (collapsed[i] && i != collapsed.Count - 1) run.Add(i);
            else
            {
                Flush();
                o.Add(new FoldEntry(i, 0));
            }
        }
        Flush();
        return o;
    }

    /// <summary>"1 earlier message", "{n} earlier messages".</summary>
    public static string EarlierText(int n) => Loc.Plural("List_Earlier", n);

    // ───────────────────────────── attachment thumbnails ──

    /// <summary>The sizes (longer side, pixels) the server makes thumbnails in (core attachments.ts).</summary>
    public static readonly int[] ThumbSizes = [64, 128, 256, 512, 1024];

    /// <summary>
    /// The thumbnail size to ask for so a picture fills a tile of <paramref name="px"/> (its longer
    /// side, in effective pixels) sharply at <paramref name="scale"/>: the smallest allowed size that
    /// is at least that many device pixels, at most 1024 (core thumbSize).
    /// </summary>
    public static int ThumbSize(double px, double scale = 1)
    {
        var s = double.IsFinite(scale) ? Math.Max(1, scale) : 1;
        var need = Math.Ceiling(Math.Max(1, px) * s);
        foreach (var size in ThumbSizes)
            if (size >= need) return size;
        return 1024;
    }
}
