using System.Text.Json;
using Postern.Core.Json;

namespace Postern.Core.Models;

/// <summary>
/// Messages the engine sends on GET /api/v1/ws (protocol ServerWsMessage). The
/// client authenticates with {"type":"auth","token":…} as its first message.
/// </summary>
public abstract record ServerWsMessage
{
    /// <summary>Parses one text frame; null for anything that is not a JSON object with a type.</summary>
    public static ServerWsMessage? Parse(string text)
    {
        JsonElement root;
        try
        {
            using var doc = JsonDocument.Parse(text);
            root = doc.RootElement.Clone();
        }
        catch (JsonException)
        {
            return null;
        }
        if (root.ValueKind != JsonValueKind.Object || !root.TryGetProperty("type", out var t) || t.ValueKind != JsonValueKind.String)
            return null;
        var ctx = PosternJsonContext.Default;
        try
        {
            return t.GetString() switch
            {
                "hello" => root.Deserialize(ctx.WsHello),
                "changes" => root.Deserialize(ctx.WsChanges),
                "notification" => root.Deserialize(ctx.WsNotification),
                "pairing.request" => root.Deserialize(ctx.WsPairingRequest),
                "pairing.open" => root.Deserialize(ctx.WsPairingOpen),
                "session.revoked" => new WsSessionRevoked(),
                "pong" => new WsPong(),
                "engine.status" => root.Deserialize(ctx.WsEngineStatus),
                "hub.updating" => root.Deserialize(ctx.WsHubUpdating),
                "error" => root.Deserialize(ctx.WsError),
                "account.locked" => new WsAccountLocked(),
                "account.unlocked" => new WsAccountUnlocked(),
                var other => new WsUnknown { Type = other ?? "" },
            };
        }
        catch (JsonException)
        {
            return null;
        }
    }
}

public sealed record WsHello : ServerWsMessage
{
    public long Cursor { get; init; }
    public DateTimeOffset ServerTime { get; init; }
    public string DeviceId { get; init; } = "";
    /// <summary>Zero-access: the Hub keeps this account's data locked and the engine holds no account key to unlock it.</summary>
    public bool Locked { get; init; }
}

public sealed record WsChanges : ServerWsMessage
{
    public long Cursor { get; init; }
}

public sealed record WsNotification : ServerWsMessage
{
    public MailNotification Notification { get; init; } = new();
}

public sealed record WsPairingRequest : ServerWsMessage
{
    public string ClaimId { get; init; } = "";
    public string DeviceName { get; init; } = "";
    public string Client { get; init; } = "";
    public DateTimeOffset ExpiresAt { get; init; }
    public string? Code { get; init; }
    /// <summary>The new device's P-256 public key (base64): seal the account key to it when approving.</summary>
    public string? PublicKey { get; init; }
}

/// <summary>The sign-in requests still waiting for an answer: the question for any other one closes.</summary>
public sealed record WsPairingOpen : ServerWsMessage
{
    public IReadOnlyList<string> ClaimIds { get; init; } = [];
}

public sealed record WsSessionRevoked : ServerWsMessage;

/// <summary>The Hub is about to restart (an update, usually), or won't after all.</summary>
public sealed record WsHubUpdating : ServerWsMessage
{
    public bool Updating { get; init; }
}

/// <summary>Zero-access: the Hub is locked and the engine can't unlock it (no account key, or a stale one). Ask for the password.</summary>
public sealed record WsAccountLocked : ServerWsMessage;

/// <summary>Zero-access: the engine unlocked the Hub (with the account key, or the password from another window).</summary>
public sealed record WsAccountUnlocked : ServerWsMessage;

public sealed record WsPong : ServerWsMessage;

/// <summary>Engine mode only: whether the Hub is reachable and how many local changes wait for it.</summary>
public sealed record WsEngineStatus : ServerWsMessage
{
    public bool HubOnline { get; init; }
    public int PendingChanges { get; init; }
    public DateTimeOffset? LastSyncAt { get; init; }
}

public sealed record WsError : ServerWsMessage
{
    public string Code { get; init; } = "";
    public string Message { get; init; } = "";
}

/// <summary>A type this client does not know yet (newer engine): ignored.</summary>
public sealed record WsUnknown : ServerWsMessage
{
    public string Type { get; init; } = "";
}

public sealed record WsAuth(string Type, string Token);
public sealed record WsPing(string Type);
