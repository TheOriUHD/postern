namespace Postern.Core.Settings;

/// <summary>
/// The account setting <c>timeZone</c>: the IANA zone the user is in. Quiet hours and rule times on
/// the Hub use it, so the app reports this computer's zone when it starts.
/// </summary>
public static class UserTimeZone
{
    /// <summary>The IANA id of <paramref name="zone"/> (Windows ids are converted), or null when there is none.</summary>
    public static string? IanaId(TimeZoneInfo zone)
    {
        if (zone.HasIanaId) return zone.Id;
        return TimeZoneInfo.TryConvertWindowsIdToIanaId(zone.Id, out var iana) ? iana : null;
    }

    /// <summary>The zone to report, or null when the account already has it (or it is unknown).</summary>
    public static string? ToReport(string? accountZone, TimeZoneInfo local)
    {
        var id = IanaId(local);
        return string.IsNullOrEmpty(id) || id == accountZone ? null : id;
    }
}
