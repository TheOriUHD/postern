import Contacts
import CryptoKit
import Intents
import Security
import UIKit
import UserNotifications

/// Turns a new-mail push into a "message from a person" notification: the sender's picture is the
/// main image and the Postern icon the small badge on it (iOS communication notifications).
///
/// The picture is the photo of a contact on this phone with the sender's address, otherwise the
/// icon of the sender's company (amazon.de, github.com …), fetched through this account's own Hub
/// with the sign-in the app keeps for this (NotificationHubAccess.swift). The phone contacts no
/// third party. Public mail services (gmail.com …) and companies without a usable icon keep the
/// normal look with the app icon.
///
/// Zero-access (docs/dev/ZERO-ACCESS.md): a Hub that knows this device's key sends "New mail" and
/// the preview in `sealed`, which only this device opens (the Postern app keeps the key in the
/// keychain group this extension shares).
final class NotificationService: UNNotificationServiceExtension {
  private var deliver: ((UNNotificationContent) -> Void)?
  private var pending: UNNotificationContent?
  private var task: URLSessionDataTask?

  override func didReceive(_ request: UNNotificationRequest, withContentHandler contentHandler: @escaping (UNNotificationContent) -> Void) {
    deliver = contentHandler
    let content = Self.withSoundSetting(Self.revealSealed(request.content) ?? request.content)
    pending = content
    let info = content.userInfo
    guard let email = (info["senderEmail"] as? String)?.lowercased(), !email.isEmpty else {
      finish(content)
      return
    }
    // A contact on this phone with that address and a photo comes first (also for gmail.com etc.).
    if let photo = Self.contactPhoto(for: email) {
      finish(Self.asMessage(content, email: email, picture: photo, thread: info["threadId"] as? String))
      return
    }
    guard let site = Self.iconSite(of: email) else {
      finish(content)
      return
    }
    icon(for: site) { [weak self] data in
      guard let self = self else { return }
      guard let data = data else {
        self.finish(content)
        return
      }
      self.finish(Self.asMessage(content, email: email, picture: data, thread: info["threadId"] as? String))
    }
  }

  override func serviceExtensionTimeWillExpire() {
    task?.cancel()
    if let content = pending { finish(content) }
  }

  private func finish(_ content: UNNotificationContent) {
    guard let deliver = deliver else { return }
    self.deliver = nil
    deliver(Self.arranged(content))
  }

  // MARK: - Grouping, actions, Focus

  /// A value of the push: at the top level or inside `body` (RelayPushPayload).
  private static func value(_ info: [AnyHashable: Any], _ key: String) -> Any? {
    info[key] ?? (info["body"] as? [String: Any])?[key]
  }

  /// Grouped by conversation (each message keeps its own notification: the Hub uses the
  /// message as the collapse id), the actions (Archive, Mark as Read, Reply), and the
  /// mailbox for Focus filters. A summary ("12 more new messages") has no actions and one
  /// group, so a newer summary sits on top of the older.
  private static func arranged(_ content: UNNotificationContent) -> UNNotificationContent {
    guard let c = content.mutableCopy() as? UNMutableNotificationContent else { return content }
    let info = content.userInfo
    let count = (value(info, "count") as? NSNumber)?.intValue ?? Int("\(value(info, "count") ?? "")") ?? 0
    if count > 0 {
      c.threadIdentifier = "summary"
      c.categoryIdentifier = ""
    } else {
      if let thread = value(info, "threadId") as? String, !thread.isEmpty {
        c.threadIdentifier = thread
      } else if let header = value(info, "messageIdHeader") as? String, !header.isEmpty {
        c.threadIdentifier = header
      }
      if c.categoryIdentifier.isEmpty, !c.threadIdentifier.isEmpty { c.categoryIdentifier = "mail" }
    }
    // Focus filters (the app's "Mailboxes" filter) match this against the chosen mailboxes.
    if let mailbox = value(info, "mailboxId") as? String, !mailbox.isEmpty {
      c.filterCriteria = mailbox
    }
    return c
  }

  // MARK: - Sound

