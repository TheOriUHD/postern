using System.Text.RegularExpressions;

namespace Postern.Core.Search;

/// <summary>One line under the search box: an operator, a contact, folder or tag from the engine, or a recent search.</summary>
/// <param name="Kind">"operator" | "contact" | "folder" | "tag" | "recent"</param>
/// <param name="Label">What the line says.</param>
/// <param name="Insert">What replaces the word being typed (a recent search: the whole query).</param>
public sealed record SearchSuggestion(string Kind, string Label, string Insert)
{
    /// <summary>AutoSuggestBox shows ToString() when it has no template.</summary>
    public override string ToString() => Label;
}

/// <summary>
/// The search box's rules without UI, ported from the web (packages/core util/query.ts and
/// apps/web features/mail/searchModel.ts): operator completion, what Enter does, and scoping a
/// search to the list it was started from. The engine parses the query itself.
/// </summary>
public static partial class SearchModel
{
    public static readonly IReadOnlyList<(string Op, string Example, string Description)> Operators =
    [
        ("from:", "from:alice", "Sender name or address"),
        ("to:", "to:me@example.com", "Recipient"),
        ("cc:", "cc:bob", "Copied recipient"),
        ("subject:", "subject:invoice", "Words in the subject"),
        ("has:attachment", "has:attachment", "Has attachments"),
        ("has:invite", "has:invite", "Calendar invitations"),
        ("has:link", "has:link", "Contains links"),
        ("filename:", "filename:pdf", "Attachment name or type"),
        ("is:unread", "is:unread", "Unread conversations"),
        ("is:starred", "is:starred", "Starred conversations"),
        ("is:vip", "is:vip", "From VIPs"),
        ("is:snoozed", "is:snoozed", "Snoozed conversations"),
        ("is:pinned", "is:pinned", "Pinned conversations"),
        ("in:", "in:archive", "inbox, sent, archive, trash, spam, drafts, all or a folder"),
        ("mailbox:", "mailbox:me@work.com", "One mailbox"),
        ("space:", "space:Work", "One space"),
        ("tag:", "tag:Clients", "Tagged conversations"),
        ("category:", "category:newsletters", "people, notifications or newsletters"),
        ("after:", "after:2026-01-01", "Sent after a date"),
        ("before:", "before:2026-01-31", "Sent before a date"),
        ("newer_than:", "newer_than:7d", "Within a period (d, w, m, y)"),
        ("older_than:", "older_than:1y", "Older than a period"),
        ("larger:", "larger:5M", "Bigger than a size"),
        ("smaller:", "smaller:100K", "Smaller than a size"),
        ("list:", "list:news.example.com", "Mailing list"),
    ];

    /// <summary>The word being typed at the end (quotes keep spaces inside a word).</summary>
    public static (int Start, string Text) CurrentToken(string q, int? caret = null)
    {
        var end = Math.Clamp(caret ?? q.Length, 0, q.Length);
        var inQuote = false;
        for (var i = 0; i < end; i++) if (q[i] == '"') inQuote = !inQuote;
        var start = end;
        while (start > 0)
        {
            var ch = q[start - 1];
            if (!inQuote && char.IsWhiteSpace(ch)) break;
            start--;
        }
        return (start, q[start..end]);
    }

    /// <summary>Replaces the word at the caret with <paramref name="insert"/>; a space follows unless it ends in ":".</summary>
    public static string ReplaceCurrentToken(string q, string insert, int? caret = null)
    {
        var end = Math.Clamp(caret ?? q.Length, 0, q.Length);
        var (start, _) = CurrentToken(q, end);
        var before = q[..start];
        var after = NonSpacePrefix().Replace(q[end..], "", 1);
        var spacer = insert.EndsWith(':') ? "" : " ";
        return before + insert + spacer + after.TrimStart();
    }

    /// <summary>Up to four operators that complete the word being typed (none once it has a colon).</summary>
    public static List<SearchSuggestion> LocalSuggestions(string value)
    {
        var token = CurrentToken(value).Text;
        if (token.Length == 0 || token.Contains(':')) return [];
        var lower = token.ToLowerInvariant();
        return Operators.Where(o => o.Op.StartsWith(lower, StringComparison.Ordinal) && o.Op != lower).Take(4)
            .Select(o => new SearchSuggestion("operator", $"{o.Op}  {o.Description}", o.Op)).ToList();
    }

    /// <summary>The operators first, then the engine's suggestions without repeats, at most eight.</summary>
    public static List<SearchSuggestion> Merge(IReadOnlyList<SearchSuggestion> local, IEnumerable<SearchSuggestion> server)
    {
        var seen = local.Select(l => l.Insert).ToHashSet(StringComparer.Ordinal);
        return [.. local.Concat(server.Where(s => seen.Add(s.Insert))).Take(8)];
    }

    /// <summary>A suggestion completes the query unless it still needs its value ("from:").</summary>
    public static bool Completes(SearchSuggestion s) => s.Kind == "recent" || !s.Insert.TrimEnd().EndsWith(':');

    /// <summary>The newest search first, no repeats, six at most.</summary>
    public static List<string> Remember(IEnumerable<string> recent, string q) =>
        [.. new[] { q }.Concat(recent.Where(x => x != q)).Take(6)];

    /// <summary>
    /// Searching from a list searches that list, like Gmail: the operator for the view goes in front
    /// of what was typed. The inbox and All mail search everything.
    /// </summary>
    public static string SearchScope(string view)
    {
        switch (view)
        {
            case "sent":
            case "archive":
            case "trash":
            case "spam":
                return "in:" + view;
            case "drafts":
                return "in:drafts";
            case "starred":
                return "is:starred";
            case "snoozed":
                return "is:snoozed";
        }
        if (view.StartsWith("folder:", StringComparison.Ordinal)) return "in:" + view["folder:".Length..];
        if (view.StartsWith("tag:", StringComparison.Ordinal)) return "tag:" + view["tag:".Length..];
        return "";
    }

    /// <summary>The query to run for <paramref name="typed"/> from <paramref name="view"/>.</summary>
    public static string ScopedQuery(string typed, string view, string? scopeOverride = null)
    {
        var q = typed.Trim();
        var scope = view == "search" ? "" : scopeOverride ?? SearchScope(view);
        if (q.Length == 0 || scope.Length == 0 || PlaceOperator().IsMatch(q)) return q;
        return scope + " " + q;
    }

    /// <summary>A value as the query language wants it: quoted when it has spaces or quotes.</summary>
    public static string Quote(string v) => v.Any(c => char.IsWhiteSpace(c) || c == '"') ? "\"" + v.Replace("\"", "\\\"") + "\"" : v;

    [GeneratedRegex(@"^\S*")]
    private static partial Regex NonSpacePrefix();

    [GeneratedRegex(@"(^|\s)-?(in|is|tag|mailbox|space):\S", RegexOptions.IgnoreCase)]
    private static partial Regex PlaceOperator();
}
