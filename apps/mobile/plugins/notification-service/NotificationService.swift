import Contacts
import Intents
import UIKit
import UserNotifications

/// Turns a new-mail push into a "message from a person" notification: the sender's picture is the
/// main image and the Postern icon the small badge on it (iOS communication notifications).
///
/// The picture is the icon of the sender's domain (amazon.de, github.com …). Mail from an address
/// on a public mail service (gmail.com …), or from a domain without a usable icon, keeps the
/// normal look with the app icon. The icon comes from DuckDuckGo's icon service, so neither the
/// sender nor their mail provider is contacted; only the domain name leaves the phone, and only
/// when "Show previews on phones" is on (the Hub sends no sender address otherwise).
final class NotificationService: UNNotificationServiceExtension {
  private var deliver: ((UNNotificationContent) -> Void)?
  private var pending: UNNotificationContent?
  private var task: URLSessionDataTask?

  override func didReceive(_ request: UNNotificationRequest, withContentHandler contentHandler: @escaping (UNNotificationContent) -> Void) {
    deliver = contentHandler
    pending = request.content
    let info = request.content.userInfo
    guard let email = (info["senderEmail"] as? String)?.lowercased(), !email.isEmpty else {
      finish(request.content)
      return
    }
    // A contact on this phone with that address and a photo comes first (also for gmail.com etc.).
    if let photo = Self.contactPhoto(for: email) {
      finish(Self.asMessage(request.content, email: email, picture: photo, thread: info["threadId"] as? String))
      return
    }
    guard let domain = Self.iconDomain(of: email) else {
      finish(request.content)
      return
    }
    icon(for: domain) { [weak self] image in
      guard let self = self else { return }
      guard let image = image, let data = image.pngData() else {
        self.finish(request.content)
        return
      }
      self.finish(Self.asMessage(request.content, email: email, picture: data, thread: info["threadId"] as? String))
    }
  }

  override func serviceExtensionTimeWillExpire() {
    task?.cancel()
    if let content = pending { finish(content) }
  }

  private func finish(_ content: UNNotificationContent) {
    guard let deliver = deliver else { return }
    self.deliver = nil
    deliver(content)
  }

  // MARK: - Message look

  private static func asMessage(_ content: UNNotificationContent, email: String, picture: Data, thread: String?) -> UNNotificationContent {
    let image = INImage(imageData: picture)
    let sender = INPerson(
      personHandle: INPersonHandle(value: email, type: .emailAddress),
      nameComponents: nil,
      displayName: content.title.isEmpty ? email : content.title,
      image: image,
      contactIdentifier: nil,
      customIdentifier: email)
    let intent = INSendMessageIntent(
      recipients: nil,
      outgoingMessageType: .outgoingMessageText,
      content: content.body,
      speakableGroupName: nil,
      conversationIdentifier: thread ?? email,
      serviceName: nil,
      sender: sender,
      attachments: nil)
    intent.setImage(image, forParameterNamed: \.sender)
    let interaction = INInteraction(intent: intent, response: nil)
    interaction.direction = .incoming
    interaction.donate(completion: nil)
    return (try? content.updating(from: intent)) ?? content
  }

  // MARK: - Contact photo

  /// The photo of the contact with this email address; nil without contacts access (the app asks
  /// for it) or without a photo.
  private static func contactPhoto(for email: String) -> Data? {
    guard CNContactStore.authorizationStatus(for: .contacts) == .authorized else { return nil }
    let keys = [CNContactThumbnailImageDataKey as CNKeyDescriptor, CNContactImageDataAvailableKey as CNKeyDescriptor]
    guard let found = try? CNContactStore().unifiedContacts(matching: CNContact.predicateForContacts(matchingEmailAddress: email), keysToFetch: keys) else {
      return nil
    }
    for contact in found where contact.imageDataAvailable {
      if let data = contact.thumbnailImageData, let image = UIImage(data: data), let png = image.pngData() { return png }
    }
    return nil
  }

  // MARK: - Sender icon

