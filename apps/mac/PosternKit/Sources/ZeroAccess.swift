import CryptoKit
import Foundation
import os
import Security

// Zero-access encryption on this device (docs/dev/ZERO-ACCESS.md, "Device keys, sealed pushes and
// pairing"): a P-256 device key whose public half the Hub knows, boxes sealed to it (push previews,
// the account key at sign-in and pairing), and the account key K itself.

/// The sealed box shared with the Hub (`zakeys.SealTo`) and the web app (`sealTo`):
/// `0x01 | ephemeral public key (65, uncompressed) | nonce (12) | AES-256-GCM ciphertext and tag`,
/// key = HKDF-SHA256(ECDH, salt = ephemeral ‖ recipient public key, info = purpose), AAD = purpose.
public enum DeviceSeal {
    /// A push preview (`{title, subtitle, body, senderEmail, messageIdHeader}`).
    public static let pushPurpose = "postern-push-v1"
    /// The account key, at app sign-in and pairing.
    public static let pairingPurpose = "postern-pairing-v1"

    public enum Failure: Error, Sendable, Equatable {
        case badPublicKey
        case badBox
    }

    /// Seals `plaintext` so only the holder of `recipient`'s private key opens it.
    public static func seal(_ plaintext: Data, to recipient: Data, purpose: String) throws -> Data {
        guard recipient.count == 65, let pub = try? P256.KeyAgreement.PublicKey(x963Representation: recipient) else { throw Failure.badPublicKey }
        let eph = P256.KeyAgreement.PrivateKey()
        let shared = try eph.sharedSecretFromKeyAgreement(with: pub).withUnsafeBytes { Data($0) }
        let ephPub = eph.publicKey.x963Representation
        let key = boxKey(shared: shared, eph: ephPub, recipient: recipient, purpose: purpose)
        let box = try AES.GCM.seal(plaintext, using: key, authenticating: Data(purpose.utf8))
        var out = Data([1])
        out.append(ephPub)
        out.append(contentsOf: box.nonce)
        out.append(box.ciphertext)
        out.append(box.tag)
        return out
    }

    /// Opens a box sealed to `recipient`; `ecdh` turns the box's ephemeral public key (65 bytes) into
    /// the raw ECDH shared secret with the recipient's private key.
    public static func open(_ box: Data, purpose: String, recipient: Data, ecdh: (Data) throws -> Data) throws -> Data {
        let b = Data(box)
        guard b.count >= 1 + 65 + 12 + 16, b[b.startIndex] == 1 else { throw Failure.badBox }
        let eph = b.subdata(in: 1..<66)
        let nonce = b.subdata(in: 66..<78)
        let rest = b.subdata(in: 78..<b.count)
        let shared = try ecdh(eph)
        let key = boxKey(shared: shared, eph: eph, recipient: recipient, purpose: purpose)
        do {
            let sealed = try AES.GCM.SealedBox(nonce: AES.GCM.Nonce(data: nonce), ciphertext: rest.prefix(rest.count - 16), tag: rest.suffix(16))
            return try AES.GCM.open(sealed, using: key, authenticating: Data(purpose.utf8))
        } catch {
            throw Failure.badBox
        }
    }

    static func boxKey(shared: Data, eph: Data, recipient: Data, purpose: String) -> SymmetricKey {
        HKDF<SHA256>.deriveKey(inputKeyMaterial: SymmetricKey(data: shared), salt: eph + recipient, info: Data(purpose.utf8), outputByteCount: 32)
    }
}

/// What a sealed new-mail push holds (the Hub's push preview).
public struct SealedPushContent: Decodable, Sendable, Equatable {
    public var title: String?
    public var subtitle: String?
    public var body: String?
    public var senderEmail: String?
    public var messageIdHeader: String?
}

/// This device's P-256 key pair: in the Secure Enclave where there is one, else a normal keychain key.
public struct DeviceKey: @unchecked Sendable {
    let privateKey: SecKey
    /// The 65-byte uncompressed public point (0x04 ‖ X ‖ Y).
    public let publicKey: Data