  /// The relay asks for the default sound on every push; this device's Sound setting, which the
  /// app keeps in the shared keychain group (NotificationSound.swift), can take it away.
  /// The mailbox's sound from the push ("chime.wav" is bundled with this extension,
  /// "default" is the system's, "none" or "" is silent); without one, what the relay asked for.
  private static func withSoundSetting(_ content: UNNotificationContent) -> UNNotificationContent {
    guard let c = content.mutableCopy() as? UNMutableNotificationContent else { return content }
    if !soundOn() {
      c.sound = nil
      return c
    }
    if let name = value(content.userInfo, "sound") as? String {
      c.sound = sound(named: name)
    }
    return c
  }

  static func sound(named raw: String) -> UNNotificationSound? {
    let name = raw.trimmingCharacters(in: .whitespaces).lowercased()
    if name.isEmpty || name == "none" { return nil }
    if name == "default" { return .default }
    let file = name.hasSuffix(".wav") ? name : name + ".wav"
    guard ["chime.wav", "bell.wav", "ping.wav"].contains(file), Bundle.main.url(forResource: file, withExtension: nil) != nil else { return .default }
    return UNNotificationSound(named: UNNotificationSoundName(file))
  }

  private static func soundOn() -> Bool {
    var q: [String: Any] = [
      kSecClass as String: kSecClassGenericPassword,
      kSecAttrService as String: "app.postern.notification-sound",
      kSecAttrAccount as String: "default",
      kSecReturnData as String: true,
      kSecMatchLimit as String: kSecMatchLimitOne,
    ]
    if let g = keychainGroup { q[kSecAttrAccessGroup as String] = g }
    var out: CFTypeRef?
    guard SecItemCopyMatching(q as CFDictionary, &out) == errSecSuccess, let data = out as? Data else { return true }
    return String(decoding: data, as: UTF8.self) != "0"
  }

  private static var keychainGroup: String? {
    (Bundle.main.object(forInfoDictionaryKey: "PosternKeychainGroup") as? String).flatMap { g in
      g.isEmpty || g.hasPrefix("$") || g.hasPrefix(".") ? nil : g
    }
  }

  // MARK: - Sealed preview

  private struct Preview: Decodable {
    var title: String?
    var subtitle: String?
    var body: String?
    var senderEmail: String?
    var messageIdHeader: String?
  }

  /// The push with its sealed preview opened; nil when it has none or this device can't open it
  /// (it then stays "New mail").
  private static func revealSealed(_ content: UNNotificationContent) -> UNNotificationContent? {
    guard let sealed = content.userInfo["sealed"] as? String, let box = Data(base64Encoded: sealed),
          let json = openSealed(box, purpose: "postern-push-v1"),
          let preview = try? JSONDecoder().decode(Preview.self, from: json),
          let c = content.mutableCopy() as? UNMutableNotificationContent else { return nil }
    if let title = preview.title, !title.isEmpty { c.title = title }
    c.subtitle = preview.subtitle ?? ""
    c.body = preview.body ?? ""
    var info = content.userInfo
    info["sealed"] = nil
    if let email = preview.senderEmail, !email.isEmpty { info["senderEmail"] = email }
    if let header = preview.messageIdHeader, !header.isEmpty { info["messageIdHeader"] = header }
    c.userInfo = info
    return c
  }

  /// The app's device key (PosternKit ZeroAccessKeys): a Secure Enclave or keychain P-256 key.
  private static func deviceKey() -> SecKey? {
    let group = (Bundle.main.object(forInfoDictionaryKey: "PosternKeychainGroup") as? String).flatMap { g in
      g.isEmpty || g.hasPrefix("$") || g.hasPrefix(".") ? nil : g
    }
    for g in [group, nil] {
      var q: [String: Any] = [
        kSecClass as String: kSecClassKey,
        kSecAttrApplicationTag as String: Data("app.postern.device-key".utf8),
        kSecAttrKeyType as String: kSecAttrKeyTypeECSECPrimeRandom,
        kSecAttrKeyClass as String: kSecAttrKeyClassPrivate,
        kSecReturnRef as String: true,
        kSecMatchLimit as String: kSecMatchLimitOne,
      ]
      if let g = g { q[kSecAttrAccessGroup as String] = g }
      var out: CFTypeRef?
      if SecItemCopyMatching(q as CFDictionary, &out) == errSecSuccess, let ref = out, CFGetTypeID(ref) == SecKeyGetTypeID() {
        return (ref as! SecKey)
      }
      if group == nil { break }
    }
    return nil
  }

