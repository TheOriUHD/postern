import AppKit
import XCTest

/// Base for the UI tests. They drive the real app against a local development Hub with
/// `devmail` (never a real Hub or real credentials): `scripts/ui-test.sh` starts both, signs a
/// test device in and passes the details as TEST_RUNNER_POSTERN_UI_* variables. Without them
/// every test is skipped.
///
/// - POSTERN_UI_HUB        http://127.0.0.1:PORT of the dev Hub
/// - POSTERN_UI_TOKEN      a desktop device token for the app (handed over in the environment;
///                         nothing is written to the keychain)
/// - POSTERN_UI_API_TOKEN  a second device's token, for changes "from another device"
/// - POSTERN_UI_DEVMAIL    devmail's control API, to deliver new mail
/// - POSTERN_UI_SHOTS      optional folder for v3-*.png screenshots
class PosternUITestCase: XCTestCase {
    struct Config {
        let hub: String
        let token: String
        let apiToken: String
        let devmail: String
        let shots: String?
    }

    static let config: Config? = {
        let e = ProcessInfo.processInfo.environment
        guard let hub = e["POSTERN_UI_HUB"], let token = e["POSTERN_UI_TOKEN"], let devmail = e["POSTERN_UI_DEVMAIL"],
              !hub.isEmpty, !token.isEmpty, !devmail.isEmpty else { return nil }
        return Config(hub: hub, token: token, apiToken: e["POSTERN_UI_API_TOKEN"] ?? token, devmail: devmail, shots: e["POSTERN_UI_SHOTS"])
    }()

    var config: Config!
    var app: XCUIApplication!

    /// The test's own sender, so its mail is easy to tell from the seeded corpus.
    let tester = "Ada Tester <ada@tester.example>"

    override func setUpWithError() throws {
        continueAfterFailure = false
        guard let c = Self.config else {
            throw XCTSkip("Needs a dev Hub: run apps/mac/scripts/ui-test.sh")
        }
        config = c
    }

    override func tearDownWithError() throws {
        app?.terminate()
    }

    // MARK: Launch

    @discardableResult
    func launch(dark: Bool = false, environment: [String: String] = [:], defaults: [String: String] = [:]) -> XCUIApplication {
        let app = XCUIApplication()
        var env = [
            "POSTERN_DEV_HUB_URL": config.hub,
            "POSTERN_DEV_HUB_TOKEN": config.token,
            "POSTERN_DEV_KEYCHAIN_SERVICE": "env",
            "POSTERN_DEV_NO_NOTIFICATION_PROMPT": "1",
        ]
        env.merge(environment) { $1 }
        app.launchEnvironment = env
        // Argument-domain defaults: they win over the saved ones and are never written back.
        var args = ["-ApplePersistenceIgnoreState", "YES", "-NSQuitAlwaysKeepsWindows", "NO"]
        if dark { args += ["-AppleInterfaceStyle", "Dark"] }
        for (k, v) in defaults { args += ["-" + k, v] }
        app.launchArguments = args
        app.launch()
        app.activate()
        self.app = app
        return app
    }

    /// Launches and waits until the conversation list shows mail.
    @discardableResult
    func launchToInbox(dark: Bool = false, environment: [String: String] = [:], defaults: [String: String] = [:]) -> XCUIApplication {
        let app = launch(dark: dark, environment: environment, defaults: defaults)
        XCTAssertTrue(element("threadList").waitForExistence(timeout: 60), "the conversation list never appeared")
        XCTAssertTrue(rows.firstMatch.waitForExistence(timeout: 60), "no conversations arrived from the dev Hub")
        return app
    }

    var window: XCUIElement { app.windows.firstMatch }

    func element(_ id: String) -> XCUIElement {
        app.descendants(matching: .any).matching(identifier: id).firstMatch
    }

    func elements(_ id: String) -> XCUIElementQuery {
        app.descendants(matching: .any).matching(identifier: id)
    }

    var rows: XCUIElementQuery { elements("threadRow") }

    /// The conversation row whose label (senders, subject, snippet, date) contains `text`.
    func row(_ text: String, timeout: TimeInterval = 45) -> XCUIElement {
        // The row's text is its label up to macOS 26 and its value on macOS 27.
        let r = rows.matching(NSPredicate(format: "label CONTAINS %@ OR value CONTAINS %@", text, text)).firstMatch
        XCTAssertTrue(r.waitForExistence(timeout: timeout), "no conversation with “\(text)”")
        return r
    }

    func open(_ text: String) {
        let r = row(text)
        r.click()
        XCTAssertTrue(element("conversation").waitForExistence(timeout: 20), "the conversation did not open")
    }

