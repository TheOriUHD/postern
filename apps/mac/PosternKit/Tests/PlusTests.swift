import Foundation
import Testing
@testable import PosternKit

/// The same cases as packages/core/test/plus.test.ts.
@Suite("Postern+")
struct PlusTests {
    let portal = URL(string: "https://plus.posternmail.app")!
    let hub = "https://abcdefghij.hub.posternmail.app"

    @Test func portalFallsBackToTheDefault() {
        #expect(PlusSignIn.portalURL(configured: "") == PlusSignIn.defaultPortal)
        #expect(PlusSignIn.portalURL(configured: nil) == PlusSignIn.defaultPortal)
        #expect(PlusSignIn.portalURL(configured: "http://evil.example") == PlusSignIn.defaultPortal)
        #expect(PlusSignIn.portalURL(configured: "not a url") == PlusSignIn.defaultPortal)
        #expect(PlusSignIn.portalURL(configured: "http://localhost:8790/").absoluteString == "http://localhost:8790")
        #expect(PlusSignIn.portalURL(configured: "https://plus.staging.example/x").absoluteString == "https://plus.staging.example")
    }

    @Test func connectURLCarriesTheContractsParameters() throws {
        let pkce = HubSignIn.PKCE(verifier: "v", challenge: String(repeating: "c", count: 43), state: "s1")
        let url = PlusSignIn.connectURL(portal: portal, deviceName: "Anna’s iPhone + iPad", pkce: pkce, publicKey: "BAAA_-", lang: "de")
        let c = try #require(URLComponents(url: url, resolvingAgainstBaseURL: false))
        #expect(c.scheme == "https" && c.host == "plus.posternmail.app" && c.path == "/app/connect")
        let q = Dictionary(uniqueKeysWithValues: (c.queryItems ?? []).map { ($0.name, $0.value ?? "") })
        #expect(q["client"] == PlusSignIn.client)
        #expect(q["device"] == "Anna’s iPhone + iPad")
        #expect(q["redirect_uri"] == "postern://plus-callback")
        #expect(q["code_challenge"] == String(repeating: "c", count: 43))
        #expect(q["code_challenge_method"] == "S256")
        #expect(q["public_key"] == "BAAA_-")
        #expect(q["state"] == "s1")
        #expect(q["lang"] == "de")
        let raw = try #require(c.percentEncodedQuery)
        #expect(raw.contains("redirect_uri=postern%3A%2F%2Fplus-callback"))
        // "+" must not reach the portal as a space.
        #expect(raw.contains("%2B"))

        let noKey = PlusSignIn.connectURL(portal: portal, deviceName: "x", pkce: pkce, publicKey: nil, lang: "fr")
        let items = URLComponents(url: noKey, resolvingAgainstBaseURL: false)?.queryItems ?? []
        #expect(!items.contains { $0.name == "public_key" })
        #expect(items.first { $0.name == "lang" }?.value == "en")
    }

    @Test func onlyThisPortalsHubsAreAccepted() {
        func allowed(_ h: String?, _ p: URL? = nil) -> String? { PlusSignIn.allowedHub(h, portal: p ?? portal)?.absoluteString }
        #expect(allowed(hub) == hub)
        #expect(allowed(hub + "/") == hub)
        #expect(allowed("https://ABCDEFGHIJ.hub.posternmail.app") == hub)
        #expect(allowed("http://abcdefghij.hub.posternmail.app") == nil)
        #expect(allowed("https://abcdefghij.hub.posternmail.app:8443") == nil)
        #expect(allowed("https://abcdefghij.hub.posternmail.app/x") == nil)
        #expect(allowed("https://abcdefghij.hub.posternmail.app?x=1") == nil)
        #expect(allowed("https://u:p@abcdefghij.hub.posternmail.app") == nil)
        #expect(allowed("https://evil.example") == nil)
        #expect(allowed("https://hub.posternmail.app") == nil)
        #expect(allowed("https://a.b.hub.posternmail.app") == nil)
        #expect(allowed("https://x.hub.posternmail.app.evil.example") == nil)
        #expect(allowed("https://-x.hub.posternmail.app") == nil)
        #expect(allowed("https://localhost:9000") == nil)
        #expect(allowed("") == nil)
        #expect(allowed(nil) == nil)
        #expect(allowed("::") == nil)
        // A development portal on this computer accepts development Hubs on this computer only.
        let local = URL(string: "http://localhost:8790")!
        #expect(allowed("http://localhost:9101", local) == "http://localhost:9101")
        #expect(allowed("http://127.0.0.1:9101", local) == "http://127.0.0.1:9101")
        #expect(allowed(hub, local) == nil)
    }

