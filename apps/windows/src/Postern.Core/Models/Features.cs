// Send flow extras, reactions, nudges, cloud links, provider contacts, shared mailboxes and
// alias discovery (protocol: sendAndArchive … aliasDiscovery). Same naming rules as Protocol.cs.

namespace Postern.Core.Models;

/// <summary>Protocol Capability names the app gates its UI on (HubInfo.capabilities).</summary>
public static class Caps
{
    public const string SendAndArchive = "sendAndArchive", ReadReceipts = "readReceipts", TemplateAttachments = "templateAttachments",
        Nudges = "nudges", ThreadCleanup = "threadCleanup", Reactions = "reactions", CloudLinks = "cloudLinks",
        ProviderContacts = "providerContacts", SharedMailboxes = "sharedMailboxes", AliasDiscovery = "aliasDiscovery",
        SignatureLibrary = "signatureLibrary";
}

/// <summary>Protocol MailboxExtra values.</summary>
public static class MailboxExtra
{
    public const string Contacts = "contacts", CloudFiles = "cloudFiles", SharedMailboxes = "sharedMailboxes";
    public static readonly string[] All = [Contacts, CloudFiles, SharedMailboxes];
}

public sealed record MailboxExtras
{
    public List<string> Available { get; init; } = [];
    public List<string> Granted { get; init; } = [];
}

public sealed record MailboxContactsState
{
    public int Count { get; init; }
    public DateTimeOffset? SyncedAt { get; init; }
    public string? Error { get; init; }
}

public sealed record MessageReaction
{
    public string Emoji { get; init; } = "";
    /// <summary>Who reacted, when known (Outlook gives only a count for others).</summary>
    public List<Address> From { get; init; } = [];
    public int Count { get; init; }
    public bool Mine { get; init; }
}

public sealed record ReadReceiptInfo
{
    public string To { get; init; } = "";
    /// <summary>"pending" | "sent" | "declined".</summary>
    public string State { get; init; } = "";
}

/// <summary>GET /api/v1/nudges: a conversation where your message is the newest one, with no reply yet.</summary>
public sealed record Nudge
{
    public ThreadSummary Thread { get; init; } = new();
    public DateTimeOffset SentAt { get; init; }
    public List<Address> To { get; init; } = [];
}

public sealed record NudgeList
{
    public List<Nudge> Nudges { get; init; } = [];
}

/// <summary>POST /api/v1/cloud-links: the file in OneDrive / Google Drive and its view-only link.</summary>
public sealed record CloudLink
{
    public string Url { get; init; } = "";
    public string Filename { get; init; } = "";
    public long Size { get; init; }
    /// <summary>"onedrive" | "googledrive".</summary>
    public string Provider { get; init; } = "";
    /// <summary>"anyone" | "organization".</summary>
    public string Scope { get; init; } = "";
}

/// <summary>GET /api/v1/mailboxes/{id}/aliases: a send-as address the provider knows.</summary>
public sealed record DiscoveredAlias
{
    public string Email { get; init; } = "";
    public string? Name { get; init; }
    public bool Verified { get; init; }
    public bool Primary { get; init; }
    public bool HasIdentity { get; init; }
}

public sealed record AliasList
{
    public List<DiscoveredAlias> Aliases { get; init; } = [];
    public bool Supported { get; init; }
}

public sealed record ContactPhone
{
    public string? Label { get; init; }
    public string Number { get; init; } = "";
}

public sealed record ContactPostal
{
    public string? Label { get; init; }
    public string Text { get; init; } = "";
}

/// <summary>Protocol Contact (GET /contacts, /contacts/{id}, /contacts/lookup).</summary>
public sealed record Contact
{
    public string Id { get; init; } = "";
    public string? Name { get; init; }
    public List<string> Emails { get; init; } = [];
    public bool Vip { get; init; }
    public bool Blocked { get; init; }
    public bool AllowImages { get; init; }
    /// <summary>"allowed" | "blocked" | "pending" | "none".</summary>
    public string? Screening { get; init; }
    public DateTimeOffset? LastContactedAt { get; init; }
    public int MessageCount { get; init; }
    public int SentCount { get; init; }
    /// <summary>"mail" | "google" | "microsoft" | "carddav".</summary>
    public List<string>? Sources { get; init; }
    public List<ContactPhone>? Phones { get; init; }
    public string? Company { get; init; }
    public string? JobTitle { get; init; }
    public List<ContactPostal>? Addresses { get; init; }
    /// <summary>"1990-04-02" or "--04-02".</summary>
    public string? Birthday { get; init; }
    public string? WebUrl { get; init; }

    /// <summary>Every address, without repeats.</summary>
    public List<string> AllEmails() =>
        [.. Emails.Where(e => !string.IsNullOrWhiteSpace(e)).Distinct(StringComparer.OrdinalIgnoreCase)];
}

public sealed record PersonCardFile
{
    public Attachment Attachment { get; init; } = new();
    public string MessageId { get; init; } = "";
    public string ThreadId { get; init; } = "";
    public DateTimeOffset Date { get; init; }
    public bool FromMe { get; init; }
}

/// <summary>GET /api/v1/contacts/{id} and /contacts/lookup?email=.</summary>
public sealed record PersonCard
{
    public Contact Contact { get; init; } = new();
    public List<ThreadSummary> RecentThreads { get; init; } = [];
    public List<PersonCardFile>? RecentFiles { get; init; }
}

/// <summary>POST /api/v1/threads/{id}/cleanup → the messages that are (or would be) moved to Trash.</summary>
public sealed record ThreadCleanupResult
{
    public List<string> MessageIds { get; init; } = [];
}

/// <summary>A file uploaded for a draft (protocol Upload).</summary>
public sealed record UploadInfo
{
    public string Id { get; init; } = "";
    public string Filename { get; init; } = "";
    public string ContentType { get; init; } = "";
    public long Size { get; init; }
    public string? ContentId { get; init; }
}

/// <summary>POST /api/v1/templates/{id}/use → fresh copies of the template's files.</summary>
public sealed record TemplateUseResult
{
    public List<UploadInfo> Attachments { get; init; } = [];
}

public sealed record ReadReceiptAnswer
{
    public string State { get; init; } = "";
}
