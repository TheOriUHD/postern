using Postern.Core.Localization;

namespace Postern.Core.Settings;

/// <summary>One settings section: the id used by --open settings:&lt;id&gt;, its label, group and search words.</summary>
/// <remarks>
/// <paramref name="LabelKey"/> and <paramref name="GroupKey"/> are text keys (see <see cref="Loc"/>);
/// <see cref="Keywords"/> are the English search words, and the language's own words come from
/// <c>LabelKey + "_Keywords"</c>.
/// </remarks>
public sealed record SettingsSection(string Id, string LabelKey, string GroupKey, string Glyph, bool AdminOnly = false, string Keywords = "", string? Capability = null)
{
    public string Label => Loc.Get(LabelKey);
    public string Group => Loc.Get(GroupKey);

    /// <summary>Search words in the current language (empty when the language has none of its own).</summary>
    public string LocalKeywords => Loc.Get(LabelKey + "_Keywords") is var k && k != LabelKey + "_Keywords" ? k : "";
}

/// <summary>
/// The settings sections, in the order of the web app (apps/web/src/features/settings/sections.ts),
/// with the same ids (plus "updates", which only the Windows app has), so a link or the command palette can name a section the same way everywhere.
/// </summary>
public static class SettingsSections
{
    /// <summary>Segoe Fluent Icons code points.</summary>
    public static readonly IReadOnlyList<SettingsSection> All =
    [
        new("account", "SettingsNav_Account", "SettingsGroup_You", "\uE77B", Keywords: "profile password export sign out delete language english german deutsch"),
        new("security", "SettingsNav_Security", "SettingsGroup_You", "\uEA18", Keywords: "two-step verification passkeys 2fa totp recovery codes activity"),
        new("devices", "SettingsNav_Devices", "SettingsGroup_You", "\uE772", Keywords: "phone computer sessions connect pair"),
        new("mailboxes", "SettingsNav_Mailboxes", "SettingsGroup_Mail", "\uE715", Keywords: "accounts gmail outlook imap icloud add reconnect"),
        new("identities", "SettingsNav_Identities", "SettingsGroup_Mail", "\uE779", Keywords: "alias from address signature reply-to"),
        new("signatures", "SettingsNav_Signatures", "SettingsGroup_Mail", "\uEE56", Keywords: "signature sign-off handwritten company"),
        new("certificates", "SettingsNav_Certificates", "SettingsGroup_Mail", "\uEA18", Keywords: "smime s/mime certificate sign signed signature p12 pfx"),
        new("spaces", "SettingsNav_Spaces", "SettingsGroup_Mail", "\uE8F1", Keywords: "groups work life"),
        new("tags", "SettingsNav_Tags", "SettingsGroup_Mail", "\uE8EC", Keywords: "labels categories"),
        new("senders", "SettingsNav_Senders", "SettingsGroup_Mail", "\uE716", Keywords: "vip blocked block unblock images always show screener screened let in contacts"),
        new("subscriptions", "SettingsNav_Subscriptions", "SettingsGroup_Mail", "\uE7BC", Keywords: "newsletters mailing lists unsubscribe archive block subscriptions"),
        new("splits", "SettingsNav_Splits", "SettingsGroup_Mail", "\uE8A9", Keywords: "tabs people notifications newsletters"),
        new("templates", "SettingsNav_Templates", "SettingsGroup_Mail", "\uE8A5", Keywords: "snippets canned replies"),
        new("import-export", "SettingsNav_ImportExport", "SettingsGroup_Mail", "\uE8B5", Keywords: "import export mbox eml pst thunderbird outlook apple mail backup move migrate"),
        new("out-of-office", "SettingsNav_OutOfOffice", "SettingsGroup_Mail", "\uE709", Keywords: "vacation holiday away auto reply automatic replies responder"),
        new("rules", "SettingsNav_Rules", "SettingsGroup_Rules", "\uE71C", Keywords: "filters conditions limits", Capability: "rules"),
        new("rule-import", "SettingsNav_RuleImport", "SettingsGroup_Rules", "\uE8B5", Keywords: "import switching gmail thunderbird sieve filters signatures", Capability: "rules"),
        new("rule-activity", "SettingsNav_RuleActivity", "SettingsGroup_Rules", "\uE81C", Keywords: "log undo history test simulated", Capability: "rules"),
        new("captured", "SettingsNav_Captured", "SettingsGroup_Rules", "\uE7B8", Keywords: "capture kept restore eml", Capability: "rules"),
        new("rule-queue", "SettingsNav_RuleQueue", "SettingsGroup_Rules", "\uE724", Keywords: "redirect forward outbound retry failed", Capability: "rules"),
        new("notifications", "SettingsNav_Notifications", "SettingsGroup_App", "\uEA8F", Keywords: "push sound quiet hours default mail app alerts ntfy discord gotify"),
        new("appearance", "SettingsNav_Appearance", "SettingsGroup_App", "\uE790", Keywords: "theme dark light density color accent reading pane time format"),
        new("reading", "SettingsNav_Reading", "SettingsGroup_App", "\uE8C3", Keywords: "images pictures undo send swipe mark as read reply screener"),
        new("shortcuts", "SettingsNav_Shortcuts", "SettingsGroup_App", "\uE765", Keywords: "keys hotkeys"),
        new("ai", "SettingsNav_Ai", "SettingsGroup_App", "\uE945", Keywords: "summarize draft anthropic openai model key"),
        // Windows only (the web app has none; its Hub updates itself): Views/Settings/UpdatesPage.cs.
        new("updates", "SettingsNav_Updates", "SettingsGroup_App", "\uE777", Keywords: "version check download install restart beta channel new"),
        new("admin", "SettingsNav_Admin", "SettingsGroup_Hub", "\uE7EF", AdminOnly: true, Keywords: "users people invites hub providers google microsoft status"),
    ];

