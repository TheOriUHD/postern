using Postern.Core.Display;
using Postern.Core.Localization;
using Postern.Core.Models;

namespace Postern.Core.Compose;

/// <summary>What the composer warns about, for the recipients as they are now (see <see cref="RecipientChecks"/>).</summary>
public sealed record RecipientReport
{
    /// <summary>The sending identity's organisation (its registrable domain), or null for public mail services (no "outside" warnings then).</summary>
    public string? OrgDomain { get; init; }
    /// <summary>Lower-case addresses outside <see cref="OrgDomain"/> (empty when the warning is off).</summary>
    public IReadOnlySet<string> External { get; init; } = new HashSet<string>();
    public int To { get; init; }
    public int Cc { get; init; }
    public int Bcc { get; init; }
    public int Total => To + Cc + Bcc;
    /// <summary>Reply all to <see cref="RecipientChecks.ManyPeople"/> or more people.</summary>
    public bool ManyReplyAll { get; init; }
    /// <summary>Reply all to a message the user only got as Bcc (none of their addresses in its To or Cc).</summary>
    public bool WasBcc { get; init; }
    /// <summary>Many visible recipients from different organisations: Bcc would hide their addresses from each other.</summary>
    public bool SuggestBcc { get; init; }

    public bool IsExternal(string email) => External.Contains(email.Trim().ToLowerInvariant());

    /// <summary>The lines shown above the recipient fields, most important first.</summary>
    public IReadOnlyList<string> Notes()
    {
        var o = new List<string>();
        if (WasBcc) o.Add(Loc.Get("Recip_WasBcc"));
        if (External.Count > 0 && OrgDomain is { } d) o.Add(Loc.Plural("Recip_Outside", External.Count, d));
        if (ManyReplyAll) o.Add(Loc.Format("Recip_ReplyingTo", Total));
        if (SuggestBcc) o.Add(Loc.Get("Recip_UseBcc"));
        return o;
    }

    /// <summary>The body of "Send this message?": who gets it, and what to look at.</summary>
    public string ConfirmText()
    {
        var o = new List<string>();
        if (To > 0) o.Add(Loc.Format("Recip_ConfirmTo", To));
        if (Cc > 0) o.Add(Loc.Format("Recip_ConfirmCc", Cc));
        if (Bcc > 0) o.Add(Loc.Format("Recip_ConfirmBcc", Bcc));
        var lines = new List<string> { string.Join(" · ", o) };
        if (External.Count > 0 && OrgDomain is { } d) lines.Add(Loc.Plural("Recip_Outside", External.Count, d));
        if (ManyReplyAll) lines.Add(Loc.Format("Recip_ReplyingTo", Total));
        if (WasBcc) lines.Add(Loc.Get("Recip_WasBcc"));
        return string.Join("\n", lines);
    }
}

/// <summary>
/// Recipient warnings in the composer, the same rule as packages/core util/recipientChecks.ts and
/// PosternKit: external recipients (registrable domain differs from the sending identity's, unless
/// that is a public mail service), reply all to many people, reply all after a Bcc, and the
/// "use Bcc" hint for big open lists.
/// </summary>
public static class RecipientChecks
{
    /// <summary>Reply all to at least this many recipients says so.</summary>
    public const int ManyPeople = 10;
    /// <summary>More than this many visible recipients from outside the organisation suggests Bcc.</summary>
    public const int BccHintOver = 15;

    /// <summary>The identity's organisation: its registrable domain, or null for gmail.com, outlook.com, gmx.de, …</summary>
    public static string? OrgDomain(string identityEmail) =>
        SenderDomain.Registrable(identityEmail) is { } d && !SenderDomain.IsFreemail(d) ? d : null;

    /// <summary>Whether an address is outside the organisation (false when there is none).</summary>
    public static bool IsExternal(string email, string? orgDomain) =>
        orgDomain is not null && email.Contains('@') && SenderDomain.Registrable(email) is { } d && d != orgDomain;

    /// <param name="identityEmail">The address the message is sent from.</param>
    /// <param name="warnExternal">AccountSettings.warnExternalRecipients.</param>
    /// <param name="replyAll">The composer was opened as Reply all.</param>
    /// <param name="ownAddresses">Every address of the user (mailboxes and identities).</param>
    /// <param name="original">The To and Cc of the message replied to (null when not a reply).</param>
    public static RecipientReport Check(string identityEmail, IReadOnlyList<Address> to, IReadOnlyList<Address> cc, IReadOnlyList<Address> bcc,
        bool warnExternal, bool replyAll, IEnumerable<string> ownAddresses, (IReadOnlyList<Address> To, IReadOnlyList<Address> Cc)? original = null)
    {
        var org = OrgDomain(identityEmail);
        static string Key(Address a) => a.Email.Trim().ToLowerInvariant();
        var external = new HashSet<string>();
        if (warnExternal && org is not null)
            foreach (var a in to.Concat(cc).Concat(bcc))
                if (IsExternal(a.Email, org)) external.Add(Key(a));
        var total = to.Count + cc.Count + bcc.Count;
        var wasBcc = false;
        if (replyAll && original is { } o)
        {
            var mine = new HashSet<string>(ownAddresses.Select(x => x.Trim().ToLowerInvariant()));
            if (mine.Count > 0) wasBcc = !o.To.Concat(o.Cc).Any(a => mine.Contains(Key(a)));
        }
        // Visible recipients who don't belong to the sender's organisation (all of them for a public mail service).
        var openOutside = to.Concat(cc).Select(Key).Distinct().Count(e => org is null || IsExternal(e, org));
        return new RecipientReport
        {
            OrgDomain = org,
            External = external,
            To = to.Count,
            Cc = cc.Count,
            Bcc = bcc.Count,
            ManyReplyAll = replyAll && total >= ManyPeople,
            WasBcc = wasBcc,
            SuggestBcc = openOutside > BccHintOver,
        };
    }
}
