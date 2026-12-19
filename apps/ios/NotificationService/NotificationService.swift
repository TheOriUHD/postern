import Contacts
import CryptoKit
import Intents
import Security
import UIKit
import UserNotifications

/// Turns a new-mail push into a "message from a person" notification: the sender's picture is the
/// main image and the Postern icon the small badge on it (iOS communication notifications).
///
/// The picture is the photo of a contact on this phone with the sender's address. Without one the
/// notification keeps the normal look with the app icon. The extension contacts no one: company
/// icons would have to come from a third party (it has no sign-in to fetch them through the Hub),
/// and the sender's domain must not leave the phone.
///
/// Zero-access (docs/dev/ZERO-ACCESS.md): a Hub that knows this device's key sends "New mail" and
/// the preview in `sealed`, which only this device opens (the Postern app keeps the key in the
/// keychain group this extension shares).
final class NotificationService: UNNotificationServiceExtension {
  private var deliver: ((UNNotificationContent) -> Void)?
  private var pending: UNNotificationContent?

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
    finish(content)
  }

  override func serviceExtensionTimeWillExpire() {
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
}
