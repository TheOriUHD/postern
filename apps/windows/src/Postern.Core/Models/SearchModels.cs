// C# mirror of the search-depth parts of packages/protocol/src/index.ts: top results, "Search on
// server", saved searches (Split.placement) and the attachment list. Kept apart from Protocol.cs
// so the batches that touch it merge easily.

namespace Postern.Core.Models;

/// <summary>Capability names in HubInfo.capabilities for the search features.</summary>
public static class SearchCapabilities
{
    /// <summary>GET /api/v1/search/top: "Top results" above the newest-first list.</summary>
    public const string Top = "searchTop";
    /// <summary>POST /api/v1/search/server: "Search on server".</summary>
    public const string Server = "searchServer";
    /// <summary>Splits with placement "sidebar" (saved searches), view "saved:&lt;id&gt;".</summary>
    public const string SavedSearches = "savedSearches";
    /// <summary>GET /api/v1/attachments: every attachment across mailboxes.</summary>
    public const string AttachmentList = "attachmentList";
}

/// <summary>GET /api/v1/search/top?q=&amp;space=&amp;mailbox=&amp;limit=3.</summary>
public sealed record TopResults
{
    public List<ThreadSummary> Threads { get; init; } = [];
}

/// <summary>POST /api/v1/search/server body.</summary>
public sealed record ServerSearchRequest
{
    public string Q { get; init; } = "";
    public string? Space { get; init; }
    /// <summary>One id, or several joined by commas.</summary>
    public string? Mailbox { get; init; }
    public int? Limit { get; init; }
}

public sealed record ServerSearchMailbox
{
    public string MailboxId { get; init; } = "";
    /// <summary>"searched" | "unsupported" | "failed".</summary>
    public string Status { get; init; } = "";
    public int? Matches { get; init; }
    public string? Error { get; init; }
}

/// <summary>POST /api/v1/search/server answer.</summary>
public sealed record ServerSearchResult
{
    /// <summary>Newest first; includes matches that were already stored.</summary>
    public List<ThreadSummary> Threads { get; init; } = [];
    public List<ServerSearchMailbox> Mailboxes { get; init; } = [];
}

/// <summary>Split (inbox tab) or saved search (placement "sidebar").</summary>
public sealed record Split
{
    public const string Sidebar = "sidebar";
    public const string Inbox = "inbox";

    public string Id { get; init; } = "";
    public string Name { get; init; } = "";
    public bool Builtin { get; init; }
    public string? Query { get; init; }
    // set, not init: the source generator would write false for a missing "enabled".
    public bool Enabled { get; set; } = true;
    public int SortOrder { get; init; }
    /// <summary>"sidebar": a saved search in the sidebar; absent or "inbox": an inbox tab.</summary>
    public string? Placement { get; init; }

    public bool IsSavedSearch => Placement == Sidebar;
}

/// <summary>{"splits":[…]} (GET /api/v1/splits).</summary>
public sealed record SplitList
{
    public List<Split> Splits { get; init; } = [];
}

/// <summary>The kind filter of the attachment list (protocol AttachmentKind).</summary>
public static class AttachmentKinds
{
    public const string All = "all";
    public const string Image = "image";
    public const string Pdf = "pdf";
    public const string Document = "document";
    public const string Spreadsheet = "spreadsheet";
    public const string Presentation = "presentation";
    public const string Archive = "archive";
    public const string Audio = "audio";
    public const string Video = "video";
    public const string Other = "other";

    /// <summary>The filter choices, in the order the attachment view shows them.</summary>
    public static readonly IReadOnlyList<string> Filters = [All, Image, Pdf, Document, Spreadsheet, Presentation, Archive, Other];
}

/// <summary>One file of GET /api/v1/attachments (an Attachment with where it came from).</summary>
public sealed record AttachmentListItem
{
    public string Id { get; init; } = "";
    public string Filename { get; init; } = "";
    public string ContentType { get; init; } = "";
    public long Size { get; init; }
    public bool? SizeEstimated { get; init; }
    public bool Inline { get; init; }
    public string? ContentId { get; init; }
    /// <summary>An AttachmentKind other than "all"; strings, so a newer Hub's kinds still decode.</summary>
    public string Kind { get; set; } = AttachmentKinds.Other;
    public string MessageId { get; init; } = "";
    public string ThreadId { get; init; } = "";
    public string MailboxId { get; init; } = "";
    public Address From { get; set; } = new();
    public string Subject { get; init; } = "";
    public DateTimeOffset Date { get; init; }

    /// <summary>The plain Attachment, for the open and save paths the reading pane uses.</summary>
    public Attachment AsAttachment() => new()
    {
        Id = Id, Filename = Filename, ContentType = ContentType, Size = Size, SizeEstimated = SizeEstimated, Inline = Inline, ContentId = ContentId,
    };
}

/// <summary>GET /api/v1/attachments page.</summary>
public sealed record AttachmentPage
{
    public List<AttachmentListItem> Attachments { get; init; } = [];
    public string? NextCursor { get; init; }
}
