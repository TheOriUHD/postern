// C# mirror of the parts of packages/protocol/src/index.ts the Windows app uses.
// Field names and optionality follow the TypeScript interfaces exactly; the JSON
// uses camelCase (see PosternJson). Enumerations that the server may extend
// (status, role, provider, …) stay strings, so a newer engine never breaks decoding.
// Keep this file in step with the protocol package; the tests decode JSON captured
// from a real engine (tests/Postern.Core.Tests/Fixtures).

using System.Text.Json;
using Postern.Core.Localization;

namespace Postern.Core.Models;

public sealed record Address
{
    public string? Name { get; init; }
    public string Email { get; init; } = "";

    /// <summary>Name when present, else the address.</summary>
    public string Display => !string.IsNullOrWhiteSpace(Name) ? Name! : Email.Length > 0 ? Email : Loc.Get("Doc_UnknownSender");
}

public sealed record ApiErrorBody
{
    public ApiError? Error { get; init; }
}

public sealed record ApiError
{
    public string Code { get; init; } = "";
    public string Message { get; init; } = "";
    public JsonElement? Details { get; init; }
    /// <summary>The Hub wrote Message for the person, in their language.</summary>
    public bool UserText { get; init; }
    /// <summary>The technical cause, for a "Details" disclosure or the log.</summary>
    public string? Detail { get; init; }
}

/// <summary>JSON names of DraftInput / Draft / prefill fields the composer sets by hand.</summary>
public static class DraftFields
{
    /// <summary>DraftInput.plainText: the body is <see cref="Text"/> (signature and quote included as text), html is "" (§7).</summary>
    public const string PlainText = "plainText";
    public const string Text = "text";
    public const string Html = "html";
}

// ─────────────────────────────────────────────── Hub info, auth ──

public sealed record HubInfo
{
    public string Name { get; init; } = "";
    public string Version { get; init; } = "";
    public int ApiVersion { get; init; }
    public List<string> Capabilities { get; init; } = [];
    public bool SetupRequired { get; init; }
    public bool? SetupCodeRequired { get; init; }
    public string? PublicUrl { get; init; }
    public HubAuthInfo Auth { get; init; } = new();
    public string? WebPushPublicKey { get; init; }
    /// <summary>"hub" or "engine" (served by a device's local mail engine).</summary>
    public string? Mode { get; init; }
    public string? HubUrl { get; init; }
    public string? EngineVersion { get; init; }
    public bool? HubOnline { get; init; }
    public int? PendingChanges { get; init; }
    /// <summary>Postern+ (hosted) Hubs only: true, and the Postern+ portal's address.</summary>
    public bool? Hosted { get; init; }
    public string? PlusPortal { get; init; }
    /// <summary>Largest file, and the most the files of one message may add up to (POSTERN_MAX_UPLOAD_MB); null on older Hubs (25 MB).</summary>
    public long? MaxUploadBytes { get; init; }
}

public sealed record HubAuthInfo
{
    public bool Password { get; init; }
    public bool Passkeys { get; init; }
    public OidcInfo? Oidc { get; init; }
    /// <summary>"invite" or "closed".</summary>
    public string Registration { get; init; } = "";
}

public sealed record OidcInfo
{
    public string Name { get; init; } = "";
}

public sealed record User
{
    public string Id { get; init; } = "";
    public string Email { get; init; } = "";
    public string Name { get; init; } = "";
    public string Role { get; init; } = "";
    public bool TotpEnabled { get; init; }
    public int PasskeyCount { get; init; }
    public DateTimeOffset CreatedAt { get; init; }
}

public sealed record Device
{
    public string Id { get; init; } = "";
    public string Name { get; init; } = "";
    /// <summary>"web" | "desktop" | "ios" | "android".</summary>
    public string Client { get; init; } = "";
    public string Platform { get; init; } = "";
    public DateTimeOffset CreatedAt { get; init; }
    public DateTimeOffset LastSeenAt { get; init; }
    public string? LastIp { get; init; }
    public bool Current { get; init; }
    public bool PushEnabled { get; init; }
}

/// <summary>Result of a sign-in; POST /api/v1/auth/app-token returns it with <see cref="Token"/>.</summary>
public sealed record AuthResult
{
    public User User { get; init; } = new();
    public Device Device { get; init; } = new();
    public string? Token { get; init; }
    /// <summary>Access-gateway (Cloudflare Access) headers to send on every request to the Hub.</summary>
    public Dictionary<string, string>? EdgeHeaders { get; init; }
    /// <summary>Zero-access: the account key sealed to the device key the app sent as device_key (base64), or null.</summary>
    public string? SealedAccountKey { get; init; }
}

// ─────────────────────────────────────────────────── Mailboxes ──

public sealed record ServerConfig
{
    public string Host { get; init; } = "";
    public int Port { get; init; }
    /// <summary>"tls" | "starttls" | "none".</summary>
    public string Security { get; init; } = "";
    public bool? InsecureSkipVerify { get; init; }
}