  /// Opens a box sealed to this device (hub/internal/zakeys SealTo): 0x01 | ephemeral public key (65)
  /// | nonce (12) | AES-256-GCM ciphertext and tag; key = HKDF-SHA256(ECDH, salt = ephemeral ‖ device
  /// public key, info = purpose), AAD = purpose.
  private static func openSealed(_ box: Data, purpose: String) -> Data? {
    let b = Data(box)
    guard b.count >= 1 + 65 + 12 + 16, b[0] == 1, let priv = deviceKey(), let pub = SecKeyCopyPublicKey(priv),
          let mine = SecKeyCopyExternalRepresentation(pub, nil) as Data? else { return nil }
    let eph = b.subdata(in: 1..<66)
    let attrs: [String: Any] = [kSecAttrKeyType as String: kSecAttrKeyTypeECSECPrimeRandom, kSecAttrKeyClass as String: kSecAttrKeyClassPublic]
    guard let ephKey = SecKeyCreateWithData(eph as CFData, attrs as CFDictionary, nil),
          let shared = SecKeyCopyKeyExchangeResult(priv, .ecdhKeyExchangeStandard, ephKey, [:] as CFDictionary, nil) as Data? else { return nil }
    let info = Data(purpose.utf8)
    let key = HKDF<SHA256>.deriveKey(inputKeyMaterial: SymmetricKey(data: shared), salt: eph + mine, info: info, outputByteCount: 32)
    let rest = b.subdata(in: 78..<b.count)
    guard let nonce = try? AES.GCM.Nonce(data: b.subdata(in: 66..<78)),
          let sealed = try? AES.GCM.SealedBox(nonce: nonce, ciphertext: rest.prefix(rest.count - 16), tag: rest.suffix(16)) else { return nil }
    return try? AES.GCM.open(sealed, using: key, authenticating: info)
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

  // MARK: - Company icon

  /// The same rules as PosternKit's SenderDomain (the extension doesn't link it). The Hub checks again.
  private static let publicMail: Set<String> = Set(("gmail.com googlemail.com yahoo.com ymail.com outlook.com hotmail.com live.com msn.com icloud.com me.com mac.com aol.com mail.com "
    + "email.com gmx.de gmx.net gmx.com web.de proton.me protonmail.com pm.me fastmail.com zoho.com yandex.ru mail.ru t-online.de "
    + "orange.fr free.fr qq.com 163.com 126.com posteo.de mailbox.org tutanota.com hotmail.de hotmail.co.uk hotmail.fr hotmail.it "
    + "hotmail.es outlook.de outlook.fr outlook.it outlook.es live.de live.co.uk live.fr live.nl yahoo.de yahoo.co.uk yahoo.fr "
    + "yahoo.it yahoo.es aol.de gmx.at gmx.ch gmx.fr mail.de freenet.de arcor.de online.de tutanota.de tuta.io proton.ch")
    .split(separator: " ").map(String.init))
  private static let secondLevel: Set<String> = ["co", "com", "org", "net", "ac", "gov", "edu", "ne", "or", "gv"]

  /// "news.email.amazon.co.uk" → "amazon.co.uk"; nil for public mail services and anything
  /// that isn't a plain host name.
  private static func iconSite(of email: String) -> String? {
    guard let at = email.lastIndex(of: "@") else { return nil }
    let host = String(email[email.index(after: at)...])
    let labels = host.split(separator: ".").map(String.init)
    guard labels.count >= 2, host.range(of: "^[a-z0-9.-]+$", options: .regularExpression) != nil else { return nil }
    let three = labels.count > 2 && secondLevel.contains(labels[labels.count - 2]) && labels[labels.count - 1].count == 2
    let site = labels.suffix(three ? 3 : 2).joined(separator: ".")
    return publicMail.contains(site) ? nil : site
  }

  private struct HubAccess: Decodable {
    var hubURL: String
    var token: String
    var edgeHeaders: [String: String]?
  }

  private static func hubAccess() -> HubAccess? {
    var q: [String: Any] = [
      kSecClass as String: kSecClassGenericPassword,
      kSecAttrService as String: "app.postern.notification-hub",
      kSecAttrAccount as String: "default",
      kSecReturnData as String: true,
      kSecMatchLimit as String: kSecMatchLimitOne,
    ]
    if let g = keychainGroup { q[kSecAttrAccessGroup as String] = g }
    var out: CFTypeRef?
    guard SecItemCopyMatching(q as CFDictionary, &out) == errSecSuccess, let data = out as? Data else { return nil }
    return try? JSONDecoder().decode(HubAccess.self, from: data)
  }

  /// The sign-in headers never follow a redirect (a gateway's login page, say).
  private final class NoRedirects: NSObject, URLSessionTaskDelegate {
    func urlSession(_ session: URLSession, task: URLSessionTask, willPerformHTTPRedirection response: HTTPURLResponse,
                    newRequest request: URLRequest, completionHandler: @escaping (URLRequest?) -> Void) {
      completionHandler(nil)
    }
  }

  private var cacheDir: URL {
    let dir = FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask)[0].appendingPathComponent("sender-icons", isDirectory: true)
    try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
    return dir
  }

