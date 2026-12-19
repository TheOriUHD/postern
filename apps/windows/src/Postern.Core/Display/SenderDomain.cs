namespace Postern.Core.Display;

/// <summary>
/// Which site an address belongs to: the same rule as packages/core (siteDomainOf,
/// isFreemailDomain) and PosternKit's SenderDomain, so "Always load from …" offers the same
/// domain in every app and never a public mail service.
/// </summary>
public static class SenderDomain
{
    private static readonly HashSet<string> SecondLevel = new(StringComparer.Ordinal) { "co", "com", "org", "net", "ac", "gov", "edu", "ne", "or", "gv" };

    private static readonly HashSet<string> Freemail = new((
        "gmail.com googlemail.com yahoo.com ymail.com outlook.com hotmail.com live.com msn.com icloud.com me.com mac.com aol.com mail.com " +
        "email.com gmx.de gmx.net gmx.com web.de proton.me protonmail.com pm.me fastmail.com zoho.com yandex.ru mail.ru t-online.de " +
        "orange.fr free.fr qq.com 163.com 126.com posteo.de mailbox.org tutanota.com hotmail.de hotmail.co.uk hotmail.fr hotmail.it " +
        "hotmail.es outlook.de outlook.fr outlook.it outlook.es live.de live.co.uk live.fr live.nl yahoo.de yahoo.co.uk yahoo.fr " +
        "yahoo.it yahoo.es aol.de gmx.at gmx.ch gmx.fr mail.de freenet.de arcor.de online.de tutanota.de tuta.io proton.ch"
    ).Split(' '), StringComparer.Ordinal);

    /// <summary>Whether a domain is a public mail service where anyone can get an address.</summary>
    public static bool IsFreemail(string domain) => Freemail.Contains(domain.ToLowerInvariant());

    /// <summary>"news.email.amazon.co.uk" → "amazon.co.uk". Null for public mail services and anything that is not a plain host name.</summary>
    public static string? Site(string email)
    {
        var at = email.LastIndexOf('@');
        if (at < 0) return null;
        var labels = email[(at + 1)..].ToLowerInvariant().Split('.', StringSplitOptions.RemoveEmptyEntries);
        if (labels.Length < 2) return null;
        var three = labels.Length > 2 && SecondLevel.Contains(labels[^2]) && labels[^1].Length == 2;
        var site = string.Join('.', labels[^(three ? 3 : 2)..]);
        if (!site.All(c => c < 128 && (char.IsLetterOrDigit(c) || c == '.' || c == '-'))) return null;
        return Freemail.Contains(site) ? null : site;
    }
}