public sealed record BackfillState
{
    public bool Done { get; init; }
    /// <summary>0..1</summary>
    public double Progress { get; init; }
}

public sealed record Mailbox
{
    public string Id { get; init; } = "";
    public string Email { get; init; } = "";
    public string DisplayName { get; init; } = "";
    /// <summary>"imap" | "gmail" | "microsoft" | "jmap".</summary>
    public string Provider { get; init; } = "";
    public string ProviderLabel { get; init; } = "";
    /// <summary>Hex colour, the mailbox's marker on every row.</summary>
    public string Color { get; init; } = "";
    /// <summary>"connecting" | "backfilling" | "live" | "degraded" | "auth_error" | "paused".</summary>
    public string Status { get; init; } = "";
    public string? StatusMessage { get; init; }
    public DateTimeOffset? LastSyncAt { get; init; }
    public BackfillState Backfill { get; init; } = new();
    /// <summary>"default" | "all" | "vip" | "people" | "none".</summary>
    public string Notify { get; init; } = "";
    /// <summary>Notification sound for new mail: see <see cref="MailboxSounds"/>; absent on older Hubs ("default").</summary>
    public string? Sound { get; init; }
    public int SortOrder { get; init; }
    public DateTimeOffset CreatedAt { get; init; }
    public ServerConfig? Imap { get; init; }
    public ServerConfig? Smtp { get; init; }
    public string? Username { get; init; }
    /// <summary>More access beyond calendar and mailSettings (Mailbox.grants: contacts, cloud files, shared mailboxes): what is offered and what is allowed. Null on older Hubs.</summary>
    public MailboxExtras? Grants { get; init; }
    /// <summary>Provider address book state, when "contacts" is granted.</summary>
    public MailboxContactsState? Contacts { get; init; }
    /// <summary>A Microsoft shared or delegated mailbox: the id of the mailbox whose sign-in opens it.</summary>
    public string? SharedVia { get; init; }
    /// <summary>
    /// What deleting a folder does with its mail: "trash" (moved to the trash) or "keep" (Gmail: only
    /// the label goes, the conversations stay in All Mail). Missing means "trash".
    /// </summary>
    public string? FolderDelete { get; init; }
    /// <summary>
    /// Google / Outlook mailboxes: may Postern use the provider calendar? "connected", "available"
    /// ("Connect calendar" asks for it with the "calendar" grant), or null (not possible: IMAP, JMAP).
    /// </summary>
    public string? Calendar { get; init; }
    /// <summary>The same for the provider's mailbox settings (out-of-office, server filters): the "mailSettings" grant.</summary>
    public string? MailSettings { get; init; }
}

/// <summary>Mailbox.sound values (protocol MAILBOX_SOUNDS): chime, bell and ping ship with every app (apps/shared/sounds).</summary>
public static class MailboxSounds
{
    public const string Default = "default", Chime = "chime", Bell = "bell", Ping = "ping", None = "none";
    public static readonly string[] All = [Default, Chime, Bell, Ping, None];

    /// <summary>The bundled sound file for a sound ("chime.wav"), or null for default/none/unknown.</summary>
    public static string? FileName(string? sound) => sound is Chime or Bell or Ping ? sound + ".wav" : null;
}

public sealed record Space
{
    public string Id { get; init; } = "";
    public string Name { get; init; } = "";
    public string Color { get; init; } = "";
    public string? Icon { get; init; }
    public List<string> MailboxIds { get; init; } = [];
    public int SortOrder { get; init; }
}

public static class FolderRoles
{
    public const string Inbox = "inbox", Sent = "sent", Drafts = "drafts", Archive = "archive", Trash = "trash",
        Spam = "spam", All = "all", Important = "important", Starred = "starred", Custom = "custom";

    /// <summary>Whether a folder of this role shows its unread count in the sidebar, the same in
    /// every app: mail still to read (Inbox, own folders, Important, Starred), not stores of old
    /// or unwanted mail (Sent, Drafts, Archive, Trash, Spam, All Mail).</summary>
    public static bool ShowsUnread(string role) => role is Inbox or Custom or Important or Starred;
}

public sealed record Folder
{
    public string Id { get; init; } = "";
    public string MailboxId { get; init; } = "";
    public string Name { get; init; } = "";
    /// <summary>"Clients/Acme"</summary>
    public string Path { get; init; } = "";
    public string? ParentId { get; init; }
    /// <summary>See <see cref="FolderRoles"/>.</summary>
    public string Role { get; init; } = "";
    public bool Selectable { get; init; }
    public int UnreadCount { get; init; }
    public int TotalCount { get; init; }
    public bool Favorite { get; init; }
    public bool Hidden { get; init; }
    public int SortOrder { get; init; }
    /// <summary>Hex colour chosen by the user; null or "" for none.</summary>
    public string? Color { get; init; }
    /// <summary>New mail that lands in this folder (by a rule or a server filter) notifies like inbox mail.</summary>
    public bool? Notify { get; init; }

