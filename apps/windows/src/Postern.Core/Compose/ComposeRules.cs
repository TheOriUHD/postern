using System.Text.RegularExpressions;
using Postern.Core.Models;
using Postern.Core.Localization;

namespace Postern.Core.Compose;

/// <summary>What stops a message from being sent: which field, and the sentence shown under it.</summary>
public sealed record SendProblem(string Field, string Message);

/// <summary>
/// The composer's small rules, ported from the web app so both behave alike:
/// links (apps/web/src/features/compose/links.ts), the checks before sending (actions.ts
/// sendProblem) and the "forgot an attachment?" hint (packages/core util/compose.ts mentionsAttachment).
/// </summary>
public static partial class ComposeRules
{
    [GeneratedRegex(@"^(https?://|mailto:|tel:)\S+", RegexOptions.IgnoreCase)] private static partial Regex KnownScheme();
    [GeneratedRegex(@"^[^\s@/:]+@[^\s@/:]+\.[^\s@/:]+$")] private static partial Regex BareEmail();
    [GeneratedRegex(@"^[a-z][a-z0-9+.-]*:", RegexOptions.IgnoreCase)] private static partial Regex AnyScheme();
    [GeneratedRegex(@"^[^/:]+\.[^/:]+:\d+")] private static partial Regex HostWithPort();
    [GeneratedRegex(@"^[^\s/]+\.[^\s/.]{2,}")] private static partial Regex LooksLikeHost();
    [GeneratedRegex(@"^localhost\b", RegexOptions.IgnoreCase)] private static partial Regex Localhost();
    [GeneratedRegex(@"\s")] private static partial Regex Space();

    /// <summary>
    /// What someone typed into the link field, as an address a mail can carry:
    /// "example.com" → "https://example.com", "ada@example.com" → "mailto:ada@example.com".
    /// Null for nothing, and for links that have no place in a message (javascript:, data:, file: …).
    /// </summary>
    public static string? NormalizeLink(string? input)
    {
        var v = (input ?? "").Trim();
        if (v.Length == 0 || Space().IsMatch(v)) return null;
        if (KnownScheme().IsMatch(v)) return v;
        if (BareEmail().IsMatch(v)) return "mailto:" + v;
        if (AnyScheme().IsMatch(v) && !HostWithPort().IsMatch(v)) return null;
        if (!LooksLikeHost().IsMatch(v) && !Localhost().IsMatch(v)) return null;
        return "https://" + v;
    }

    /// <summary>
    /// Words and phrases that mean "there is a file with this message", whole words in any case.
    /// The same list as packages/core util/compose.ts (web) and PosternKit ComposeText.swift
    /// (Mac, iPhone): change all three together.
    /// </summary>
    public static readonly IReadOnlyList<string> AttachmentWords =
    [
        // English
        "attach", "attached", "attaching", "attachment", "attachments", "enclosed", "see the file", "i've included the file",
        // German
        "anbei", "angehängt", "anhang", "anhänge", "beigefügt", "beiliegend",
        // French
        "ci-joint", "ci-jointe", "pièce jointe", "pièces jointes",
        // Spanish
        "adjunto", "adjunta", "adjuntos", "archivo adjunto",
        // Italian
        "allegato", "allegati", "in allegato",
        // Dutch
        "bijgevoegd", "bijlage",
        // Portuguese
        "anexo", "anexado", "em anexo",
    ];

    private static readonly Regex AttachmentRegex = new(
        @"(?<![\p{L}\p{N}])(?:" + string.Join("|", AttachmentWords.OrderByDescending(w => w.Length).Select(w => Regex.Escape(w).Replace("\\ ", "\\s+", StringComparison.Ordinal))) + @")(?![\p{L}\p{N}])",
        RegexOptions.IgnoreCase | RegexOptions.CultureInvariant);

    [GeneratedRegex(@"<(/?)blockquote\b[^>]*>", RegexOptions.IgnoreCase)] private static partial Regex BlockquoteTag();