  /// The company's icon on a white tile (PNG), from the cache (30 days; "no icon" is remembered
  /// for a day) or from the Hub. Being offline or signed out is not remembered.
  private func icon(for site: String, done: @escaping (Data?) -> Void) {
    let file = cacheDir.appendingPathComponent(site + ".png")
    let none = cacheDir.appendingPathComponent(site + ".none")
    let age: (URL) -> TimeInterval? = { url in
      guard let date = (try? FileManager.default.attributesOfItem(atPath: url.path))?[.modificationDate] as? Date else { return nil }
      return Date().timeIntervalSince(date)
    }
    if let a = age(file), a < 30 * 86400, let data = try? Data(contentsOf: file) {
      done(data)
      return
    }
    if let a = age(none), a < 86400 {
      done(nil)
      return
    }
    guard let access = Self.hubAccess(), let hub = URL(string: access.hubURL),
          var parts = URLComponents(url: hub.appendingPathComponent("api/v1/proxy/site-icon"), resolvingAgainstBaseURL: false) else {
      done(nil)
      return
    }
    parts.queryItems = [URLQueryItem(name: "site", value: site)]
    guard let url = parts.url else {
      done(nil)
      return
    }
    var request = URLRequest(url: url, cachePolicy: .reloadIgnoringLocalCacheData, timeoutInterval: 8)
    request.setValue("ios", forHTTPHeaderField: "X-MC-Client")
    for (name, value) in access.edgeHeaders ?? [:] { request.setValue(value, forHTTPHeaderField: name) }
    request.setValue("Bearer \(access.token)", forHTTPHeaderField: "Authorization")
    let config = URLSessionConfiguration.ephemeral
    config.httpCookieStorage = nil
    config.httpShouldSetCookies = false
    let session = URLSession(configuration: config, delegate: NoRedirects(), delegateQueue: nil)
    task = session.dataTask(with: request) { data, response, _ in
      let status = (response as? HTTPURLResponse)?.statusCode
      if status == 200, let data = data, data.count <= 512 * 1024, let raw = UIImage(data: data), raw.size.width * raw.scale >= 32,
         let png = Self.tile(raw).pngData() {
        try? png.write(to: file, options: .atomic)
        done(png)
        return
      }
      if status == 200 || status == 404 { FileManager.default.createFile(atPath: none.path, contents: Data()) }
      done(nil)
    }
    task?.resume()
    session.finishTasksAndInvalidate()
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