    /// <summary>The name to show: the app's own for the standard folders ("INBOX", "Deleted Items" are the
    /// provider's), the folder's for the rest. Searches and rules use <see cref="Path"/>.</summary>
    [System.Text.Json.Serialization.JsonIgnore]
    public string Title => StandardTitle ?? Name;

    /// <summary>The same with the folders it is in ("Clients › Acme").</summary>
    [System.Text.Json.Serialization.JsonIgnore]
    public string ShownPath => StandardTitle ?? (Path.Length > 0 ? Path : Name).Replace("/", " › ", StringComparison.Ordinal);

    private string? StandardTitle => Role switch
    {
        FolderRoles.Inbox => Localization.Loc.Get("FolderName_Inbox"),
        FolderRoles.Sent => Localization.Loc.Get("FolderName_Sent"),
        FolderRoles.Drafts => Localization.Loc.Get("FolderName_Drafts"),
        FolderRoles.Archive => Localization.Loc.Get("FolderName_Archive"),
        FolderRoles.Trash => Localization.Loc.Get("FolderName_Trash"),
        FolderRoles.Spam => Localization.Loc.Get("FolderName_Spam"),
        FolderRoles.All => Localization.Loc.Get("FolderName_All"),
        _ => null,
    };
}

/// <summary>A folder's synced preferences (change feed entity "folderPref", PATCH /api/v1/folders/{id}).</summary>
public sealed record FolderPref
{
    public string Id { get; init; } = "";
    public string MailboxId { get; init; } = "";
    public bool Favorite { get; init; }
    public bool Hidden { get; init; }
    public int SortOrder { get; init; }
    public string? Color { get; init; }
    public bool? Notify { get; init; }
}

/// <summary>DELETE /api/v1/folders/{id} → the folder and its subfolders that went.</summary>
public sealed record DeleteFolderResult
{
    public List<string> DeletedIds { get; init; } = [];
}

public sealed record Tag
{
    public string Id { get; init; } = "";
    public string Name { get; init; } = "";
    public string Color { get; init; } = "";
    public int SortOrder { get; init; }
}

// ─────────────────────────────────────────── Threads, messages ──

public sealed record ThreadSummary
{
    public string Id { get; init; } = "";
    public string Subject { get; init; } = "";
    public string Snippet { get; init; } = "";
    public List<Address> Participants { get; init; } = [];
    public Address LastFrom { get; init; } = new();
    public int MessageCount { get; init; }
    public int UnreadCount { get; init; }
    public DateTimeOffset LastMessageAt { get; init; }
    public List<string> MailboxIds { get; init; } = [];
    public List<string> FolderIds { get; init; } = [];
    public List<string> TagIds { get; init; } = [];
    public bool Flagged { get; init; }
    public bool HasAttachments { get; init; }
    public int DraftCount { get; init; }
    public bool InInbox { get; init; }
    public bool Pinned { get; init; }
    public bool Muted { get; init; }
    /// <summary>"Notify me about replies": new mail here notifies even when the mode, mailbox or folder stays silent (not while muted).</summary>
    public bool? NotifyReplies { get; init; }
    public DateTimeOffset? SnoozedUntil { get; init; }
    public DateTimeOffset? FollowUpAt { get; init; }
    /// <summary>"people" | "notifications" | "newsletters".</summary>
    public string Category { get; init; } = "";
    public bool IsVip { get; init; }
    public bool Screened { get; init; }
    /// <summary>Server list position; absent on older engines (use LastMessageAt).</summary>
    public DateTimeOffset? SortKey { get; init; }
    /// <summary>Flag colour 0–6 while flagged (Hubs with "listPower"); null = red (0) or an older Hub. See <see cref="Postern.Core.State.FlagColors"/>.</summary>
    public int? FlagColor { get; init; }
    /// <summary>Row colour 0–6 in the mail list ("threadColor"), set by a rule or by hand; independent of the flag.</summary>
    public int? Color { get; init; }
    /// <summary>Due date of the flag, if one was set.</summary>
    public DateTimeOffset? FlagDueAt { get; init; }
    /// <summary>The highest <see cref="Message.Risk"/> of the conversation's messages ("scamCheck"); see <see cref="RiskLevel"/>.</summary>
    public string? Risk { get; init; }
    /// <summary>Bytes of all messages (of this message in message lists).</summary>
    public long? Size { get; init; }
    /// <summary>Message lists (unit=message, conversations off): the message this row stands for; <see cref="Id"/> is still the conversation.</summary>
    public string? MessageId { get; init; }
    /// <summary>The newest message the user sent in the conversation (set while it has one in Sent; null from older Hubs).</summary>
    public DateTimeOffset? SentAt { get; init; }
    public string? SentMessageId { get; init; }
    public string? SentSnippet { get; init; }
    /// <summary>Who that message went to (To, else Cc and Bcc; max 5): the person of a row in Sent. Null from older Hubs.</summary>
    public List<Address>? SentTo { get; init; }

