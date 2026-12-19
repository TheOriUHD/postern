using Postern.Core.Localization;

namespace Postern.Core.Rendering;

/// <summary>
/// The quiet line under a message about what was blocked: "Blocked 3 trackers: Mailchimp, HubSpot ·
/// 2 links cleaned". Shown whenever trackers were blocked, also after pictures were loaded
/// (trackers stay blocked).
/// </summary>
public static class TrackerText
{
    /// <summary>The line, or null when nothing was blocked or cleaned.</summary>
    public static string? Line(int trackersBlocked, IReadOnlyList<string>? trackers, int? linksCleaned)
    {
        var parts = new List<string>();
        if (trackersBlocked > 0)
        {
            var names = (trackers ?? []).Where(t => !string.IsNullOrWhiteSpace(t)).Select(t => t.Trim()).Distinct().ToList();
            parts.Add(names.Count > 0
                ? Loc.Plural("Trackers_BlockedNamed", trackersBlocked, string.Join(", ", names))
                : Loc.Plural("Trackers_Blocked", trackersBlocked));
        }
        if (linksCleaned is > 0 and var n) parts.Add(Loc.Plural("Trackers_LinksCleaned", n));
        return parts.Count > 0 ? string.Join(" · ", parts) : null;
    }
}
