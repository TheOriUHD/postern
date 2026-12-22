using System.Text.Json.Nodes;
using Postern.Core.Json;
using Postern.Core.Models;

namespace Postern.Core.Api;

/// <summary>Signing certificates (docs/dev/SMIME.md). The engine passes these on to the Hub.</summary>
public sealed partial class PosternApiClient
{
    public async Task<List<SmimeCertificate>> GetSmimeCertificatesAsync(CancellationToken ct = default) =>
        (await SendAsync(HttpMethod.Get, "/api/v1/smime", null, PosternJsonContext.Default.SmimeCertificateList, ct).ConfigureAwait(false)).Certificates;

    /// <summary>Adds a .p12 / .pfx file; a certificate for the same address is replaced. 400 carries a message to show as it is.</summary>
    public async Task<SmimeCertificate> AddSmimeCertificateAsync(byte[] file, string password, CancellationToken ct = default)
    {
        var body = new JsonObject { ["data"] = Convert.ToBase64String(file), ["password"] = password };
        return (await SendAsync(HttpMethod.Post, "/api/v1/smime", body.ToJsonString(), PosternJsonContext.Default.SmimeCertificateAnswer, ct).ConfigureAwait(false)).Certificate;
    }

    public async Task<SmimeCertificate> SetSmimeSignByDefaultAsync(string id, bool on, CancellationToken ct = default) =>
        (await SendAsync(HttpMethod.Patch, "/api/v1/smime/" + Uri.EscapeDataString(id), new JsonObject { ["signByDefault"] = on }.ToJsonString(),
            PosternJsonContext.Default.SmimeCertificateAnswer, ct).ConfigureAwait(false)).Certificate;

    public Task RemoveSmimeCertificateAsync(string id, CancellationToken ct = default) =>
        SendJsonAsync(HttpMethod.Delete, "/api/v1/smime/" + Uri.EscapeDataString(id), null, ct);
}
