import CryptoKit
import Foundation
import Security
import Testing
@testable import PosternKit

/// Device sealing must match the Hub (hub/internal/zakeys) and the web app (packages/core
/// zeroaccess.ts): the same box, opened here.
struct ZeroAccessTests {
    /// P-256 private scalar 01 02 … 20, as in packages/core/test/zeroaccess.test.ts.
    static let scalar = Data((1...32).map { UInt8($0) })
    static let publicKey = Data(base64Encoded: "BFFcPW6545a5BNP+yn9U/c0MwemXvzddylFa0KbDtANfRTa+OlDzGPv5pUdZAqIhUCvvDVfgjFOyzApW8X2fk1Q=")!
    /// Sealed by the Go side to `publicKey` with purpose "postern-pairing-v1".
    static let goBox = Data(base64Encoded: "AQRRa2Tn/gp+MDQNsGDn19Di/5BzCwh6eeF8tO+IQCtqM5cgxwisCVXHFAHee0cSPTRHUIxdJ4ZJOm2BxGRqht2tPstVZhmWrme629SlweV5hp7Xgd/5OmmppAhTNvJSEhuYPx7wEqLabOp3P2M1nlC3THeg0A1HCSUWxbyJ")!

    @Test func opensTheGoVectorWithCryptoKit() throws {
        let priv = try P256.KeyAgreement.PrivateKey(rawRepresentation: Self.scalar)
        #expect(priv.publicKey.x963Representation == Self.publicKey)
        let ecdh: (Data) throws -> Data = { eph in
            try priv.sharedSecretFromKeyAgreement(with: P256.KeyAgreement.PublicKey(x963Representation: eph)).withUnsafeBytes { Data($0) }
        }
        let plain = try DeviceSeal.open(Self.goBox, purpose: DeviceSeal.pairingPurpose, recipient: Self.publicKey, ecdh: ecdh)
        #expect(String(decoding: plain, as: UTF8.self) == "account-key-0123456789abcdefghij")
        #expect(throws: DeviceSeal.Failure.badBox) {
            try DeviceSeal.open(Self.goBox, purpose: DeviceSeal.pushPurpose, recipient: Self.publicKey, ecdh: ecdh)
        }
    }

    /// The app's own path: a keychain-style SecKey (what the Secure Enclave or the keychain hands back).
    @Test func opensTheGoVectorWithASecKey() throws {
        let attrs: [String: Any] = [kSecAttrKeyType as String: kSecAttrKeyTypeECSECPrimeRandom,
                                    kSecAttrKeyClass as String: kSecAttrKeyClassPrivate]
        let secKey = try #require(SecKeyCreateWithData((Self.publicKey + Self.scalar) as CFData, attrs as CFDictionary, nil))
        let device = try #require(DeviceKey(secKey))
        #expect(device.publicKey == Self.publicKey)
        #expect(device.publicKeyBase64 == Self.publicKey.base64EncodedString())
        #expect(!device.publicKeyBase64URL.contains("=") && !device.publicKeyBase64URL.contains("+") && !device.publicKeyBase64URL.contains("/"))
        let plain = try device.open(Self.goBox, purpose: DeviceSeal.pairingPurpose)
        #expect(String(decoding: plain, as: UTF8.self) == "account-key-0123456789abcdefghij")

        // Round trip, and the layout: 1 + 65 + 12 + plaintext + 16.
        let box = try DeviceSeal.seal(Data("hi".utf8), to: device.publicKey, purpose: DeviceSeal.pushPurpose)
        #expect(box.count == 1 + 65 + 12 + 2 + 16)
        #expect(try device.open(box, purpose: DeviceSeal.pushPurpose) == Data("hi".utf8))
        // Tampering is caught.
        var bad = box
        bad[bad.count - 1] ^= 1
        #expect(throws: DeviceSeal.Failure.badBox) { try device.open(bad, purpose: DeviceSeal.pushPurpose) }
        #expect(throws: DeviceSeal.Failure.badBox) { try device.open(Data([1, 2, 3]), purpose: DeviceSeal.pushPurpose) }
        #expect(throws: DeviceSeal.Failure.badPublicKey) { try DeviceSeal.seal(Data(), to: Data([4, 1]), purpose: DeviceSeal.pushPurpose) }
    }

    /// The keychain: a device key and K, a sealed push and a pairing box opened with them, sign-out.
    @Test func keysInTheKeychain() throws {
        let base = "app.postern.test.\(UUID().uuidString)"
        let keys = ZeroAccessKeys(deviceTag: "\(base).device-key", accountService: "\(base).account-key")
        defer { keys.deleteAll() }
        #expect(keys.deviceKey() == nil)
        let device = try #require(keys.newDeviceKey())
        #expect(keys.deviceKey()?.publicKey == device.publicKey)
        #expect(keys.deviceKeyOrNew()?.publicKey == device.publicKey, "kept, not made again")

        let preview = #"{"title":"Ada Lovelace","subtitle":"Notes","body":"On the engine","senderEmail":"ada@example.com","messageIdHeader":"<m1@example.com>"}"#
        let sealed = try DeviceSeal.seal(Data(preview.utf8), to: device.publicKey, purpose: DeviceSeal.pushPurpose).base64EncodedString()
        let opened = try #require(keys.openPush(sealed))
        #expect(opened.title == "Ada Lovelace")
        #expect(opened.senderEmail == "ada@example.com")
        #expect(opened.messageIdHeader == "<m1@example.com>")

        // Signed in through the browser or pairing: K arrives sealed to this device.
        let k = Data((0..<32).map { _ in UInt8.random(in: 0...255) })
        let box = try DeviceSeal.seal(k, to: device.publicKey, purpose: DeviceSeal.pairingPurpose).base64EncodedString()
        #expect(throws: (any Error).self) { try keys.openAccountKey(sealed) }
        try keys.saveAccountKey(try keys.openAccountKey(box))
        #expect(keys.accountKey() == k)

        // Approving another device: K sealed to its key, which opens it.
        let other = ZeroAccessKeys(deviceTag: "\(base).other", accountService: "\(base).other-account")
        defer { other.deleteAll() }
        let otherKey = try #require(other.newDeviceKey())
        let forOther = try #require(keys.sealAccountKey(to: otherKey.publicKeyBase64))
        #expect(try other.openAccountKey(forOther) == k)
        #expect(other.sealAccountKey(to: device.publicKeyBase64) == nil, "no K, nothing to send")

        keys.deleteAll()
        #expect(keys.deviceKey() == nil)
        #expect(keys.accountKey() == nil)
    }

    @Test func lockedMessagesAndStatus() throws {
        #expect(ServerMessage.parse(Data(#"{"type":"hello","cursor":3,"deviceId":"dev_1","locked":true}"#.utf8)) == .hello(cursor: 3, deviceId: "dev_1", locked: true))
        #expect(ServerMessage.parse(Data(#"{"type":"account.locked"}"#.utf8)) == .accountLocked)
        #expect(ServerMessage.parse(Data(#"{"type":"account.unlocked"}"#.utf8)) == .accountUnlocked)
        let status = try JSONDecoder().decode(EngineRunState.self, from: Data(#"{"running":true,"signedOut":false,"hubOnline":true,"pendingChanges":0,"locked":true}"#.utf8))
        #expect(status.locked)
        let old = try JSONDecoder().decode(EngineRunState.self, from: Data(#"{"running":true,"signedOut":false,"hubOnline":true,"pendingChanges":0}"#.utf8))
        #expect(!old.locked)
        #expect(APIError.server(status: 423, code: "locked", message: "Locked").isLocked)
        #expect(!APIError.server(status: 403, code: "locked", message: "x").isLocked)

        let r = try #require(DevicesPairingRequest.parse(#"{"type":"pairing.request","claimId":"clm_1","deviceName":"Phone","client":"ios","publicKey":"BAAA"}"#))
        #expect(r.publicKey == "BAAA")
    }

    @Test func loginURLCarriesTheDeviceKey() throws {
        let attrs: [String: Any] = [kSecAttrKeyType as String: kSecAttrKeyTypeECSECPrimeRandom,
                                    kSecAttrKeyClass as String: kSecAttrKeyClassPrivate]
        let secKey = try #require(SecKeyCreateWithData((Self.publicKey + Self.scalar) as CFData, attrs as CFDictionary, nil))
        let device = try #require(DeviceKey(secKey))
        let url = HubSignIn.loginURL(hub: URL(string: "https://mail.example.com")!, pkce: .init(verifier: "v", challenge: "c", state: "s"),
                                     deviceName: "Mac", deviceKey: device)
        let q = try #require(URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems)
        let value = try #require(q.first { $0.name == "device_key" }?.value)
        #expect(HubSignIn.base64urlDecode(value) == Self.publicKey)
    }
}