    /// <summary>The row as <paramref name="view"/> lists it: Sent goes by the time and the words of the user's own message,
    /// not of a reply that came later. Unchanged in every other view, and for message rows.</summary>
    public ThreadSummary ListedIn(string view) =>
        view != "sent" || MessageId is not null || SentAt is not { } at ? this
            : this with { SortKey = at, LastMessageAt = at, Snippet = SentSnippet ?? Snippet };

    /// <summary>The row's identity in a list: the message in message lists, else the conversation.</summary>
    [System.Text.Json.Serialization.JsonIgnore]
    public string RowKey => MessageId ?? Id;
}

public sealed record Attachment
{
    public string Id { get; init; } = "";
    public string Filename { get; init; } = "";
    public string ContentType { get; init; } = "";
    public long Size { get; init; }
    public bool? SizeEstimated { get; init; }
    public bool Inline { get; init; }
    public string? ContentId { get; init; }
    /// <summary>A message/rfc822 part or an .eml file: "Open" shows it as a message (GET /attachments/{id}/message).</summary>
    public bool? Message { get; init; }

    [System.Text.Json.Serialization.JsonIgnore]
    public bool IsMessage => Message == true;
}

public sealed record SecurityWarning
{
    public const string FirstTimeSender = "first_time_sender";
    public const string Impersonation = "impersonation", ReplyToMismatch = "reply_to_mismatch";
    public const string BrandImpersonation = "brand_impersonation", SuspiciousDomain = "suspicious_domain", SuspiciousLink = "suspicious_link";
    /// <summary>
    /// "display_name_spoof" | "lookalike_domain" | "link_mismatch" | "auth_failed" | "first_time_sender" |
    /// "impersonation" | "reply_to_mismatch". Newer Hubs may add kinds: any kind but first_time_sender is shown as a warning.
    /// </summary>
    public string Kind { get; init; } = "";
    public string Message { get; init; } = "";
}

public sealed record InviteAttendee
{
    public string? Name { get; init; }
    public string Email { get; init; } = "";
    public string Status { get; init; } = "";
}

public sealed record CalendarInvite
{
    public string Method { get; init; } = "";
    public string Uid { get; init; } = "";
    public string Summary { get; init; } = "";
    public DateTimeOffset Start { get; init; }
    public DateTimeOffset? End { get; init; }
    public bool AllDay { get; init; }
    public string? Location { get; init; }
    public Address? Organizer { get; init; }
    public List<InviteAttendee> Attendees { get; init; } = [];
    public string? MyStatus { get; init; }
    /// <summary>The invite is about one occurrence of a repeating event (its original start).</summary>
    public DateTimeOffset? RecurrenceId { get; init; }
    /// <summary>The event repeats (the invite carries an RRULE).</summary>
    public bool Recurring { get; init; }
    /// <summary>The RRULE as sent ("FREQ=WEEKLY;BYDAY=MO").</summary>
    public string? Rrule { get; init; }
    public string? Description { get; init; }
    /// <summary>The organizer's IANA zone; Start/End are instants either way.</summary>
    public string? TimeZone { get; init; }
    /// <summary>A COUNTER: someone proposed a new time (Start/End are the proposal).</summary>
    public bool Counter { get; init; }
}

/// <summary>GET /api/v1/messages/{id}/invite/conflicts: the mailbox calendar around the invite's time.</summary>
public sealed record InviteConflicts
{
    /// <summary>"connected" | "not_connected" | "unsupported".</summary>
    public string Calendar { get; init; } = "";
    public List<CalendarBusy> Conflicts { get; init; } = [];
    public List<CalendarBusy> DayEvents { get; init; } = [];
    public string? Error { get; init; }
}

public sealed record CalendarBusy
{
    public DateTimeOffset Start { get; init; }
    public DateTimeOffset End { get; init; }
    public bool AllDay { get; init; }
    public string? Summary { get; init; }
    /// <summary>"busy" | "tentative" | "oof" (conflicts only).</summary>
    public string? Status { get; init; }
}

/// <summary>The data of invite.respond / invite.propose / invite.removeEvent.</summary>
public sealed record InviteActionResult
{
    public string? Status { get; init; }
    /// <summary>A reply went to the organizer.</summary>
    public bool Sent { get; init; }
    /// <summary>"updated" | "not_connected" | "not_found" | "unsupported" | "failed".</summary>
    public string Calendar { get; init; } = "";
    public string? CalendarError { get; init; }
}

/// <summary>POST /api/v1/rules/{id}/run → what the rule did.</summary>
public sealed record RuleRunResult
{
    public long Matched { get; init; }
    public bool Simulated { get; init; }
    public List<string> NotRun { get; init; } = [];
}

/// <summary>GET /api/v1/mailboxes/{id}/server-filters: the mailbox's own server rules (read-only).</summary>
public sealed record ServerFilterList
{
    /// <summary>"gmail" | "graph" | "jmap" | "sieve" | "none".</summary>
    public string Source { get; init; } = "none";
    public List<ServerFilter> Filters { get; init; } = [];
    public string? ManageUrl { get; init; }
    public bool NeedsPermission { get; init; }
    public string? Error { get; init; }
}

