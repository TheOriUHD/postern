using System.Globalization;

namespace Postern.Core.Api;

/// <summary>
/// What the Hub needs to write its own text for this device: the UI language as an Accept-Language
/// header and the IANA time zone ("Europe/Berlin") for dates in reply and forward headers.
/// </summary>
public static class DeviceLocale
{
    /// <summary>The UI language, then its parent and English ("de-DE, de;q=0.9, en;q=0.5").</summary>
    public static string AcceptLanguage
    {
        get
        {
            var ui = CultureInfo.CurrentUICulture;
            if (string.IsNullOrEmpty(ui.Name)) return "en";
            var parts = new List<string> { ui.Name };
            if (!string.IsNullOrEmpty(ui.Parent?.Name) && ui.Parent.Name != ui.Name) parts.Add(ui.Parent.Name + ";q=0.9");
            if (ui.TwoLetterISOLanguageName != "en") parts.Add("en;q=0.5");
            return string.Join(", ", parts);
        }
    }

    /// <summary>The local time zone as an IANA id, "" when Windows can't map it.</summary>
    public static string TimeZone
    {
        get
        {
            var tz = TimeZoneInfo.Local;
            if (tz.HasIanaId) return tz.Id;
            return TimeZoneInfo.TryConvertWindowsIdToIanaId(tz.Id, out var iana) ? iana : "";
        }
    }
}