    /// <summary>The HTML without any &lt;blockquote&gt; and what is in it, nested ones included.</summary>
    public static string StripQuotes(string html)
    {
        var o = new System.Text.StringBuilder(html.Length);
        int depth = 0, last = 0;
        foreach (Match m in BlockquoteTag().Matches(html))
        {
            if (depth == 0) o.Append(html, last, m.Index - last);
            depth = m.Groups[1].Value == "/" ? Math.Max(0, depth - 1) : depth + 1;
            last = m.Index + m.Length;
        }
        if (depth == 0) o.Append(html, last, html.Length - last);
        return o.ToString();
    }

    /// <summary>True when plain text mentions an attachment.</summary>
    public static bool TextMentionsAttachment(string text) => AttachmentRegex.IsMatch(text);

    /// <summary>True when the text mentions an attachment ("attached", "see attachment", …) outside quoted text.</summary>
    public static bool MentionsAttachment(string html) => TextMentionsAttachment(DraftHtml.ToText(StripQuotes(html)));

    /// <summary>The first thing that stops this message from being sent, or null (web sendProblem).</summary>
    public static SendProblem? Check(IReadOnlyList<Address> to, IReadOnlyList<Address> cc, IReadOnlyList<Address> bcc, string? replyMode = null, bool quoteFailed = false)
    {
        if (to.Count == 0 && cc.Count == 0 && bcc.Count == 0) return new SendProblem("to", Loc.Get("Compose_NeedRecipient"));
        foreach (var (field, list) in new[] { ("to", to), ("cc", cc), ("bcc", bcc) })
        {
            var bad = list.FirstOrDefault(a => !Addresses.IsValidEmail(a.Email));
            if (bad is not null) return new SendProblem(field, Loc.Format("Compose_BadAddress", bad.Email));
        }
        if (replyMode == "forward" && quoteFailed) return new SendProblem("quote", Loc.Get("Compose_QuoteNotLoaded"));
        return null;
    }

    [GeneratedRegex(@"<img\b", RegexOptions.IgnoreCase)] private static partial Regex Img();

    /// <summary>Whether the editor holds anything (text or a picture): web bodyHasContent.</summary>
    public static bool BodyHasContent(string html) => DraftHtml.ToText(html).Trim().Length > 0 || Img().IsMatch(html);

    /// <summary>
    /// The signature after switching sender: the new sender's, unless the person removed it or it
    /// is no longer the previous sender's (web session.switchIdentity).
    /// </summary>
    public static string? SignatureAfterSwitch(string? current, bool removed, string? previousSignature, string? nextSignature)
    {
        if (removed) return current;
        if (string.IsNullOrEmpty(current) || current == previousSignature) return string.IsNullOrEmpty(nextSignature) ? null : nextSignature;
        return current;
    }

    /// <summary>
    /// The same for whole identities: the signature that fits the message, the one for new mail or
    /// the one for replies and forwards (<see cref="IdentitySignatures.SignatureFor"/>).
    /// </summary>
    public static string? SignatureAfterSwitch(string? current, bool removed, Models.Identity? previous, Models.Identity next, string? replyMode) =>
        SignatureAfterSwitch(current, removed, previous is null ? null : IdentitySignatures.SignatureFor(previous, replyMode), IdentitySignatures.SignatureFor(next, replyMode));

    /// <summary>The window title: the subject, else what kind of message it is (web titleOf).</summary>
    public static string Title(string subject, string? replyMode, bool isReply) =>
        subject.Trim().Length > 0 ? subject.Trim() : replyMode == "forward" ? Loc.Get("Compose_TitleForward") : isReply ? Loc.Get("Compose_TitleReply") : Loc.Get("Compose_TitleNew");

    /// <summary>
    /// "Draft a reply with AI" is offered (web Composer.tsx: <c>useHasCapability("ai") &amp;&amp;
    /// settings.aiEnabled</c>, and the window belongs to a conversation).
    /// </summary>
    public static bool AiDraftAvailable(IEnumerable<string>? capabilities, bool aiEnabled, string? threadId) =>
        aiEnabled && !string.IsNullOrEmpty(threadId) && capabilities?.Contains("ai") == true;
}
