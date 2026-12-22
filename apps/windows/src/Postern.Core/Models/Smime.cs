// S/MIME signing certificates (docs/dev/SMIME.md; protocol SmimeCertificate).

namespace Postern.Core.Models;

public sealed record SmimeCertificate
{
    public string Id { get; init; } = "";
    public List<string> Emails { get; init; } = [];
    public string Name { get; init; } = "";
    public string Issuer { get; init; } = "";
    public DateTimeOffset? NotBefore { get; init; }
    public DateTimeOffset? NotAfter { get; init; }
    public bool Expired { get; init; }
    public bool SignByDefault { get; init; }
    public string Fingerprint { get; init; } = "";
}

/// <summary>{"certificates":[…]} (GET /api/v1/smime).</summary>
public sealed record SmimeCertificateList
{
    public List<SmimeCertificate> Certificates { get; init; } = [];
}

/// <summary>{"certificate":…} (POST and PATCH /api/v1/smime).</summary>
public sealed record SmimeCertificateAnswer
{
    public SmimeCertificate Certificate { get; init; } = new();
}
