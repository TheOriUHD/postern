using System.Text.RegularExpressions;
using Postern.Core.Localization;
using Postern.Core.Models;

namespace Postern.Core.Search;

/// <summary>
/// The parts of a search's results beyond the newest-first list: "Top results" above it, the
/// conversations "Search on server" found below it, saved searches in the sidebar and the
/// attachment list's helpers. No UI.
/// </summary>
public static partial class SearchResults
{
    /// <summary>At most this many top results are shown.</summary>
    public const int TopLimit = 3;

    /// <summary>True when the query has a word to rank by (a positive free word or phrase); operators alone have no relevance.</summary>
    public static bool HasFreeText(string? q)
    {
        if (string.IsNullOrWhiteSpace(q)) return false;
        foreach (Match m in Token().Matches(q))
        {
            if (m.Groups[1].Value == "-" || m.Groups[2].Success) continue;
            var v = (m.Groups[3].Success ? m.Groups[3].Value : m.Groups[4].Value).Trim('(', ')').Trim();
            if (v.Length > 0 && !AndOr().IsMatch(v)) return true;
        }
        return false;
    }

    /// <summary>Top results to show: at most <see cref="TopLimit"/>, no repeats.</summary>
    public static List<ThreadSummary> Top(IEnumerable<ThreadSummary> threads) =>
        [.. threads.Where(t => t.Id.Length > 0).DistinctBy(t => t.Id).Take(TopLimit)];

    /// <summary>
    /// What "Search on server" adds below the list: its conversations without those the list
    /// already shows (or that an earlier answer added), newest first as the Hub sent them.
    /// </summary>
    public static List<ThreadSummary> NewFromServer(IEnumerable<ThreadSummary> server, IEnumerable<string> shownIds)
    {
        var seen = shownIds.ToHashSet(StringComparer.Ordinal);
        return [.. server.Where(t => t.Id.Length > 0 && seen.Add(t.Id))];
    }

    /// <summary>
    /// A short note per mailbox that could not search on the server ("Couldn't search
    /// me@example.com: …", "me@example.com can't search on the server"); empty when all answered.
    /// </summary>
    public static List<string> ServerNotes(ServerSearchResult r, Func<string, string?> mailboxEmail)
    {
        var notes = new List<string>();
        foreach (var m in r.Mailboxes)
        {
            var who = mailboxEmail(m.MailboxId) is { Length: > 0 } e ? e : m.MailboxId;
            switch (m.Status)
            {
                case "failed":
                    notes.Add(string.IsNullOrWhiteSpace(m.Error) ? Loc.Format("MailSearch_ServerFailed", who) : Loc.Format("MailSearch_ServerFailedWhy", who, m.Error));
                    break;
                case "unsupported":
                    notes.Add(Loc.Format("MailSearch_ServerUnsupported", who));
                    break;
            }
        }
        return notes;
    }

    // ─────────────────────────────────────────── saved searches ──

    /// <summary>The saved searches of the sidebar (placement "sidebar"), in their order.</summary>
    public static List<Split> SavedSearches(IEnumerable<Split> splits) =>
        [.. splits.Where(s => s.IsSavedSearch && s.Id.Length > 0).OrderBy(s => s.SortOrder).ThenBy(s => s.Name, StringComparer.CurrentCultureIgnoreCase)];

    /// <summary>The inbox's tabs: enabled splits that are not saved searches, in their order.</summary>
    public static List<Split> InboxSplits(IEnumerable<Split> splits) =>
        [.. splits.Where(s => !s.IsSavedSearch && s.Enabled && s.Id.Length > 0).OrderBy(s => s.SortOrder)];

    /// <summary>The list view of a saved search.</summary>
    public static string SavedView(string id) => "saved:" + id;

    /// <summary>The saved search's id of a "saved:&lt;id&gt;" view, else null.</summary>
    public static string? SavedId(string? view) => view is not null && view.StartsWith("saved:", StringComparison.Ordinal) && view.Length > 6 ? view[6..] : null;

    /// <summary>A name for a new saved search: the query without its operators' clutter, at most 40 characters.</summary>
    public static string SuggestedName(string q)
    {
        var terms = SearchModel.SearchTerms(q);
        var name = terms.Count > 0 ? string.Join(" ", OrderInQuery(q, terms)) : q.Trim();
        return name.Length > 40 ? name[..40].TrimEnd() + "…" : name;
    }

    private static IEnumerable<string> OrderInQuery(string q, List<string> terms)
    {
        var lower = q.ToLowerInvariant();
        return terms.OrderBy(t => lower.IndexOf(t, StringComparison.Ordinal));
    }

    // ─────────────────────────────────────────── attachments ──

    /// <summary>The subject of a new message forwarding one file.</summary>
    public static string ForwardSubject(string filename) => "Fwd: " + (string.IsNullOrWhiteSpace(filename) ? Loc.Get("MailRead_Attachment") : filename.Trim());

    /// <summary>Segoe Fluent Icons glyph for an attachment kind.</summary>
    public static string KindGlyph(string kind) => kind switch
    {
        AttachmentKinds.Image => "\uEB9F",
        AttachmentKinds.Pdf => "\uEA90",
        AttachmentKinds.Document => "\uE8A5",
        AttachmentKinds.Spreadsheet => "\uE80A",
        AttachmentKinds.Presentation => "\uE8FD",
        AttachmentKinds.Archive => "\uF012",
        AttachmentKinds.Audio => "\uE8D6",
        AttachmentKinds.Video => "\uE714",
        _ => "\uE7C3",
    };

    /// <summary>The kind filter's label.</summary>
    public static string KindLabel(string kind) => kind switch
    {
        AttachmentKinds.All => Loc.Get("AttachmentsView_KindAll"),
        AttachmentKinds.Image => Loc.Get("AttachmentsView_KindImage"),
        AttachmentKinds.Pdf => Loc.Get("AttachmentsView_KindPdf"),
        AttachmentKinds.Document => Loc.Get("AttachmentsView_KindDocument"),
        AttachmentKinds.Spreadsheet => Loc.Get("AttachmentsView_KindSpreadsheet"),
        AttachmentKinds.Presentation => Loc.Get("AttachmentsView_KindPresentation"),
        AttachmentKinds.Archive => Loc.Get("AttachmentsView_KindArchive"),
        _ => Loc.Get("AttachmentsView_KindOther"),
    };

    [GeneratedRegex("(-?)(?:([a-z_]+):)?(?:\"([^\"]*)\"|(\\S+))", RegexOptions.IgnoreCase)]
    private static partial Regex Token();

    [GeneratedRegex("^(or|and)$", RegexOptions.IgnoreCase)]
    private static partial Regex AndOr();
}