    func sidebar(_ viewId: String) {
        let item = element("sidebar.\(viewId)")
        XCTAssertTrue(item.waitForExistence(timeout: 10), "no sidebar item \(viewId)")
        item.click()
    }

    func menu(_ path: String...) {
        precondition(!path.isEmpty)
        app.menuBars.menuBarItems[path[0]].click()
        for title in path.dropFirst() {
            let item = app.menuBars.menuItems[title]
            XCTAssertTrue(item.waitForExistence(timeout: 5), "no menu item \(title)")
            item.click()
        }
    }

    func waitGone(_ e: XCUIElement, timeout: TimeInterval = 15) -> Bool {
        let p = expectation(for: NSPredicate(format: "exists == false"), evaluatedWith: e)
        return XCTWaiter.wait(for: [p], timeout: timeout) == .completed
    }

    func eventually(_ timeout: TimeInterval = 20, _ what: String, _ check: () -> Bool) {
        let end = Date().addingTimeInterval(timeout)
        while Date() < end {
            if check() { return }
            RunLoop.current.run(until: Date().addingTimeInterval(0.3))
        }
        XCTFail("timed out: \(what)")
    }

    // MARK: Mail and the Hub

    /// A subject no earlier run used.
    func unique(_ prefix: String) -> String {
        "\(prefix) \(UUID().uuidString.prefix(6))"
    }

    /// Delivers a message through devmail (it arrives over IMAP like real mail).
    @discardableResult
    func deliver(subject: String, from: String? = nil, to: String = "you@work.test", text: String = "Hello from the UI test.", html: String? = nil) -> [String: Any] {
        var body: [String: Any] = ["from": from ?? tester, "to": [to], "subject": subject, "text": text]
        if let html { body["html"] = html }
        return request(config.devmail + "/send", method: "POST", json: body, token: nil) ?? [:]
    }

    /// A Hub API call as the second test device.
    @discardableResult
    func hub(_ method: String, _ path: String, _ json: Any? = nil) -> [String: Any]? {
        request(config.hub + path, method: method, json: json, token: config.apiToken)
    }

    func hubList(_ path: String) -> [[String: Any]] {
        guard let url = URL(string: config.hub + path) else { return [] }
        var r = URLRequest(url: url)
        r.setValue("Bearer \(config.apiToken)", forHTTPHeaderField: "Authorization")
        guard let data = send(r) else { return [] }
        let any = try? JSONSerialization.jsonObject(with: data)
        if let list = any as? [[String: Any]] { return list }
        if let obj = any as? [String: Any] {
            for key in ["items", "drafts", "threads", "data"] { if let l = obj[key] as? [[String: Any]] { return l } }
        }
        return []
    }

    @discardableResult
    func request(_ address: String, method: String, json: Any?, token: String?) -> [String: Any]? {
        guard let url = URL(string: address) else { return nil }
        var r = URLRequest(url: url)
        r.httpMethod = method
        r.setValue("ios", forHTTPHeaderField: "X-MC-Client")
        if let token { r.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization") }
        if let json {
            r.setValue("application/json", forHTTPHeaderField: "Content-Type")
            r.httpBody = try? JSONSerialization.data(withJSONObject: json)
        }
        guard let data = send(r), !data.isEmpty else { return [:] }
        return (try? JSONSerialization.jsonObject(with: data)) as? [String: Any]
    }

    private func send(_ r: URLRequest) -> Data? {
        let done = DispatchSemaphore(value: 0)
        nonisolated(unsafe) var out: Data?
        URLSession.shared.dataTask(with: r) { data, response, error in
            if let error { print("UI test request \(r.url?.path ?? ""): \(error)") }
            if let h = response as? HTTPURLResponse, !(200..<300).contains(h.statusCode) {
                print("UI test request \(r.httpMethod ?? "") \(r.url?.path ?? ""): HTTP \(h.statusCode) \(String(decoding: data ?? Data(), as: UTF8.self))")
            }
            out = data
            done.signal()
        }.resume()
        _ = done.wait(timeout: .now() + 30)
        return out
    }

    // MARK: Screenshots

    /// Saves the front window as POSTERN_UI_SHOTS/v3-<name>.png and attaches it to the result.
    func shot(_ name: String, of element: XCUIElement? = nil) {
        let target = element ?? window
        let shot = target.screenshot()
        let a = XCTAttachment(screenshot: shot)
        a.name = name
        a.lifetime = .keepAlways
        add(a)
        if let dir = config.shots {
            try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
            try? shot.pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("v3-\(name).png"))
        }
    }
}
