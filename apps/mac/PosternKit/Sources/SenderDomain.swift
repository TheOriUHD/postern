import Foundation

/// Which site an address belongs to (the same rules as packages/core).
public enum SenderDomain {
    private static let secondLevel: Set<String> = ["co", "com", "org", "net", "ac", "gov", "edu", "ne", "or", "gv"]

    private static let freemail: Set<String> = Set(("gmail.com googlemail.com yahoo.com ymail.com outlook.com hotmail.com live.com msn.com icloud.com me.com mac.com aol.com mail.com "
        + "email.com gmx.de gmx.net gmx.com web.de proton.me protonmail.com pm.me fastmail.com zoho.com yandex.ru mail.ru t-online.de "
        + "orange.fr free.fr qq.com 163.com 126.com posteo.de mailbox.org tutanota.com hotmail.de hotmail.co.uk hotmail.fr hotmail.it "
        + "hotmail.es outlook.de outlook.fr outlook.it outlook.es live.de live.co.uk live.fr live.nl yahoo.de yahoo.co.uk yahoo.fr "
        + "yahoo.it yahoo.es aol.de gmx.at gmx.ch gmx.fr mail.de freenet.de arcor.de online.de tutanota.de tuta.io proton.ch")
        .split(separator: " ").map(String.init))

    /// "news.email.amazon.co.uk" → "amazon.co.uk". nil for public mail services and anything
    /// that is not a plain host name.
    public static func site(of email: String) -> String? {
        guard let site = registrable(of: email) else { return nil }
        return freemail.contains(site) ? nil : site
    }

    /// The registrable domain (eTLD+1) of an address, public mail services included:
    /// "a@mail.yahoo.co.uk" → "yahoo.co.uk". nil when it isn't a plain host name.
    public static func registrable(of email: String) -> String? {
        guard let at = email.lastIndex(of: "@") else { return nil }
        var host = email[email.index(after: at)...].lowercased()
        if host.hasSuffix(">") { host.removeLast() }
        if host.hasSuffix(".") { host.removeLast() }
        let labels = host.split(separator: ".").map(String.init)
        guard labels.count >= 2 else { return nil }
        let three = labels.count > 2 && secondLevel.contains(labels[labels.count - 2]) && labels[labels.count - 1].count == 2
        let site = labels.suffix(three ? 3 : 2).joined(separator: ".")
        let plain = site.allSatisfy { $0.isASCII && ($0.isLetter || $0.isNumber || $0 == "." || $0 == "-") }
        return plain ? site : nil
    }

    /// A public mail service (gmail.com, gmx.de, …): its users aren't one organisation.
    public static func isFreemail(_ email: String) -> Bool {
        registrable(of: email).map(freemail.contains) ?? false
    }
}
