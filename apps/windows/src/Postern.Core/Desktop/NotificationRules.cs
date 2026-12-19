using System.Security.Cryptography;
using System.Text;
using Postern.Core.Models;

namespace Postern.Core.Desktop;

/// <summary>
/// How a mail notification is identified and sounds (contract 2K, items 11–13): one toast per
/// MESSAGE (Tag), grouped by conversation (Group), so a newer message never replaces an older one
/// of the same conversation; a summary of overflowing mail ("12 more new messages") always has the
/// same tag, so a newer summary replaces the older one.
/// </summary>
public static class NotificationRules
{
    public const string SummaryTag = "summary";

    /// <summary>A summary of mail that got no notification of its own.</summary>
    public static bool IsSummary(MailNotification n) => n.Count is > 0 && string.IsNullOrEmpty(n.ThreadId);

    /// <summary>The toast tag: the message (its id, else its Message-ID header), at most 64 characters.</summary>
    public static string Tag(MailNotification n) =>
        IsSummary(n) ? SummaryTag : Short(n.MessageId is { Length: > 0 } m ? m : n.MessageIdHeader is { Length: > 0 } h ? h : n.Id);

    /// <summary>The toast group: the conversation ("mail" without one).</summary>
    public static string Group(MailNotification n) =>
        IsSummary(n) ? SummaryTag : n.ThreadId is { Length: > 0 } t ? Short(t) : "mail";

    /// <summary>Toast tags and groups are at most 64 characters: longer ones become a hash.</summary>
    public static string Short(string s) =>
        s.Length <= 64 ? s : Convert.ToHexString(SHA256.HashData(Encoding.UTF8.GetBytes(s)))[..32];

    /// <summary>
    /// What to play: null = silent (Sound off on this computer, or the mailbox says "none"),
    /// "" = Windows' notification sound, or a bundled file ("chime.wav").
    /// </summary>
    public static string? SoundFile(string? mailboxSound, bool deviceSound)
    {
        if (!deviceSound || mailboxSound == MailboxSounds.None) return null;
        return MailboxSounds.FileName(mailboxSound) ?? "";
    }
}
