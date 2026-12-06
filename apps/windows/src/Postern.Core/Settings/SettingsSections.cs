namespace Postern.Core.Settings;

/// <summary>One settings section: the id used by --open settings:&lt;id&gt;, its label, group and search words.</summary>
public sealed record SettingsSection(string Id, string Label, string Group, string Glyph, bool AdminOnly = false, string Keywords = "", string? Capability = null);

/// <summary>
/// The settings sections, in the order of the web app (apps/web/src/features/settings/sections.ts),
/// with the same ids (plus "updates", which only the Windows app has), so a link or the command palette can name a section the same way everywhere.
/// </summary>
public static class SettingsSections
{
    /// <summary>Segoe Fluent Icons code points.</summary>
    public static readonly IReadOnlyList<SettingsSection> All =
    [
        new("account", "Account", "You", "\uE77B", Keywords: "profile password export sign out delete"),
        new("security", "Security", "You", "\uEA18", Keywords: "two-step verification passkeys 2fa totp recovery codes activity"),
        new("devices", "Devices", "You", "\uE772", Keywords: "phone computer sessions connect pair"),
        new("mailboxes", "Mailboxes", "Mail", "\uE715", Keywords: "accounts gmail outlook imap icloud add reconnect"),
        new("identities", "Identities & signatures", "Mail", "\uE779", Keywords: "alias from address signature reply-to"),
        new("spaces", "Spaces", "Mail", "\uE8F1", Keywords: "groups work life"),
        new("tags", "Tags", "Mail", "\uE8EC", Keywords: "labels categories"),
        new("senders", "Senders", "Mail", "\uE716", Keywords: "vip blocked block unblock images always show screener screened let in contacts"),
        new("splits", "Split inbox", "Mail", "\uE8A9", Keywords: "tabs people notifications newsletters"),
        new("templates", "Templates", "Mail", "\uE8A5", Keywords: "snippets canned replies"),
        new("rules", "Rules", "Rules", "\uE71C", Keywords: "filters conditions limits", Capability: "rules"),
        new("rule-activity", "Rule activity", "Rules", "\uE81C", Keywords: "log undo history test simulated", Capability: "rules"),
        new("captured", "Captured mail", "Rules", "\uE7B8", Keywords: "capture kept restore eml", Capability: "rules"),
        new("rule-queue", "Sending queue", "Rules", "\uE724", Keywords: "redirect forward outbound retry failed", Capability: "rules"),
        new("notifications", "Notifications", "App", "\uEA8F", Keywords: "push sound quiet hours default mail app alerts ntfy discord gotify"),
        new("appearance", "Appearance", "App", "\uE790", Keywords: "theme dark light density color accent reading pane time format"),
        new("reading", "Reading & sending", "App", "\uE8C3", Keywords: "images pictures undo send swipe mark as read reply screener"),
        new("shortcuts", "Keyboard shortcuts", "App", "\uE765", Keywords: "keys hotkeys"),
        new("ai", "AI assist", "App", "\uE945", Keywords: "summarize draft anthropic openai model key"),
        // Windows only (the web app has none; its Hub updates itself): Views/Settings/UpdatesPage.cs.
        new("updates", "Updates", "App", "\uE777", Keywords: "version check download install restart beta channel new"),
        new("admin", "Admin", "Hub", "\uE7EF", AdminOnly: true, Keywords: "users people invites hub providers google microsoft status"),
    ];

    /// <summary>Old or short names that --open settings:&lt;name&gt; also accepts.</summary>
    private static readonly Dictionary<string, string> Aliases = new(StringComparer.OrdinalIgnoreCase)
    {
        ["profile"] = "account",
        ["sending"] = "reading",
        ["activity"] = "rule-activity",
        ["queue"] = "rule-queue",
        ["capture"] = "captured",
        ["signatures"] = "identities",
        ["theme"] = "appearance",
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
            .Select(s => (s, hay: (s.Label + " " + s.Keywords + " " + s.Group).ToLowerInvariant()))
            .Where(x => words.All(w => x.hay.Contains(w.ToLowerInvariant(), StringComparison.Ordinal)))
            .OrderBy(x => words.All(w => x.s.Label.Contains(w, StringComparison.OrdinalIgnoreCase)) ? 0 : 1)
            .Select(x => x.s)];
    }
}