public sealed record ServerFilter
{
    public string Id { get; init; } = "";
    public string Name { get; init; } = "";
    public string Summary { get; init; } = "";
    public bool Enabled { get; init; }
}

/// <summary>GET|PUT /api/v1/mailboxes/{id}/out-of-office.</summary>
public sealed record OutOfOffice
{
    public bool Enabled { get; init; }
    public DateTimeOffset? Start { get; init; }
    public DateTimeOffset? End { get; init; }
    public string Subject { get; init; } = "";
    public string Message { get; init; } = "";
    public string? ExternalMessage { get; init; }
    public bool? ContactsOnly { get; init; }
    /// <summary>"gmail" | "graph" | "jmap" | "sieve" | "hub".</summary>
    public string Via { get; init; } = "hub";
    /// <summary>Answering right now.</summary>
    public bool Active { get; init; }
    public bool NeedsPermission { get; init; }
    public string? Error { get; init; }
}

public sealed record ListUnsubscribe
{
    public string? Url { get; init; }
    public string? Mailto { get; init; }
    public bool OneClick { get; init; }
}

/// <summary>How likely a received message is fake (capability "scamCheck"). Absent = nothing found, or marked safe.</summary>
public static class RiskLevel
{
    public const string Suspicious = "suspicious", Dangerous = "dangerous";
}

/// <summary>What an AI model thinks of a message ("aiScreening"). It only ever adds to the Hub's checks.</summary>
public sealed record AiCheck
{
    /// <summary>"legit" | "suspicious" | "dangerous".</summary>
    public string Verdict { get; init; } = "";
    /// <summary>0 (genuine) to 100 (certainly fake).</summary>
    public double Score { get; init; }
    /// <summary>One sentence, in the account's language.</summary>
    public string Reason { get; init; } = "";
    public DateTimeOffset? CheckedAt { get; init; }

    [System.Text.Json.Serialization.JsonIgnore]
    public bool IsLegit => Verdict == "legit";
}

public sealed record Message
{
    public string Id { get; init; } = "";
    public string ThreadId { get; init; } = "";
    public string MailboxId { get; init; } = "";
    public List<string> FolderIds { get; init; } = [];
    public Address From { get; init; } = new();
    public List<Address> To { get; init; } = [];
    public List<Address> Cc { get; init; } = [];
    public List<Address> Bcc { get; init; } = [];
    public List<Address> ReplyTo { get; init; } = [];
    public string Subject { get; init; } = "";
    public DateTimeOffset Date { get; init; }
    public string Snippet { get; init; } = "";
    public bool Seen { get; init; }
    public bool Flagged { get; init; }
    public bool Answered { get; init; }
    public bool IsDraft { get; init; }
    public List<string> TagIds { get; init; } = [];
    public List<Attachment> Attachments { get; init; } = [];
    public long Size { get; init; }
    public string MessageIdHeader { get; init; } = "";
    public string? InReplyTo { get; init; }
    public List<string> References { get; init; } = [];
    public ListUnsubscribe? ListUnsubscribe { get; init; }
    public List<SecurityWarning> Warnings { get; init; } = [];
    /// <summary>
    /// The warnings shown as a "be careful" bar: all but first_time_sender, which is only a hint
    /// (web and Mac show it nowhere as a danger), so real warnings keep their weight.
    /// </summary>
    [System.Text.Json.Serialization.JsonIgnore]
    public IEnumerable<SecurityWarning> DangerWarnings => Warnings.Where(w => w.Kind != SecurityWarning.FirstTimeSender);
    /// <summary>Received mail ("scamCheck"): <see cref="RiskLevel"/>, or null.</summary>
    public string? Risk { get; init; }
    /// <summary>The part of the sender's address that says who owns it ("evil.top" in "dhl.paket.evil.top").</summary>
    public string? SenderDomain { get; init; }
    public AiCheck? AiCheck { get; init; }
    /// <summary>The user said this message is safe; <see cref="Risk"/> stays absent.</summary>
    public bool? MarkedSafe { get; init; }
    public CalendarInvite? Invite { get; init; }
    /// <summary>"available" | "fetchable" | "unavailable".</summary>
    public string BodyState { get; init; } = "";
    /// <summary>Emoji reactions to this message (capability "reactions").</summary>
    public List<MessageReaction>? Reactions { get; init; }
    /// <summary>This message is itself a reaction to another one: shown as a chip on that one, not as a card.</summary>
    public bool? IsReaction { get; init; }
    /// <summary>The sender's brand logo (BIMI): present only when the message passed DMARC for its From domain.</summary>
    public MessageBrand? Brand { get; init; }
}

/// <summary>Message.brand: a signed Hub URL serving image/svg+xml (no session needed) and whether a Verified Mark Certificate backs it.</summary>
public sealed record MessageBrand
{
    public string Logo { get; init; } = "";
    public bool Verified { get; init; }
}