  private static let publicMail: Set<String> = [
    "gmail.com", "googlemail.com", "yahoo.com", "ymail.com", "outlook.com", "hotmail.com", "live.com", "msn.com", "icloud.com", "me.com",
    "mac.com", "aol.com", "mail.com", "email.com", "gmx.de", "gmx.net", "gmx.com", "web.de", "proton.me", "protonmail.com", "pm.me",
    "fastmail.com", "zoho.com", "yandex.ru", "mail.ru", "t-online.de", "orange.fr", "free.fr", "qq.com", "163.com", "126.com", "posteo.de",
    "mailbox.org", "tutanota.com", "hotmail.de", "hotmail.co.uk", "hotmail.fr", "hotmail.it", "hotmail.es", "outlook.de", "outlook.fr",
    "outlook.it", "outlook.es", "live.de", "live.co.uk", "live.fr", "live.nl", "yahoo.de", "yahoo.co.uk", "yahoo.fr", "yahoo.it", "yahoo.es",
    "aol.de", "gmx.at", "gmx.ch", "gmx.fr", "mail.de", "freenet.de", "arcor.de", "online.de", "tutanota.de", "tuta.io", "proton.ch",
  ]
  private static let secondLevel: Set<String> = ["co", "com", "org", "net", "ac", "gov", "edu", "ne", "or", "gv"]

  /// The site a sender address belongs to ("news.email.amazon.co.uk" → "amazon.co.uk"); nil for
  /// public mail services and anything that isn't a plain host name.
  static func iconDomain(of email: String) -> String? {
    guard let at = email.lastIndex(of: "@") else { return nil }
    let host = String(email[email.index(after: at)...])
    let labels = host.split(separator: ".").map(String.init)
    guard labels.count >= 2, host.range(of: "^[a-z0-9.-]+$", options: .regularExpression) != nil else { return nil }
    var keep = 2
    if labels.count >= 3, secondLevel.contains(labels[labels.count - 2]), labels[labels.count - 1].count == 2 { keep = 3 }
    let site = labels.suffix(keep).joined(separator: ".")
    return publicMail.contains(site) ? nil : site
  }

  private var cacheDir: URL {
    let dir = FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask)[0].appendingPathComponent("sender-icons", isDirectory: true)
    try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
    return dir
  }

  /// The domain's icon on a white tile, from the cache (30 days; "no icon" is remembered for a day) or the network.
  private func icon(for domain: String, done: @escaping (UIImage?) -> Void) {
    let file = cacheDir.appendingPathComponent(domain + ".png")
    let none = cacheDir.appendingPathComponent(domain + ".none")
    let age: (URL) -> TimeInterval? = { url in
      guard let date = (try? FileManager.default.attributesOfItem(atPath: url.path))?[.modificationDate] as? Date else { return nil }
      return Date().timeIntervalSince(date)
    }
    if let a = age(file), a < 30 * 86400, let data = try? Data(contentsOf: file), let image = UIImage(data: data) {
      done(image)
      return
    }
    if let a = age(none), a < 86400 {
      done(nil)
      return
    }
    guard let url = URL(string: "https://icons.duckduckgo.com/ip3/\(domain).ico") else {
      done(nil)
      return
    }
    var request = URLRequest(url: url, cachePolicy: .reloadIgnoringLocalCacheData, timeoutInterval: 6)
    request.setValue("image/*", forHTTPHeaderField: "Accept")
    let config = URLSessionConfiguration.ephemeral
    config.httpCookieStorage = nil
    config.httpShouldSetCookies = false
    task = URLSession(configuration: config).dataTask(with: request) { data, response, _ in
      let ok = (response as? HTTPURLResponse)?.statusCode == 200
      guard ok, let data = data, data.count <= 512 * 1024, let raw = UIImage(data: data), raw.size.width * raw.scale >= 32 else {
        FileManager.default.createFile(atPath: none.path, contents: Data())
        done(nil)
        return
      }
      let tile = Self.tile(raw)
      if let png = tile.pngData() { try? png.write(to: file, options: .atomic) }
      done(tile)
    }
    task?.resume()
  }

  /// Logos are often transparent and drawn for a light page: put them on a white tile with a margin
  /// (iOS crops the picture to a circle).
  private static func tile(_ icon: UIImage) -> UIImage {
    let side: CGFloat = 192
    let format = UIGraphicsImageRendererFormat()
    format.scale = 1
    format.opaque = true
    return UIGraphicsImageRenderer(size: CGSize(width: side, height: side), format: format).image { ctx in
      UIColor.white.setFill()
      ctx.fill(CGRect(x: 0, y: 0, width: side, height: side))
      let inset: CGFloat = 40
      let box = CGRect(x: inset, y: inset, width: side - 2 * inset, height: side - 2 * inset)
      let scale = min(box.width / max(icon.size.width, 1), box.height / max(icon.size.height, 1))
      let size = CGSize(width: icon.size.width * scale, height: icon.size.height * scale)
      icon.draw(in: CGRect(x: box.midX - size.width / 2, y: box.midY - size.height / 2, width: size.width, height: size.height))
    }
  }
}