    @Test func callbackParsing() {
        let encodedHub = hub.addingPercentEncoding(withAllowedCharacters: .alphanumerics)!
        func cb(_ q: String) -> URL { URL(string: "postern://plus-callback?\(q)")! }
        func parse(_ u: URL, _ state: String = "S") -> PlusSignIn.Callback { PlusSignIn.parseCallback(u, expectedState: state, portal: portal) }

        #expect(PlusSignIn.isCallback(cb("a=1")))
        #expect(PlusSignIn.isCallback(URL(string: "POSTERN://plus-callback")!))
        #expect(!PlusSignIn.isCallback(URL(string: "postern://auth?code=x")!))
        #expect(!PlusSignIn.isCallback(URL(string: "postern://plus-callbackx")!))

        let edge = HubSignIn.base64url(Data(#"{"CF-Access-Client-Id":"id"}"#.utf8))
        #expect(parse(cb("hub=\(encodedHub)&code=C&state=S&edge=\(edge)"))
            == .code(hub: URL(string: hub)!, code: "C", edgeHeaders: ["CF-Access-Client-Id": "id"]))
        #expect(parse(cb("hub=\(encodedHub)&code=C&state=S")) == .code(hub: URL(string: hub)!, code: "C", edgeHeaders: nil))
        #expect(parse(cb("hub=\(encodedHub)&code=C&state=T")) == .stateMismatch)
        #expect(parse(cb("hub=\(encodedHub)&code=C")) == .stateMismatch)
        #expect(parse(cb("hub=\(encodedHub)&code=C&state="), "") == .stateMismatch)
        #expect(parse(cb("error=access_denied&state=S")) == .denied)
        #expect(parse(cb("error=server_error&error_description=Nope&state=S")) == .invalid("Nope"))
        #expect(parse(cb("hub=\(encodedHub)&state=S")) == .invalid(nil))
        #expect(parse(cb("hub=https%3A%2F%2Fevil.example&code=C&state=S")) == .badHub)
        #expect(parse(cb("code=C&state=S")) == .badHub)
        #expect(parse(URL(string: "postern://auth?code=C&state=S")!) == .invalid(nil))
    }

    @Test func stepUpErrors() {
        #expect(PlusStepUp.from(PlusStepUp(password: true, message: "Enter your password")) == PlusStepUp(password: true, message: "Enter your password"))
        #expect(PlusStepUp.from(APIError.server(status: 403, code: "reauth_required", message: "Sign in again")) == PlusStepUp(password: false, message: "Sign in again"))
        #expect(PlusStepUp.from(APIError.server(status: 403, code: "forbidden", message: "No")) == nil)
        #expect(PlusStepUp.from(CancellationError()) == nil)
    }

    @Test func decodesStatus() throws {
        let json = #"{"hosted":true,"portalUrl":"https://plus.posternmail.app","plan":"family","status":"past_due","periodEndsAt":"2027-01-19T10:00:00.000Z","role":"member"}"#
        let s = try APIJSON.decoder().decode(PlusStatus.self, from: Data(json.utf8))
        #expect(s.plan == .family && s.plan.displayName == "Postern+ Family")
        #expect(s.status == .pastDue)
        #expect(s.role == .member)
        #expect(s.trialEndsAt == nil)
        #expect(s.periodEndsAt == APIJSON.parseDate("2027-01-19T10:00:00Z"))
        #expect(s.portal.absoluteString == "https://plus.posternmail.app")
        #expect(PlusSignIn.deletePageURL(portal: s.portalOrigin).absoluteString == "https://plus.posternmail.app/delete")
        // A value this build doesn't know yet still shows the section.
        let newer = #"{"hosted":true,"portalUrl":"http://evil.example","plan":"team","status":"paused","role":"owner"}"#
        let n = try APIJSON.decoder().decode(PlusStatus.self, from: Data(newer.utf8))
        #expect(n.plan == .plus && n.status == .active && n.role == .owner)
        #expect(n.portal == PlusSignIn.portal)
    }

    @Test func expiredCodeAndOfflineFailures() {
        #expect(PlusSignIn.failure(.server(status: 400, code: "invalid_request", message: "x")) == .expired)
        #expect(PlusSignIn.failure(.transport("offline")) == .offline)
        #expect(PlusSignIn.failure(.server(status: 500, code: "internal", message: "Boom")) == .other("Boom"))
    }
}

/// Answers for the Hub, without a network.
@Suite("Postern+ API", .serialized)
struct PlusAPITests {
    @Test func selfHostedHubHasNoStatus() async throws {
        let api = PlusStub.client { _ in (404, #"{"error":{"code":"not_found","message":"Not found"}}"#) }
        #expect(try await api.plusStatus() == nil)
        let old = PlusStub.client { _ in (405, "") }
        #expect(try await old.plusStatus() == nil)
        let down = PlusStub.client { _ in (502, #"{"error":{"code":"bad_gateway","message":"Down"}}"#) }
        await #expect(throws: APIError.self) { try await down.plusStatus() }
    }

    @Test func hostedHubStatus() async throws {
        let api = PlusStub.client { req in
            #expect(req.url?.path == "/api/v1/plus")
            return (200, #"{"hosted":true,"portalUrl":"https://plus.posternmail.app","plan":"plus","status":"trial","trialEndsAt":"2027-01-02T00:00:00Z","role":"owner"}"#)
        }
        let s = try #require(try await api.plusStatus())
        #expect(s.status == .trial && s.role == .owner && s.trialEndsAt != nil)
    }

    @Test func deleteAccountStepUpAndSuccess() async throws {
        let password = PlusStub.client { _ in (403, #"{"error":{"code":"reauth_required","message":"Enter your password","details":{"password":true}}}"#) }
        await #expect(throws: PlusStepUp(password: true, message: "Enter your password")) { try await password.plusDeleteAccount() }
        let code = PlusStub.client { _ in (403, #"{"error":{"code":"reauth_required","message":"Confirm","details":{"password":false}}}"#) }
        await #expect(throws: PlusStepUp(password: false, message: "Confirm")) { try await code.plusDeleteAccount() }
        let other = PlusStub.client { _ in (403, #"{"error":{"code":"forbidden","message":"No"}}"#) }
        await #expect(throws: APIError.server(status: 403, code: "forbidden", message: "No")) { try await other.plusDeleteAccount() }

        let ok = PlusStub.client { req in
            #expect(req.httpMethod == "POST")
            let body = PlusStub.body(req).flatMap { try? JSONSerialization.jsonObject(with: $0) as? [String: String] }
            #expect(body == ["password": "hunter22"])
            return (202, #"{"deletesAt":"2027-01-18T12:00:00.000Z","manageUrl":"https://plus.posternmail.app/delete"}"#)
        }
        let r = try await ok.plusDeleteAccount(password: "hunter22")
        #expect(r.deletesAt == APIJSON.parseDate("2027-01-18T12:00:00Z"))
        #expect(r.manageUrl == "https://plus.posternmail.app/delete")
    }

    @MainActor @Test func deletionWalksThroughTheStepUp() async throws {
        let status = PlusStatus(portalUrl: "https://plus.posternmail.app", plan: .plus, status: .active, role: .owner)
        let calls = Counter()
        let codeFirst = PlusStub.client { req in
            let n = calls.next()
            let body = PlusStub.body(req).flatMap { try? JSONSerialization.jsonObject(with: $0) as? [String: String] } ?? [:]
            if n == 1 { #expect(body.isEmpty) } else { #expect(body == ["code": "123456"]) }
            return (403, #"{"error":{"code":"reauth_required","message":"Confirm it","details":{"password":false}}}"#)
        }
        let d = PlusAccountDeletion(status: status, api: codeFirst)
        #expect(d.browserURL.absoluteString == "https://plus.posternmail.app/delete")
        await d.start()
        #expect(d.step == .stepUp(.code))
        await d.confirm(code: "123 456")
        #expect(d.step == .stepUp(.browserOnly))

        let passwordThenDone = Counter()
        let api = PlusStub.client { _ in
            passwordThenDone.next() == 1
                ? (403, #"{"error":{"code":"reauth_required","message":"Password","details":{"password":true}}}"#)
                : (202, #"{"deletesAt":"2027-01-18T12:00:00Z","manageUrl":"https://plus.posternmail.app/delete"}"#)
        }
        let p = PlusAccountDeletion(status: status, api: api)
        await p.start()
        #expect(p.step == .stepUp(.password))
        await p.confirm(password: "pw")
        #expect(p.step == .done(deletesAt: APIJSON.parseDate("2027-01-18T12:00:00Z")!))
    }
}

final class Counter: @unchecked Sendable {
    private let lock = NSLock()
    private var n = 0
    func next() -> Int { lock.withLock { n += 1; return n } }
}

/// A URLProtocol that answers every request with the test's handler.
final class PlusStub: URLProtocol, @unchecked Sendable {
    typealias Handler = @Sendable (URLRequest) -> (Int, String)
    nonisolated(unsafe) static var handlers: [String: Handler] = [:]
    static let lock = NSLock()

    static func client(_ handler: @escaping Handler) -> APIClient {
        let host = "h\(UUID().uuidString.prefix(8).lowercased()).test"
        lock.withLock { handlers[host] = handler }
        let config = URLSessionConfiguration.ephemeral
        config.protocolClasses = [PlusStub.self]
        return APIClient(baseURL: URL(string: "https://\(host)")!, token: "t", session: URLSession(configuration: config))
    }

    static func body(_ req: URLRequest) -> Data? {
        if let b = req.httpBody { return b }
        guard let s = req.httpBodyStream else { return nil }
        s.open()
        defer { s.close() }
        var data = Data()
        var buf = [UInt8](repeating: 0, count: 4096)
        while s.hasBytesAvailable {
            let n = s.read(&buf, maxLength: buf.count)
            if n <= 0 { break }
            data.append(buf, count: n)
        }
        return data
    }

    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

    override func startLoading() {
        let handler = Self.lock.withLock { Self.handlers[request.url?.host() ?? ""] }
        let (status, body) = handler?(request) ?? (500, "")
        let response = HTTPURLResponse(url: request.url!, statusCode: status, httpVersion: "HTTP/1.1", headerFields: ["Content-Type": "application/json"])!
        client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
        client?.urlProtocol(self, didLoad: Data(body.utf8))
        client?.urlProtocolDidFinishLoading(self)
    }

    override func stopLoading() {}
}