public sealed record MessageBody
{
    public string MessageId { get; init; } = "";
    /// <summary>Sanitised HTML from the engine; still rendered with scripts off and a strict CSP.</summary>
    public string? Html { get; init; }
    public string? Text { get; init; }
    /// <summary>"none" | "blocked" | "loaded".</summary>
    public string RemoteContent { get; init; } = "";
    public int TrackersBlocked { get; init; }
    /// <summary>The sender asked for a read receipt (capability "readReceipts"); "pending" shows "Send receipt" / "Don't send".</summary>
    public ReadReceiptInfo? ReadReceipt { get; init; }
    /// <summary>Text bodies: 0-based line (split on "\n") where the trailing quoted history starts; null when none.</summary>
    public int? QuoteLine { get; init; }
    /// <summary>The PGP or S/MIME signature, when the message is signed.</summary>
    public MessageSignature? Signature { get; init; }
    /// <summary>"smime" | "pgp" when the message is encrypted and can't be read here.</summary>
    public string? Encrypted { get; init; }
    /// <summary>Companies behind the blocked trackers, unique, in order found; trackers recognised only by shape are counted, not named.</summary>
    public List<string>? Trackers { get; init; }
    /// <summary>Links whose tracking parameters the Hub removed (AccountSettings.stripLinkTracking).</summary>
    public int? LinksCleaned { get; init; }
}

/// <summary>A PGP or S/MIME signature as the Hub checked it.</summary>
public sealed record MessageSignature
{
    /// <summary>"pgp" | "smime".</summary>
    public string Kind { get; init; } = "";
    /// <summary>"valid" | "invalid" | "untrusted" | "unknownKey".</summary>
    public string Status { get; init; } = "";
    public string? Signer { get; init; }
    public string? Email { get; init; }
    public string? KeyId { get; init; }
    /// <summary>English technical detail for the details flyout.</summary>
    public string? Detail { get; init; }
}

/// <summary>GET /api/v1/attachments/{id}/message: an attached message, rendered like a body.</summary>
public sealed record EmbeddedMessage
{
    public string Subject { get; init; } = "";
    public Address From { get; init; } = new();
    public List<Address> To { get; init; } = [];
    public List<Address> Cc { get; init; } = [];
    /// <summary>ISO 8601, "" when unknown.</summary>
    public string Date { get; init; } = "";
    public string? Html { get; init; }
    public string? Text { get; init; }
    public int? QuoteLine { get; init; }
    public string RemoteContent { get; init; } = "";
    public int TrackersBlocked { get; init; }
    public MessageSignature? Signature { get; init; }
    public List<EmbeddedAttachment> Attachments { get; init; } = [];

    /// <summary>The body part, for the renderer.</summary>
    public MessageBody AsBody() => new() { Html = Html, Text = Text, QuoteLine = QuoteLine, RemoteContent = RemoteContent, TrackersBlocked = TrackersBlocked, Signature = Signature };
}

public sealed record EmbeddedAttachment
{
    public string Id { get; init; } = "";
    public string Filename { get; init; } = "";
    public string ContentType { get; init; } = "";
    public long Size { get; init; }
    public bool Inline { get; init; }
    public bool? Message { get; init; }
    /// <summary>Signed, relative to the Hub origin; works without a session.</summary>
    public string Url { get; init; } = "";

    /// <summary>As an ordinary attachment (download, open, save use its id).</summary>
    public Attachment AsAttachment() => new() { Id = Id, Filename = Filename, ContentType = ContentType, Size = Size, Inline = Inline, Message = Message };
}

/// <summary>GET /api/v1/messages/{id}/headers.</summary>
public sealed record MessageHeaders
{
    public MessageOrigin Origin { get; init; } = new();
    public List<HeaderLine> Headers { get; init; } = [];
}

/// <summary>Where a message came from, by the receiving server's own checks.</summary>
public sealed record MessageOrigin
{
    public string? MailedBy { get; init; }
    public string? SignedBy { get; init; }
    /// <summary>pass, fail, softfail, neutral, none, …; null when the receiving server said nothing.</summary>
    public string? Spf { get; init; }
    public string? Dkim { get; init; }
    public string? Dmarc { get; init; }
    public bool? Encrypted { get; init; }
    public string? ReturnPath { get; init; }
    public string? ListId { get; init; }
    public string? Mailer { get; init; }
}

public sealed record HeaderLine
{
    public string Name { get; init; } = "";
    public string Value { get; init; } = "";
}

/// <summary>POST /api/v1/ai/translate → the translated text of one message.</summary>
public sealed record TranslateResult
{
    public string Text { get; init; } = "";
    public string? SourceLanguage { get; init; }
}

