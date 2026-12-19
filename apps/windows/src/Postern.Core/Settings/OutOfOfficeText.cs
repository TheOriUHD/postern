using Postern.Core.Localization;
using Postern.Core.Models;

namespace Postern.Core.Settings;

/// <summary>The words of the out-of-office settings and the banner over the mail list.</summary>
public static class OutOfOfficeText
{
    /// <summary>Where it runs: "Runs at Gmail", "Postern's Hub answers for this mailbox …".</summary>
    public static string Via(string via) => via switch
    {
        "gmail" => Loc.Get("Ooo_ViaGmail"),
        "graph" => Loc.Get("Ooo_ViaOutlook"),
        "jmap" or "sieve" => Loc.Get("Ooo_ViaProvider"),
        _ => Loc.Get("Ooo_ViaHub"),
    };

    /// <summary>The "only some senders" option: Gmail contacts, Outlook organisation; null where there is none.</summary>
    public static string? ContactsOnlyLabel(string via) => via switch
    {
        "gmail" => Loc.Get("Ooo_ContactsOnlyGmail"),
        "graph" => Loc.Get("Ooo_ContactsOnlyOutlook"),
        _ => null,
    };

    /// <summary>Outlook takes no subject of its own.</summary>
    public static bool HasSubject(string via) => via != "graph";

    /// <summary>Outlook can answer people outside the organisation with another text.</summary>
    public static bool HasExternal(string via) => via == "graph";

    /// <summary>"Out of office is on for anna@example.com until 3 Jan" (or without "until").</summary>
    public static string Banner(string mailbox, OutOfOffice o) =>
        o.End is { } end
            ? Loc.Format("Ooo_BannerUntil", mailbox, end.ToLocalTime().ToString("g", Loc.Culture))
            : Loc.Format("Ooo_Banner", mailbox);

    /// <summary>The line under a mailbox in the list: "On until …", "Scheduled from …", "Off".</summary>
    public static string Status(OutOfOffice o)
    {
        if (!o.Enabled) return Loc.Get("Ooo_StatusOff");
        if (o.Active) return o.End is { } e ? Loc.Format("Ooo_StatusOnUntil", e.ToLocalTime().ToString("g", Loc.Culture)) : Loc.Get("Ooo_StatusOn");
        if (o.Start is { } s && s > DateTimeOffset.Now) return Loc.Format("Ooo_StatusScheduled", s.ToLocalTime().ToString("g", Loc.Culture));
        return Loc.Get("Ooo_StatusEnded");
    }
}