    init?(_ privateKey: SecKey) {
        guard let pub = SecKeyCopyPublicKey(privateKey),
              let raw = SecKeyCopyExternalRepresentation(pub, nil) as Data?, raw.count == 65 else { return nil }
        self.privateKey = privateKey
        self.publicKey = raw
    }

    /// Base64 (standard), as `PUT /devices/current/key` and the pairing claim take it.
    public var publicKeyBase64: String { publicKey.base64EncodedString() }
    /// Base64url without padding, as the app sign-in page's `device_key` takes it.
    public var publicKeyBase64URL: String { HubSignIn.base64url(publicKey) }

    /// Opens a box sealed to this device.
    public func open(_ box: Data, purpose: String) throws -> Data {
        try DeviceSeal.open(box, purpose: purpose, recipient: publicKey) { eph in try Self.ecdh(privateKey, eph) }
    }

    /// The raw ECDH shared secret (the X coordinate) of `privateKey` and a peer's public point.
    static func ecdh(_ privateKey: SecKey, _ peer: Data) throws -> Data {
        let attrs: [String: Any] = [kSecAttrKeyType as String: kSecAttrKeyTypeECSECPrimeRandom,
                                    kSecAttrKeyClass as String: kSecAttrKeyClassPublic]
        guard let pub = SecKeyCreateWithData(peer as CFData, attrs as CFDictionary, nil) else { throw DeviceSeal.Failure.badBox }
        var error: Unmanaged<CFError>?
        guard let shared = SecKeyCopyKeyExchangeResult(privateKey, .ecdhKeyExchangeStandard, pub, [:] as CFDictionary, &error) as Data? else {
            throw DeviceSeal.Failure.badBox
        }
        return shared
    }
}

/// Where this device keeps its device key and the account key K.
///
/// iPhone and iPad: the device key sits in the keychain access group the notification service
/// extension shares (`PosternKeychainGroup` in Info.plist), so it can open sealed pushes; K stays in
/// the app's own group. Both are readable after the first unlock, for pushes and wake-ups that come
/// while the phone is locked. Mac: the login keychain (or the Secure Enclave key's own keychain).
public struct ZeroAccessKeys: Sendable {
    /// The device key's application tag (the notification service extension looks it up by this).
    public let deviceTag: String
    /// The account key's generic-password service.
    public let accountService: String
    /// The access group shared with the notification service extension, if this build has one.
    public let sharedGroup: String?

    private static let log = Logger(subsystem: "app.postern", category: "zero-access")
    private static let account = "default"

    public init(deviceTag: String, accountService: String, sharedGroup: String? = nil) {
        self.deviceTag = deviceTag
        self.accountService = accountService
        self.sharedGroup = sharedGroup
    }

    /// The keys for a saved sign-in kept in `keychain`.
    public init(for keychain: SessionKeychain) {
        #if os(iOS)
        // Fixed names: the notification service extension doesn't know the session's service.
        self.init(deviceTag: "app.postern.device-key", accountService: "app.postern.account-key", sharedGroup: Self.infoGroup)
        #else
        self.init(deviceTag: "\(keychain.service).device-key", accountService: "\(keychain.service).account-key")
        #endif
    }

    /// `$(AppIdentifierPrefix)app.postern.shared` from Info.plist; nil when the build has no team prefix.
    static var infoGroup: String? {
        guard let g = Bundle.main.object(forInfoDictionaryKey: "PosternKeychainGroup") as? String,
              !g.isEmpty, !g.hasPrefix("$"), !g.hasPrefix(".") else { return nil }
        return g
    }

    // MARK: Device key

    private var tagData: Data { Data(deviceTag.utf8) }

