using System.Globalization;
using System.Net;
using Postern.Core.Localization;
using Postern.Core.Models;

namespace Postern.Core.Compose;

/// <summary>
/// When the send flow extras, reactions, clean up, nudges, cloud links and the provider extras are
/// offered, and the text they show (the same rules as the web app and PosternKit).
/// </summary>
public static class FeatureRules
{
    // ─────────────────────────────────────────── send and archive ──

    /// <summary>"Send and archive" sits next to Send on replies and forwards when the Hub can and the setting is on.</summary>
    public static bool SendAndArchiveShown(IEnumerable<string> caps, bool settingOn, string? replyMode) =>
        settingOn && replyMode is not null && caps.Contains(Caps.SendAndArchive);

    // ──────────────────────────────────────────────── reactions ──

    /// <summary>The quick palette (web, Mac and iOS show the same six).</summary>
    public static readonly string[] ReactionPalette = ["👍", "❤️", "😂", "😮", "😢", "🎉"];

    /// <summary>React is offered for mail from other people that isn't list mail.</summary>
    public static bool CanReact(IEnumerable<string> caps, Message m, IEnumerable<string> myAddresses) =>
        caps.Contains(Caps.Reactions) && m.ListUnsubscribe is null && !m.IsDraft && m.IsReaction != true
        && !myAddresses.Any(a => string.Equals(a, m.From.Email, StringComparison.OrdinalIgnoreCase));

    /// <summary>The messages shown as cards: reaction mails are folded into their target's chips.</summary>
    public static List<Message> Visible(IReadOnlyList<Message> messages)
    {
        var shown = messages.Where(m => m.IsReaction != true).ToList();
        // Never an empty conversation: a thread of only reactions still shows its mail.
        return shown.Count > 0 ? shown : [.. messages];
    }

    /// <summary>"👍 2" and who reacted ("Anna, you").</summary>
    public static (string Label, string Names) ReactionChip(MessageReaction r)
    {
        var count = Math.Max(r.Count, Math.Max(r.From.Count, r.Mine ? 1 : 0));
        var names = r.From.Select(a => a.Display).ToList();
        if (r.Mine) names.Add(Loc.Get("Reaction_You"));
        var others = count - names.Count;
        if (others > 0) names.Add(Loc.Plural("Reaction_Others", others));
        return (count > 1 ? $"{r.Emoji} {count}" : r.Emoji, string.Join(", ", names));
    }

    /// <summary>A mailbox where a reaction is a real reaction (Gmail); elsewhere it is a short mail, and the first use explains that.</summary>
    public static bool ReactionIsNative(string? provider) => provider == "gmail";

    // ───────────────────────────────────────────────── clean up ──

    /// <summary>"Clean up conversation" for conversations of three or more messages.</summary>
    public static bool CanCleanUp(IEnumerable<string> caps, int messageCount) => caps.Contains(Caps.ThreadCleanup) && messageCount >= 3;

    // ─────────────────────────────────────────────────── nudges ──

    /// <summary>"No reply yet" sits at the top of the unfiltered Inbox when the Hub can and the setting is on.</summary>
    public static bool NudgesShown(IEnumerable<string> caps, bool settingOn, string view, bool filtered) =>
        settingOn && view == "inbox" && !filtered && caps.Contains(Caps.Nudges);

    /// <summary>Rows shown before "Show all".</summary>
    public const int NudgeRows = 3;

    /// <summary>"Sent 4 days ago" / "Sent today" / "Sent yesterday".</summary>
    public static string SentAgo(DateTimeOffset sentAt, DateTimeOffset now)
    {
        var days = (now.LocalDateTime.Date - sentAt.LocalDateTime.Date).Days;
        if (days <= 0) return Loc.Get("Nudge_SentToday");
        if (days == 1) return Loc.Get("Nudge_SentYesterday");
        return Loc.Plural("Nudge_SentDaysAgo", days);
    }

    /// <summary>Who a nudge went to: "Anna, Ben".</summary>
    public static string NudgeTo(Nudge n) => n.To.Count > 0 ? string.Join(", ", n.To.Select(a => a.Display)) : n.Thread.Subject;

    // ───────────────────────────────────────────── cloud links ──

    public enum CloudOffer { None, Share, Allow }

    /// <summary>
    /// What a too-large file offers for the mailbox it is sent from: "Share as a link" when the mailbox
    /// allows cloud files, "Allow … links" when it could, nothing otherwise.
    /// </summary>
    public static CloudOffer CloudLinkOffer(IEnumerable<string> caps, Mailbox? mailbox)
    {
        if (mailbox?.Extras is not { } x || !caps.Contains(Caps.CloudLinks)) return CloudOffer.None;
        if (x.Granted.Contains(MailboxExtra.CloudFiles)) return CloudOffer.Share;
        return x.Available.Contains(MailboxExtra.CloudFiles) && mailbox.Provider is "gmail" or "microsoft" ? CloudOffer.Allow : CloudOffer.None;
    }