/// <summary>An mbox / .eml / PST import into one folder (POST /api/v1/import and friends).</summary>
public sealed record ImportJob
{
    public string Id { get; init; } = "";
    public string FolderId { get; init; } = "";
    /// <summary>"mbox" | "eml" | "pst".</summary>
    public string Format { get; init; } = "";
    /// <summary>"uploading" | "running" | "done" | "failed" | "cancelled".</summary>
    public string State { get; init; } = "";
    public long Received { get; init; }
    public int Imported { get; init; }
    public int Failed { get; init; }
    public int? Total { get; init; }
    public string? Error { get; init; }

    [System.Text.Json.Serialization.JsonIgnore]
    public bool Finished => State is "done" or "failed" or "cancelled";
}

/// <summary>POST /api/v1/folders/{id}/export → a signed URL (relative to the Hub origin, 10 minutes) streaming the folder as mbox.</summary>
public sealed record ExportLink
{
    public string Url { get; init; } = "";
}

public sealed record ThreadDetail
{
    public ThreadSummary Thread { get; init; } = new();
    /// <summary>Oldest first.</summary>
    public List<Message> Messages { get; init; } = [];
    public MessageBody? NewestBody { get; init; }
}

public sealed record ThreadPage
{
    public List<ThreadSummary> Threads { get; init; } = [];
    public string? NextCursor { get; init; }
}

public sealed record CountPair
{
    public int Total { get; init; }
    public int Unread { get; init; }
}

public sealed record MailboxCount
{
    public int InboxUnread { get; init; }
}

public sealed record Counts
{
    public Dictionary<string, CountPair> Views { get; init; } = [];
    public Dictionary<string, CountPair> Splits { get; init; } = [];
    public Dictionary<string, MailboxCount> Mailboxes { get; init; } = [];
    public Dictionary<string, CountPair> Tags { get; init; } = [];
}

public sealed record CheckMailResult
{
    public List<string> MailboxIds { get; init; } = [];
}

// ───────────────────────────────────────────────────────── Sync ──

/// <summary>
/// GET /api/v1/sync/bootstrap. Only the parts the Windows app uses so far; the other
/// keys of the protocol's Bootstrap (settings, rules, drafts, …) are skipped when decoding.
/// </summary>
public sealed record Bootstrap
{
    public long Cursor { get; init; }
    public DateTimeOffset ServerTime { get; init; }
    public HubInfo Hub { get; init; } = new();
    public User User { get; init; } = new();
    public Device Device { get; init; } = new();
    public List<Mailbox> Mailboxes { get; init; } = [];
    public List<Folder> Folders { get; init; } = [];
    public List<Space> Spaces { get; init; } = [];
    public List<Tag> Tags { get; init; } = [];
    /// <summary>Favourite, hidden, order and colour of folders (the folders carry them too; these win).</summary>
    public List<FolderPref> FolderPrefs { get; init; } = [];
}

public sealed record ChangesPage
{
    public long Cursor { get; init; }
    public List<Change> Changes { get; init; } = [];
    public bool HasMore { get; init; }
}

public sealed record Change
{
    public long Seq { get; init; }
    public string Entity { get; init; } = "";
    /// <summary>"upsert" | "delete".</summary>
    public string Op { get; init; } = "";
    public string Id { get; init; } = "";
    public JsonElement? Data { get; init; }
}

public sealed record MailNotification
{
    public string Id { get; init; } = "";
    /// <summary>"mail" | "followup" | "snooze" | "sendFailed" | "system".</summary>
    public string Kind { get; init; } = "";
    public string? ThreadId { get; init; }
    public string? MessageId { get; init; }
    public string? MessageIdHeader { get; init; }
    public string? MailboxId { get; init; }
    public Address? From { get; init; }
    public string Title { get; init; } = "";
    public string Body { get; init; } = "";
    public DateTimeOffset At { get; init; }
    /// <summary>The mailbox's sound (<see cref="MailboxSounds"/>); absent = "default". "none" plays nothing.</summary>
    public string? Sound { get; init; }
    /// <summary>A summary of new mail that got no notification of its own: how many. ThreadId is then absent; open the inbox.</summary>
    public int? Count { get; init; }
}

public sealed record ThreadLookup
{
    public string ThreadId { get; init; } = "";
    public string MessageId { get; init; } = "";
}

/// <summary>An address you send from (GET /api/v1/identities), with its signatures.</summary>
public sealed record Identity
{
    public string Id { get; init; } = "";
    public string MailboxId { get; init; } = "";
    public string Email { get; init; } = "";
    public string Name { get; init; } = "";
    /// <summary>The signature for new mail (the one <see cref="SignatureNewId"/> names; "" for none).</summary>
    public string SignatureHtml { get; init; } = "";
    public string? ReplyTo { get; init; }
    public bool IsDefault { get; init; }
    public int SortOrder { get; init; }
    /// <summary>All of this address's signatures; null from an older Hub (one signature for everything).</summary>
    public List<Signature>? Signatures { get; init; }
    /// <summary>The signature for new mail and the one for replies and forwards ("" = none).</summary>
    public string? SignatureNewId { get; init; }
    public string? SignatureReplyId { get; init; }
    /// <summary>The reply/forward signature's HTML (derived from <see cref="SignatureReplyId"/>).</summary>
    public string? SignatureReplyHtml { get; init; }
    /// <summary>"above" (default) or "below" the quoted text in replies and forwards.</summary>
    public string? SignaturePlacement { get; init; }
    /// <summary>"sendAs" or "onBehalf" for an address of someone else's (shared) mailbox; null = your own.</summary>
    public string? Delegation { get; init; }
    /// <summary>The default compose font (a key of <see cref="Compose.ComposeFonts"/>, "" = the app's default; COMPOSE-HTML.md §5) and px 12/18/24 (0 = normal).</summary>
    public string ComposeFont { get; init; } = "";
    public int ComposeFontSize { get; init; }

