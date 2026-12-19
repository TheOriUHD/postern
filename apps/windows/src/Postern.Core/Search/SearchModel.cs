using System.Text.RegularExpressions;
using Postern.Core.Localization;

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
        ("from:", "from:alice", Loc.Get("SearchOp_From")),
        ("to:", "to:me@example.com", Loc.Get("SearchOp_To")),
        ("cc:", "cc:bob", Loc.Get("SearchOp_Cc")),
        ("subject:", "subject:invoice", Loc.Get("SearchOp_Subject")),
        ("body:", "body:invoice", Loc.Get("SearchOp_Body")),
        ("has:attachment", "has:attachment", Loc.Get("SearchOp_HasAttachment")),
        ("has:invite", "has:invite", Loc.Get("SearchOp_HasInvite")),
        ("has:link", "has:link", Loc.Get("SearchOp_HasLink")),
        ("has:pdf", "has:pdf", Loc.Get("SearchOp_HasPdf")),
        ("has:document", "has:document", Loc.Get("SearchOp_HasDocument")),
        ("has:spreadsheet", "has:spreadsheet", Loc.Get("SearchOp_HasSpreadsheet")),
        ("has:presentation", "has:presentation", Loc.Get("SearchOp_HasPresentation")),
        ("has:image", "has:image", Loc.Get("SearchOp_HasImage")),
        ("filename:", "filename:pdf", Loc.Get("SearchOp_Filename")),
        ("is:unread", "is:unread", Loc.Get("SearchOp_IsUnread")),
        ("is:starred", "is:starred", Loc.Get("SearchOp_IsStarred")),
        ("is:vip", "is:vip", Loc.Get("SearchOp_IsVip")),
        ("is:snoozed", "is:snoozed", Loc.Get("SearchOp_IsSnoozed")),
        ("is:pinned", "is:pinned", Loc.Get("SearchOp_IsPinned")),
        ("in:", "in:archive", "inbox, sent, archive, trash, spam, drafts, all or a folder"),
        ("mailbox:", "mailbox:me@work.com", Loc.Get("SearchOp_Mailbox")),
        ("space:", "space:Work", Loc.Get("SearchOp_Space")),
        ("tag:", "tag:Clients", Loc.Get("SearchOp_Tag")),
        ("category:", "category:newsletters", "people, notifications or newsletters"),
        ("after:", "after:2026-01-01", Loc.Get("SearchOp_After")),
        ("before:", "before:2026-01-31", Loc.Get("SearchOp_Before")),
        ("newer_than:", "newer_than:7d", "Within a period (d, w, m, y)"),
        ("older_than:", "older_than:1y", Loc.Get("SearchOp_OlderThan")),
        ("larger:", "larger:5M", Loc.Get("SearchOp_Larger")),
        ("smaller:", "smaller:100K", Loc.Get("SearchOp_Smaller")),
        ("list:", "list:news.example.com", Loc.Get("SearchOp_List")),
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

    /// <summary>How many recent searches a device keeps.</summary>
    public const int RecentLimit = 8;

    /// <summary>The newest search first, no repeats, <see cref="RecentLimit"/> at most.</summary>
    public static List<string> Remember(IEnumerable<string> recent, string q) =>
        [.. new[] { q }.Concat(recent.Where(x => x != q)).Take(RecentLimit)];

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