    /// <summary>"Allow OneDrive links…" / "Allow Google Drive links…".</summary>
    public static string AllowCloudLabel(Mailbox mailbox) => Loc.Get(mailbox.Provider == "microsoft" ? "Cloud_AllowOneDrive" : "Cloud_AllowDrive");

    /// <summary>The paragraph that replaces the file: a link, its size, and the organization note when only colleagues can open it.</summary>
    public static string CloudLinkHtml(CloudLink link, string sizeText)
    {
        var name = link.Filename.Length > 0 ? link.Filename : link.Url;
        var note = link.Scope == "organization" ? " " + WebUtility.HtmlEncode(Loc.Get("Cloud_OrgOnly")) : "";
        return $"<p><a href=\"{WebUtility.HtmlEncode(link.Url)}\">{WebUtility.HtmlEncode(name)}</a> ({WebUtility.HtmlEncode(sizeText)}){note}</p>";
    }

    // ───────────────────────────────────────── provider extras ──

    public static bool Granted(Mailbox mb, string extra) => mb.Extras?.Granted.Contains(extra) == true;

    public static bool Available(Mailbox mb, string extra) => mb.Extras?.Available.Contains(extra) == true;

    /// <summary>"Contacts (read only)", "OneDrive links for large files", "Shared mailboxes"…</summary>
    public static string ExtraLabel(string extra, string provider) => extra switch
    {
        MailboxExtra.Contacts => Loc.Get("Extras_Contacts"),
        MailboxExtra.CloudFiles => Loc.Get(provider == "microsoft" ? "Extras_CloudOneDrive" : "Extras_CloudDrive"),
        MailboxExtra.SharedMailboxes => Loc.Get("Extras_Shared"),
        _ => extra,
    };

    /// <summary>The extras to ask for when one more is allowed: everything granted already, plus the new one.</summary>
    public static List<string> ExtrasWith(Mailbox mb, string extra) =>
        [.. (mb.Extras?.Granted ?? []).Append(extra).Distinct()];

    /// <summary>"Shared · via {email}" for a shared mailbox.</summary>
    public static string? SharedSubtitle(Mailbox mb, IEnumerable<Mailbox> all) =>
        mb.SharedVia is { Length: > 0 } via ? Loc.Format("Mailbox_SharedVia", all.FirstOrDefault(x => x.Id == via)?.Email ?? "…") : null;

    /// <summary>An identity that may send for someone else: any identity of a shared mailbox, or a Microsoft address that isn't the mailbox's own.</summary>
    public static bool DelegationApplies(IEnumerable<string> caps, Mailbox? mb, string identityEmail) =>
        caps.Contains(Caps.SharedMailboxes) && mb is not null
        && (mb.SharedVia is { Length: > 0 } || (mb.Provider == "microsoft" && !string.Equals(mb.Email, identityEmail.Trim(), StringComparison.OrdinalIgnoreCase)));

    /// <summary>A From-picker label: "{name} (on behalf)" for identities that send on behalf of someone.</summary>
    public static string FromLabel(string label, string? delegation) => delegation == "onBehalf" ? Loc.Format("Identity_OnBehalfLabel", label) : label;

    // ───────────────────────────────────────────── person card ──

    /// <summary>"From your Google contacts", "Collected from mail"…</summary>
    public static string SourceLabel(string source) => source switch
    {
        "google" => Loc.Get("Person_SourceGoogle"),
        "microsoft" => Loc.Get("Person_SourceMicrosoft"),
        "carddav" => Loc.Get("Person_SourceCardDav"),
        _ => Loc.Get("Person_SourceMail"),
    };

    /// <summary>"April 2, 1990" or, without a year, "April 2".</summary>
    public static string? Birthday(string? value, CultureInfo culture)
    {
        if (string.IsNullOrWhiteSpace(value)) return null;
        var v = value.Trim();
        if (v.StartsWith("--", StringComparison.Ordinal) && DateTime.TryParseExact("2000-" + v[2..], "yyyy-MM-dd", CultureInfo.InvariantCulture, DateTimeStyles.None, out var md))
            return md.ToString(culture.DateTimeFormat.MonthDayPattern, culture);
        return DateTime.TryParseExact(v, "yyyy-MM-dd", CultureInfo.InvariantCulture, DateTimeStyles.None, out var d) ? d.ToString("D", culture) : v;
    }

    /// <summary>Initials for the avatar: "AS" for "Anna Schmidt", "A" for "anna@…".</summary>
    public static string Initials(string? name, string email)
    {
        var (first, last, _) = TemplatePlaceholders.PersonName(name, email, localPartFallback: true);
        if (first is null) return email.Length > 0 ? char.ToUpperInvariant(email[0]).ToString() : "?";
        var a = char.ToUpperInvariant(first[0]).ToString();
        return last is { Length: > 0 } ? a + char.ToUpperInvariant(last[0]) : a;
    }
}
