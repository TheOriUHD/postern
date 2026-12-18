using System.Text.Json.Nodes;

namespace Postern.Core.Api;

/// <summary>
/// Zero-access (docs/dev/ZERO-ACCESS.md, phase 2): the device key, the account key K and the
/// unlock with the password, all through the local engine (it proxies the Hub's routes).
/// </summary>
public sealed partial class PosternApiClient
{
    /// <summary>Raised (on the thread of the failed call) when an answer was 423 "locked": the Hub keeps the data locked.</summary>
    public event Action? LockedAnswer;

    private PosternApiException Seen(PosternApiException e)
    {
        if (e.IsLocked) LockedAnswer?.Invoke();
        return e;
    }

    /// <summary>PUT /api/v1/devices/current/key {publicKey}: the Hub seals pushes and pairing keys to it.</summary>
    public Task RegisterDeviceKeyAsync(string publicKeyBase64, CancellationToken ct = default) =>
        SendJsonAsync(HttpMethod.Put, "/api/v1/devices/current/key", new JsonObject { ["publicKey"] = publicKeyBase64 }, ct);

    /// <summary>PUT /api/v1/engine/account-key {key}: the engine unlocks the Hub with it now and after restarts of the Hub. Null forgets it.</summary>
    public Task SetEngineAccountKeyAsync(byte[]? key, CancellationToken ct = default) =>
        SendJsonAsync(HttpMethod.Put, "/api/v1/engine/account-key", new JsonObject { ["key"] = key is null ? "" : Convert.ToBase64String(key) }, ct);

    /// <summary>
    /// POST /api/v1/engine/unlock {password}: the engine derives the keys on this computer, unlocks
    /// the Hub and returns K to keep. A wrong password is a 403 (<see cref="PosternApiException.Status"/>).
    /// </summary>
    public async Task<byte[]> UnlockWithPasswordAsync(string password, CancellationToken ct = default)
    {
        var r = await SendJsonAsync(HttpMethod.Post, "/api/v1/engine/unlock", new JsonObject { ["password"] = password }, ct).ConfigureAwait(false);
        byte[]? k = null;
        try
        {
            if (r?["accountKey"]?.GetValue<string>() is { Length: > 0 } s) k = Convert.FromBase64String(s);
        }
        catch (Exception e) when (e is FormatException or InvalidOperationException)
        {
        }
        if (k is not { Length: 32 }) throw new PosternApiException(null, "invalid_response", "The mail service unlocked your data but sent no usable key.");
        return k;
    }
}