    private func keyQuery(dataProtection: Bool) -> [String: Any] {
        var q: [String: Any] = [kSecClass as String: kSecClassKey,
                                kSecAttrApplicationTag as String: tagData,
                                kSecAttrKeyType as String: kSecAttrKeyTypeECSECPrimeRandom,
                                kSecAttrKeyClass as String: kSecAttrKeyClassPrivate]
        #if os(macOS)
        if dataProtection { q[kSecUseDataProtectionKeychain as String] = true }
        #endif
        return q
    }

    /// The Mac looks in both keychains: a Secure Enclave key lives in the data protection keychain,
    /// the fallback key in the login keychain.
    private var keychains: [Bool] {
        #if os(macOS)
        [true, false]
        #else
        [true]
        #endif
    }

    /// The device key, if this device has one.
    public func deviceKey() -> DeviceKey? {
        for dp in keychains {
            var q = keyQuery(dataProtection: dp)
            q[kSecReturnRef as String] = true
            q[kSecMatchLimit as String] = kSecMatchLimitOne
            var out: CFTypeRef?
            if SecItemCopyMatching(q as CFDictionary, &out) == errSecSuccess, let ref = out, CFGetTypeID(ref) == SecKeyGetTypeID() {
                if let key = DeviceKey(ref as! SecKey) { return key }
            }
        }
        return nil
    }

    /// The device key, made now if there is none.
    public func deviceKeyOrNew() -> DeviceKey? {
        deviceKey() ?? newDeviceKey()
    }

