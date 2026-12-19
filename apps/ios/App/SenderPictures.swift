import Contacts
import PosternKit
import SwiftUI
import UIKit

/// Pictures for senders, in this order: the photo of a contact on this device (photos and
/// addresses never leave it), then the icon of a company's domain, fetched by the Hub through its
/// image proxy (the phone contacts no one else; the sender is never contacted), then initials.
@MainActor
@Observable
final class SenderPictures {
    static let shared = SenderPictures()

    /// Off in the demo: its made-up senders would get a stranger's logo.
    var siteIcons = true
    /// The Hub (or this device's engine) that fetches site icons. None: initials only.
    var api: APIClient?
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
        guard icons[site] == nil, !asked.contains(site), let api else { return }
        asked.insert(site)
        do {
            if let image = UIImage(data: try await api.siteIcon(site)) { icons[site] = image }
        } catch APIError.server {
            // No icon for this site (or a Hub without the icon proxy): initials.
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
