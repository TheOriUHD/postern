import Foundation
import Testing
@testable import PosternKit

// Replies from a Hub moved from MailClient with the installer (deploy/install.sh), before and
// after it updated itself.

private func status(_ json: String) throws -> HubUpdateStatus {
    try APIJSON.decoder().decode(HubUpdateStatus.self, from: Data(json.utf8))
}

private func never(_: Date) -> String { "later" }

@Test func upToDate() throws {
    let st = try status(#"{"current":"0.9.6","channel":"stable","auto":true,"method":"systemd","canInstall":true,"latest":{"version":"0.9.6","date":"2026-12-18T17:06:53Z","notes":"https://github.com/TheOriUHD/postern/releases/tag/v0.9.6"},"available":false,"checkedAt":"2026-12-18T17:24:05Z","state":"idle"}"#)
    #expect(st.latest?.date != nil && st.checkedAt != nil && st.busy.isEmpty)
    let v = HubUpdateView(st, future: never)
    #expect(v.text == "Up to date." && v.tone == .ok && v.showAuto && !v.canUpdateNow && v.howTo == nil && !v.poll)
}

@Test func availableAndInstalling() throws {
    var st = try status(#"{"current":"0.9.5","channel":"stable","auto":false,"method":"systemd","canInstall":true,"latest":{"version":"0.9.6"},"available":true,"state":"idle"}"#)
    var v = HubUpdateView(st, future: never)
    #expect(v.text == "Version 0.9.6 is available. Install it with Update now." && v.canUpdateNow)
    st.state = "waiting"
    st.busy = ["send", "backup"]
    v = HubUpdateView(st, future: never)
    #expect(v.poll && !v.canUpdateNow && v.detail == "Waiting while a message is being sent and a backup is being written.")
}

@Test func oldInstallIsToldToRunTheInstaller() throws {
    let st = try status(#"{"current":"0.9.2","channel":"stable","auto":true,"method":"manual","canInstall":false,"howTo":"Run the installer once on the Hub's machine.","latest":{"version":"0.9.6"},"available":true,"state":"idle"}"#)
    let v = HubUpdateView(st, future: never)
    #expect(v.text == "Version 0.9.6 is available. Update your Hub as described below.")
    #expect(v.howTo == "Run the installer once on the Hub's machine." && !v.showAuto && !v.canUpdateNow)
}

@Test func failedUpdateSaysWhenItRetries() throws {
    let st = try status(#"{"current":"0.9.5","channel":"stable","auto":true,"method":"systemd","canInstall":true,"latest":{"version":"0.9.6"},"available":true,"state":"failed","error":"The new Hub didn't start.","failedVersion":"0.9.6","retryAt":"2026-12-18T17:26:02Z"}"#)
    let v = HubUpdateView(st, future: { _ in "in 5 minutes" })
    #expect(v.tone == .error && v.text == "Updating to version 0.9.6 didn't work.")
    #expect(v.detail == "The new Hub didn't start. Trying again in 5 minutes.")
}
