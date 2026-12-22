using System.Text.Json.Nodes;
using Postern.Core.Models;

namespace Postern.Core.Compose;

/// <summary>
/// S/MIME signing as the compose window and Settings see it (docs/dev/SMIME.md). A draft's
/// <c>sign</c> is null until the person changes the toggle: then the certificate of the From
/// address decides, on whichever device sends.
/// </summary>
public static class Signing
{
    public const string Field = "sign";

    /// <summary>A certificate that runs out within this many days is warned about.</summary>
    public const int WarnDays = 30;

    public enum Expiry { Fine, Soon, Expired }

    public static Expiry ExpiryOf(SmimeCertificate c, DateTimeOffset now)
    {
        if (c.Expired || c.NotAfter is { } end && end <= now) return Expiry.Expired;
        return c.NotAfter is { } until && until - now <= TimeSpan.FromDays(WarnDays) ? Expiry.Soon : Expiry.Fine;
    }

    /// <summary>The certificate for a From address, or null.</summary>
    public static SmimeCertificate? For(IReadOnlyList<SmimeCertificate>? certificates, string? email) =>
        string.IsNullOrEmpty(email) ? null : certificates?.FirstOrDefault(c => c.Emails.Contains(email, StringComparer.OrdinalIgnoreCase));

    /// <summary>
    /// The toggle shows for an address with a certificate that still works, and while signing was
    /// asked for, so it can be turned off (web: Composer showSign).
    /// </summary>
    public static bool ToggleShown(SmimeCertificate? certificate, bool? sign) => certificate is { Expired: false } || sign == true;

    public static bool ToggleOn(SmimeCertificate? certificate, bool? sign) =>
        sign ?? certificate is { SignByDefault: true, Expired: false };

    public static void Write(JsonObject draft, bool? sign)
    {
        if (sign is { } on) draft[Field] = on;
    }

    /// <summary>The choice a saved draft or a kept copy carries (null: none).</summary>
    public static bool? Read(JsonObject draft) =>
        draft[Field] is JsonValue v && v.TryGetValue<bool>(out var on) ? on : null;
}