    public static Identity FromJson(System.Text.Json.Nodes.JsonObject o) => new()
    {
        Id = (string?)o["id"] ?? "",
        MailboxId = (string?)o["mailboxId"] ?? "",
        Email = (string?)o["email"] ?? "",
        Name = (string?)o["name"] ?? "",
        SignatureHtml = (string?)o["signatureHtml"] ?? "",
        Delegation = (string?)o["delegation"],
        ReplyTo = (string?)o["replyTo"],
        IsDefault = o["isDefault"] is System.Text.Json.Nodes.JsonValue d && d.TryGetValue<bool>(out var b) && b,
        SortOrder = o["sortOrder"] is System.Text.Json.Nodes.JsonValue so && so.TryGetValue<int>(out var n) ? n : 0,
        ComposeFont = (string?)o["composeFont"] ?? "",
        ComposeFontSize = o["composeFontSize"] is System.Text.Json.Nodes.JsonValue fs && fs.TryGetValue<int>(out var px) ? px : 0,
    };

    [System.Text.Json.Serialization.JsonIgnore]
    public string Label => Postern.Core.Compose.FeatureRules.FromLabel(string.IsNullOrWhiteSpace(Name) ? Email : $"{Name} <{Email}>", Delegation);
}

/// <summary>One named signature of an identity. Ids are [a-z0-9_]{1,40}, made on the client.</summary>
public sealed record Signature
{
    public string Id { get; init; } = "";
    public string Name { get; init; } = "";
    public string Html { get; init; } = "";
}

/// <summary>{"identities":[…]} (GET /api/v1/identities).</summary>
public sealed record IdentityList
{
    public List<Identity> Identities { get; init; } = [];
}

/// <summary>An upload (POST /api/v1/uploads). Width and height: the display size in CSS px of a signature picture.</summary>
public sealed record UploadResult
{
    public string Id { get; init; } = "";
    public string Filename { get; init; } = "";
    public string ContentType { get; init; } = "";
    public long Size { get; init; }
    public string? ContentId { get; init; }
    public int Width { get; init; }
    public int Height { get; init; }
}

// ─────────────────────────────────────────────── Request bodies ──

public sealed record AppTokenRequest(string Code, string CodeVerifier);

// ─────────────────────────────────────────────── Postern+ (hosted) ──

/// <summary>GET /api/v1/plus (session): Postern+ Hubs only; 404 on a self-hosted Hub.</summary>
public sealed record PlusStatus
{
    public bool Hosted { get; init; }
    public string PortalUrl { get; init; } = "";
    /// <summary>"plus" or "family".</summary>
    public string Plan { get; init; } = "plus";
    /// <summary>Nothing is sold (free beta): no plan and no billing status is shown.</summary>
    public bool Free { get; init; }
    /// <summary>"trial", "active", "past_due", "canceled" or "read_only".</summary>
    public string Status { get; init; } = "";
    public DateTimeOffset? TrialEndsAt { get; init; }
    public DateTimeOffset? PeriodEndsAt { get; init; }
    /// <summary>"owner" (the Postern+ account holder) or "member" (a family member on the owner's Hub).</summary>
    public string Role { get; init; } = "owner";

    public bool IsMember => Role == "member";
}

/// <summary>POST /api/v1/plus/delete-account: step-up with the password or a 2FA code unless the session proved one recently.</summary>
public sealed record PlusDeleteAccountRequest
{
    public string? Password { get; init; }
    public string? Code { get; init; }
}

/// <summary>202 answer of delete-account.</summary>
public sealed record PlusDeleteAccountResponse
{
    public DateTimeOffset DeletesAt { get; init; }
    /// <summary>The portal page that shows the deletion.</summary>
    public string ManageUrl { get; init; } = "";
}

public sealed record CheckMailRequest
{
    public string? MailboxId { get; init; }
}

/// <summary>One answer of POST /api/v1/commands.</summary>
public sealed record CommandResult
{
    public string Id { get; init; } = "";
    public bool Ok { get; init; }
    public ApiError? Error { get; init; }
    public JsonElement? Data { get; init; }
}

/// <summary>POST /api/v1/commands → results in command order, and the change-feed position after the batch.</summary>
public sealed record CommandBatchResult
{
    public List<CommandResult> Results { get; init; } = [];
    public long? Cursor { get; init; }
}