    /// <summary>Old or short names that --open settings:&lt;name&gt; also accepts.</summary>
    private static readonly Dictionary<string, string> Aliases = new(StringComparer.OrdinalIgnoreCase)
    {
        ["profile"] = "account",
        ["sending"] = "reading",
        ["activity"] = "rule-activity",
        ["queue"] = "rule-queue",
        ["capture"] = "captured",
        ["signature"] = "signatures",
        ["smime"] = "certificates",
        ["signing"] = "certificates",
        ["theme"] = "appearance",
        ["vacation"] = "out-of-office",
        ["import"] = "rule-import",
    };

    public static IReadOnlyList<SettingsSection> Visible(bool isAdmin) => [.. All.Where(s => !s.AdminOnly || isAdmin)];

    /// <summary>The section for an id or alias (case-insensitive), or null.</summary>
    public static SettingsSection? Find(string? id)
    {
        if (string.IsNullOrWhiteSpace(id)) return null;
        var key = id.Trim();
        if (Aliases.TryGetValue(key, out var a)) key = a;
        return All.FirstOrDefault(s => string.Equals(s.Id, key, StringComparison.OrdinalIgnoreCase));
    }

    /// <summary>Sections whose label or keywords contain every word of the query, best first (label hits before keyword hits).</summary>
    public static IReadOnlyList<SettingsSection> Search(string query, bool isAdmin)
    {
        var words = query.Split(' ', StringSplitOptions.RemoveEmptyEntries | StringSplitOptions.TrimEntries);
        if (words.Length == 0) return [];
        return [.. Visible(isAdmin)
            .Select(s => (s, hay: (s.Label + " " + s.Keywords + " " + s.LocalKeywords + " " + s.Group).ToLowerInvariant()))
            .Where(x => words.All(w => x.hay.Contains(w.ToLowerInvariant(), StringComparison.Ordinal)))
            .OrderBy(x => words.All(w => x.s.Label.Contains(w, StringComparison.OrdinalIgnoreCase)) ? 0 : 1)
            .Select(x => x.s)];
    }
}