    /// A fresh device key (a new sign-in): the old one is deleted.
    @discardableResult
    public func newDeviceKey() -> DeviceKey? {
        deleteDeviceKey()
        let access = SecAccessControlCreateWithFlags(nil, kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly, .privateKeyUsage, nil)
        var attempts: [(enclave: Bool, group: String?, dp: Bool)] = []
        #if os(macOS)
        attempts = [(true, nil, true), (false, nil, false)]
        #else
        if let sharedGroup { attempts += [(true, sharedGroup, true), (false, sharedGroup, true)] }
        attempts += [(true, nil, true), (false, nil, true)]
        #endif
        for a in attempts {
            #if targetEnvironment(simulator)
            if a.enclave { continue }
            #endif
            var priv: [String: Any] = [kSecAttrIsPermanent as String: true,
                                       kSecAttrApplicationTag as String: tagData,
                                       kSecAttrLabel as String: "Postern device key"]
            var attrs: [String: Any] = [kSecAttrKeyType as String: kSecAttrKeyTypeECSECPrimeRandom,
                                        kSecAttrKeySizeInBits as String: 256]
            if a.enclave {
                guard let access else { continue }
                attrs[kSecAttrTokenID as String] = kSecAttrTokenIDSecureEnclave
                priv[kSecAttrAccessControl as String] = access
            } else {
                priv[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
            }
            if let g = a.group { priv[kSecAttrAccessGroup as String] = g }
            #if os(macOS)
            if a.dp { attrs[kSecUseDataProtectionKeychain as String] = true }
            #endif
            attrs[kSecPrivateKeyAttrs as String] = priv
            var error: Unmanaged<CFError>?
            if let key = SecKeyCreateRandomKey(attrs as CFDictionary, &error), let k = DeviceKey(key) {
                Self.log.info("device key made (enclave: \(a.enclave), shared: \(a.group != nil))")
                return k
            }
            Self.log.info("device key (enclave: \(a.enclave), shared: \(a.group != nil)): \(error?.takeRetainedValue().localizedDescription ?? "?", privacy: .public)")
        }
        return nil
    }

    public func deleteDeviceKey() {
        for dp in keychains {
            SecItemDelete(keyQuery(dataProtection: dp) as CFDictionary)
        }
    }

    // MARK: Account key

    private var accountQuery: [String: Any] {
        [kSecClass as String: kSecClassGenericPassword,
         kSecAttrService as String: accountService,
         kSecAttrAccount as String: Self.account]
    }

    /// K, if this device holds it.
    public func accountKey() -> Data? {
        var q = accountQuery
        q[kSecReturnData as String] = true
        q[kSecMatchLimit as String] = kSecMatchLimitOne
        var out: CFTypeRef?
        guard SecItemCopyMatching(q as CFDictionary, &out) == errSecSuccess, let data = out as? Data, data.count == 32 else { return nil }
        return data
    }

    public func saveAccountKey(_ key: Data) throws {
        guard key.count == 32 else { throw DeviceSeal.Failure.badBox }
        let status = SecItemUpdate(accountQuery as CFDictionary, [kSecValueData as String: key] as CFDictionary)
        if status == errSecItemNotFound {
            var add = accountQuery
            add[kSecValueData as String] = key
            add[kSecAttrLabel as String] = "Postern account key"
            add[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
            let s = SecItemAdd(add as CFDictionary, nil)
            guard s == errSecSuccess else { throw KeychainError.status(s) }
        } else if status != errSecSuccess {
            throw KeychainError.status(status)
        }
    }

    public func deleteAccountKey() {
        SecItemDelete(accountQuery as CFDictionary)
    }

    /// Signing out: the device key and K go.
    public func deleteAll() {
        deleteDeviceKey()
        deleteAccountKey()
    }

    // MARK: Boxes

    /// Opens a sealed account key (base64) from the sign-in page or the approving device.
    public func openAccountKey(_ sealed: String) throws -> Data {
        guard let box = Data(base64Encoded: sealed), let key = deviceKey() else { throw DeviceSeal.Failure.badBox }
        let k = try key.open(box, purpose: DeviceSeal.pairingPurpose)
        guard k.count == 32 else { throw DeviceSeal.Failure.badBox }
        return k
    }

    /// K sealed to another device's public key (base64), for approving its sign-in; nil when this
    /// device holds no K or the key isn't one.
    public func sealAccountKey(to publicKey: String?) -> String? {
        guard let publicKey, let raw = Data(base64Encoded: publicKey), let k = accountKey() else { return nil }
        return (try? DeviceSeal.seal(k, to: raw, purpose: DeviceSeal.pairingPurpose))?.base64EncodedString()
    }

    /// The preview in a sealed push (`sealed`, base64, next to `aps`).
    public func openPush(_ sealed: String) -> SealedPushContent? {
        guard let box = Data(base64Encoded: sealed), let key = deviceKey(),
              let json = try? key.open(box, purpose: DeviceSeal.pushPurpose) else { return nil }
        return try? JSONDecoder().decode(SealedPushContent.self, from: json)
    }
}

extension APIClient {
    /// PUT /devices/current/key: this device's public key, so pushes and pairing boxes can be sealed to it.
    public func registerDeviceKey(_ publicKey: String) async throws {
        try await sendNoContent("PUT", "/api/v1/devices/current/key", json: ["publicKey": publicKey])
    }

    /// POST /engine/unlock (the in-app engine only): the encryption password unlocks the Hub; the
    /// answer is K, to keep.
    public func unlockEngine(password: String) async throws -> Data {
        struct Answer: Decodable { var accountKey: String }
        let a: Answer = try await send("POST", "/api/v1/engine/unlock", json: ["password": password])
        guard let k = Data(base64Encoded: a.accountKey), k.count == 32 else { throw APIError.decoding("no account key") }
        return k
    }

    /// PUT /engine/account-key: K for the running engine ("" forgets it).
    public func setEngineAccountKey(_ key: Data?) async throws {
        try await sendNoContent("PUT", "/api/v1/engine/account-key", json: ["key": key?.base64EncodedString() ?? ""])
    }
}

extension APIError {
    /// 423 `locked`: the Hub keeps this account's data locked until a device unlocks it.
    public var isLocked: Bool {
        if case .server(423, let code, _) = self { return code == "locked" }
        return false
    }
}

extension Notification.Name {
    /// Posted (object: the APIClient) when the Hub answers 423 `locked`.
    public static let posternAccountLocked = Notification.Name("app.postern.accountLocked")
}
