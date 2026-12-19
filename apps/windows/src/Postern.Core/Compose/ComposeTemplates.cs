using System.Text.Json.Nodes;

namespace Postern.Core.Compose;

/// <summary>A saved reply (GET /api/v1/templates), as the composer offers it.</summary>
/// <param name="HasFiles">The template comes with files (POST /templates/{id}/use copies them for the draft).</param>
public sealed record ComposeTemplate(string Id, string Name, string? Shortcut, string? Subject, string Html, int SortOrder, bool HasFiles = false);

/// <summary>Templates in the composer: the Templates menu and ";shortcut" (web: Composer.tsx insertTemplate, Editor.tsx).</summary>
public static class ComposeTemplates
{
    /// <summary>The templates of a GET /templates answer, in the order the web shows them (sortOrder).</summary>
    public static List<ComposeTemplate> Parse(JsonNode? answer) =>
        (answer?["templates"] as JsonArray ?? []).OfType<JsonObject>()
            .Select(t => new ComposeTemplate(
                (string?)t["id"] ?? "",
                (string?)t["name"] ?? "",
                (string?)t["shortcut"] is { Length: > 0 } s ? s : null,
                (string?)t["subject"] is { Length: > 0 } sub ? sub : null,
                (string?)t["html"] ?? "",
                t["sortOrder"] is JsonValue v && v.TryGetValue<int>(out var n) ? n : 0,
                t["attachments"] is JsonArray { Count: > 0 }))
            .Where(t => t.Id.Length > 0)
            .OrderBy(t => t.SortOrder)
            .ToList();

    /// <summary>The subject after a template went in: the template's, only when the message has none yet.</summary>
    public static string SubjectAfter(string current, ComposeTemplate template) =>
        template.Subject is { Length: > 0 } s && current.Length == 0 ? s : current;

    /// <summary>The right-hand text of a menu row: ";shortcut", or nothing.</summary>
    public static string? MenuHint(ComposeTemplate template) => template.Shortcut is { Length: > 0 } s ? ";" + s : null;
}
