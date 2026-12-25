using System.Text.Json;
using System.Text.Json.Serialization;
using Postern.Core.Models;

namespace Postern.Core.Json;

/// <summary>
/// Source-generated System.Text.Json metadata for every type that crosses the wire
/// (camelCase, as the Hub and the engine write it; unknown properties are skipped).
/// </summary>
[JsonSourceGenerationOptions(JsonSerializerDefaults.Web, DefaultIgnoreCondition = JsonIgnoreCondition.WhenWritingNull)]
[JsonSerializable(typeof(ApiErrorBody))]
[JsonSerializable(typeof(HubInfo))]
[JsonSerializable(typeof(AuthResult))]
[JsonSerializable(typeof(Bootstrap))]
[JsonSerializable(typeof(ChangesPage))]
[JsonSerializable(typeof(MailboxList))]
[JsonSerializable(typeof(FolderList))]
[JsonSerializable(typeof(SpaceList))]
[JsonSerializable(typeof(TagList))]
[JsonSerializable(typeof(Mailbox))]
[JsonSerializable(typeof(Folder))]
[JsonSerializable(typeof(FolderPref))]
[JsonSerializable(typeof(DeleteFolderResult))]
[JsonSerializable(typeof(Space))]
[JsonSerializable(typeof(Tag))]
[JsonSerializable(typeof(ThreadSummary))]
[JsonSerializable(typeof(ThreadPage))]
[JsonSerializable(typeof(ThreadDetail))]
[JsonSerializable(typeof(Message))]
[JsonSerializable(typeof(AiCheck))]
[JsonSerializable(typeof(MessageBody))]
[JsonSerializable(typeof(EmbeddedMessage))]
[JsonSerializable(typeof(MessageHeaders))]
[JsonSerializable(typeof(TranslateResult))]
[JsonSerializable(typeof(ImportJob))]
[JsonSerializable(typeof(ExportLink))]
[JsonSerializable(typeof(Counts))]
[JsonSerializable(typeof(CheckMailResult))]
[JsonSerializable(typeof(CheckMailRequest))]
[JsonSerializable(typeof(ThreadLookup))]
[JsonSerializable(typeof(AppTokenRequest))]
[JsonSerializable(typeof(PlusStatus))]
[JsonSerializable(typeof(PlusDeleteAccountRequest))]
[JsonSerializable(typeof(PlusDeleteAccountResponse))]
[JsonSerializable(typeof(WsHello))]
[JsonSerializable(typeof(WsChanges))]
[JsonSerializable(typeof(WsNotification))]
[JsonSerializable(typeof(WsPairingRequest))]
[JsonSerializable(typeof(WsPairingOpen))]
[JsonSerializable(typeof(WsEngineStatus))]
[JsonSerializable(typeof(WsHubUpdating))]
[JsonSerializable(typeof(WsError))]
[JsonSerializable(typeof(WsAuth))]
[JsonSerializable(typeof(WsPing))]
[JsonSerializable(typeof(EngineReadyLine))]
[JsonSerializable(typeof(Dictionary<string, string>))]
[JsonSerializable(typeof(CommandBatchResult))]
[JsonSerializable(typeof(TopResults))]
[JsonSerializable(typeof(ServerSearchRequest))]
[JsonSerializable(typeof(ServerSearchResult))]
[JsonSerializable(typeof(SplitList))]
[JsonSerializable(typeof(Split))]
[JsonSerializable(typeof(AttachmentPage))]
[JsonSerializable(typeof(UploadResult))]
[JsonSerializable(typeof(Identity))]
[JsonSerializable(typeof(IdentityList))]
[JsonSerializable(typeof(InviteConflicts))]
[JsonSerializable(typeof(InviteActionResult))]
[JsonSerializable(typeof(RuleRunResult))]
[JsonSerializable(typeof(ServerFilterList))]
[JsonSerializable(typeof(OutOfOffice))]
[JsonSerializable(typeof(NudgeList))]
[JsonSerializable(typeof(CloudLink))]
[JsonSerializable(typeof(AliasList))]
[JsonSerializable(typeof(PersonCard))]
[JsonSerializable(typeof(Contact))]
[JsonSerializable(typeof(ThreadCleanupResult))]
[JsonSerializable(typeof(TemplateUseResult))]
[JsonSerializable(typeof(ReadReceiptAnswer))]
[JsonSerializable(typeof(SmimeCertificateList))]
[JsonSerializable(typeof(SmimeCertificateAnswer))]
public sealed partial class PosternJsonContext : JsonSerializerContext;

/// <summary>{"mailboxes":[…]} (GET /api/v1/mailboxes).</summary>
public sealed record MailboxList
{
    public List<Mailbox> Mailboxes { get; init; } = [];
}

/// <summary>{"folders":[…]} (GET /api/v1/folders).</summary>
public sealed record FolderList
{
    public List<Folder> Folders { get; init; } = [];
}

/// <summary>{"spaces":[…]} (GET /api/v1/spaces).</summary>
public sealed record SpaceList
{
    public List<Space> Spaces { get; init; } = [];
}

/// <summary>{"tags":[…]} (GET /api/v1/tags).</summary>
public sealed record TagList
{
    public List<Tag> Tags { get; init; } = [];
}

/// <summary>The engine's stdout protocol line (DIRECT-MODE.md §9).</summary>
public sealed record EngineReadyLine
{
    public string? Event { get; init; }
    public string? Url { get; init; }
    public string? Token { get; init; }
}
