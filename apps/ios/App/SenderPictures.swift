import Contacts
import PosternKit
import SwiftUI
import UIKit

/// Pictures for senders, in this order: the photo of a contact on this device (photos and
/// addresses never leave it), then the icon of a company's domain from DuckDuckGo (only the
/// domain name is sent; the sender is never contacted), then initials.
@MainActor
@Observable
final class SenderPictures {
    static let shared = SenderPictures()

    /// Off in the demo: its made-up senders would get a stranger's logo.
    var siteIcons = true
    private(set) var photos: [String: UIImage] = [:]
    private(set) var icons: [String: UIImage] = [:]
    @ObservationIgnored private var asked: Set<String> = []

    func photo(_ email: String) -> UIImage? { photos[email.lowercased()] }

    /// The site whose icon stands for this address: companies only, never a public mail service.
    func site(_ email: String) -> String? {
        guard siteIcons, let site = SenderDomain.site(of: email) else { return nil }
        return site
    }

    func loadIcon(_ site: String) async {
        guard icons[site] == nil, !asked.contains(site), let url = URL(string: "https://icons.duckduckgo.com/ip3/\(site).ico") else { return }
        asked.insert(site)
        do {
            let (data, response) = try await URLSession.shared.data(from: url)
            // "No icon" comes with a placeholder picture and a 404.
            if (response as? HTTPURLResponse)?.statusCode == 200, let image = UIImage(data: data) { icons[site] = image }
        } catch {
            asked.remove(site) // offline: try again next time
        }
    }

    /// Reads contact photos if access was already granted. Never asks.
    func loadContacts() async {
        let status = CNContactStore.authorizationStatus(for: .contacts)
        guard status == .authorized || status == .limited else {
            photos = [:]
            return
        }
        let found = await Task.detached(priority: .utility) { () -> [String: Data] in
            var found: [String: Data] = [:]
            let keys = [CNContactEmailAddressesKey, CNContactThumbnailImageDataKey] as [CNKeyDescriptor]
            try? CNContactStore().enumerateContacts(with: CNContactFetchRequest(keysToFetch: keys)) { contact, _ in
                guard let data = contact.thumbnailImageData else { return }
                for e in contact.emailAddresses {
                    let email = (e.value as String).trimmingCharacters(in: .whitespaces).lowercased()
                    if !email.isEmpty, found[email] == nil { found[email] = data }
                }
            }
            return found
        }.value
        photos = found.compactMapValues(UIImage.init(data:))
    }

    /// The system's one-time question, then the photos.
    func askForContacts() async {
        guard CNContactStore.authorizationStatus(for: .contacts) == .notDetermined else { return }
        if (try? await CNContactStore().requestAccess(for: .contacts)) == true { await loadContacts() }
    }
}
