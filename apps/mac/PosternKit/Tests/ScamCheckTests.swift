import Foundation
import Testing
@testable import PosternKit

private func thread(_ extra: String = "") throws -> ThreadSummary {
    try APIJSON.decoder().decode(ThreadSummary.self, from: Data(#"{"id":"t1","subject":"s"\#(extra)}"#.utf8))
}

private func message(_ extra: String = "") throws -> Message {
    try APIJSON.decoder().decode(Message.self, from: Data(#"{"id":"m1","threadId":"t1"\#(extra)}"#.utf8))
}

@Suite("Fake-mail warnings")
struct ScamCheckTests {
    @Test func missingFieldsDecode() throws {
        let t = try thread()
        #expect(t.risk == nil)
        let m = try message()
        #expect(m.risk == nil && m.senderDomain == nil && m.aiCheck == nil && !m.markedSafe && m.riskReasons.isEmpty)
        // A level or verdict this build doesn't know never breaks the list, and isn't "legit".
        #expect(try thread(#","risk":"odd""#).risk == nil)
        let a = try message(#","aiCheck":{"verdict":"odd","score":140,"reason":"r"}"#).aiCheck
        #expect(a?.verdict == .suspicious && a?.score == 100)
    }

    @Test func reasonsOrder() throws {
        let m = try message(#","risk":"dangerous","warnings":[{"kind":"first_time_sender","message":"first"},{"kind":"brand_impersonation","message":"brand"}],"aiCheck":{"verdict":"dangerous","score":96,"reason":"why","checkedAt":"2026-01-01T00:00:00Z"}"#)
        #expect(m.risk == .dangerous)
        #expect(m.riskReasons == ["brand", "first", "AI check: 96 of 100 – why"])
        let only = try message(#","warnings":[{"kind":"first_time_sender","message":"first"}],"aiCheck":{"verdict":"legit","score":3,"reason":"ok"}"#)
        #expect(only.riskReasons.isEmpty)
        #expect(only.aiCheck?.quietLine == "AI check: nothing suspicious (3 of 100)")
    }

    @Test func safeMessagesShowNoBoxes() throws {
        let warning = #","warnings":[{"kind":"suspicious_link","message":"link"}]"#
        #expect(try message(warning).plainWarnings.count == 1)
        #expect(try message(warning + #","markedSafe":true"#).plainWarnings.isEmpty)
        #expect(try message(warning + #","risk":"suspicious""#).plainWarnings.isEmpty)
    }

    @Test func emphasis() {
        let e = AddressEmphasis(email: "service@dhl.paket-status.x7kqz2.top", senderDomain: "x7kqz2.top")
        #expect(e?.prefix == "service@dhl.paket-status." && e?.domain == "x7kqz2.top")
        #expect(AddressEmphasis(email: "a@evil-bank.com", senderDomain: "bank.com") == nil)
        #expect(AddressEmphasis(email: "a@b.com", senderDomain: nil) == nil)
        #expect(AddressEmphasis(email: "a@b.com", senderDomain: "other.com") == nil)
    }

    @Test func markSafeAndUndo() throws {
        let t = try thread(#","risk":"dangerous""#)
        let command = MailCommand.markSafe(threadIds: ["t1"], safe: true)
        let json = command.json(id: "c")
        #expect(json["type"] == .string("thread.markSafe") && json["safe"] == .bool(true))
        #expect(Optimistic.apply(command, to: t, folders: FolderIndex([]))?.risk == nil)
        #expect(Inverse.of(command, before: [t], folders: FolderIndex([])) == [.markSafe(threadIds: ["t1"], safe: false)])
        #expect(Inverse.of(command, before: [try thread()], folders: FolderIndex([])) == [])
    }
}

@Suite("Sent view recipients")
struct SentToTests {
    @Test func recipientsReplacePeople() throws {
        let base = #","participants":[{"email":"me@x.test"},{"name":"Bo","email":"bo@x.test"}]"#
        let old = try thread(base)
        #expect(old.sentTo == nil && old.listed(in: "sent").participants.count == 2)
        #expect(old.recipientNames(own: ["me@x.test"]) == ["Bo"])
        let new = try thread(base + #","sentTo":[{"name":"Cy","email":"cy@x.test"},{"email":"me@x.test"}]"#)
        #expect(new.listed(in: "inbox").participants.count == 2 && new.listed(in: "inbox").participants == new.participants)
        #expect(new.listed(in: "sent").recipientNames(own: ["me@x.test"]) == ["Cy", "me"])
        // Message rows too.
        let row = try thread(base + #","messageId":"m1","sentTo":[{"name":"Cy","email":"cy@x.test"}]"#)
        #expect(row.listed(in: "sent").participants.map(\.email) == ["cy@x.test"])
    }
}

@Suite("Column layout")
struct ColumnLayoutTests {
    @Test func settingsRoundTrip() throws {
        let empty = try APIJSON.decoder().decode(AccountSettings.self, from: Data("{}".utf8))
        #expect(empty.listLayout == .rows && empty.listColumns == ListColumn.standard && empty.aiScreening == .off && empty.readingPane == "right")
        let set = try APIJSON.decoder().decode(AccountSettings.self, from: Data(#"{"listLayout":"columns","listColumns":["date","from","nonsense","size","date"],"aiScreening":"spam"}"#.utf8))
        #expect(set.listLayout == .columns && set.listColumns == [.date, .from, .subject, .size] && set.aiScreening == .spam)
        let full = try JSONDecoder().decode(SettingsAccount.self, from: Data(#"{"listLayout":"columns","listColumns":["subject","date"],"aiScreening":"rate"}"#.utf8))
        #expect(full.listLayout == .columns && full.listColumns == [.subject, .date] && full.aiScreening == .rate)
        let back = try JSONDecoder().decode(SettingsAccount.self, from: JSONEncoder().encode(full))
        #expect(back == full)
        let patch = SettingsPatch(account: ["listColumns": ColumnLayout.value([.subject, .date])])
        #expect(String(decoding: try JSONEncoder().encode(patch), as: UTF8.self).contains(#"["subject","date"]"#))
    }

    @Test func widthsAndToggling() {
        let all = ListColumn.standard
        #expect(ColumnLayout.shown(all, width: 800) == all)
        #expect(ColumnLayout.shown(all, width: 650) == [.flag, .attachment, .from, .subject, .tags, .date])
        #expect(ColumnLayout.shown(all, width: 500) == [.flag, .attachment, .from, .subject, .date])
        #expect(!ColumnLayout.usesTable(.columns, width: 370) && ColumnLayout.usesTable(.columns, width: 380))
        // Narrow, the marks stand behind the subject; the list stays a table.
        #expect(ColumnLayout.shown(ListColumn.standard, width: 380) == [.from, .subject, .date])
        #expect(ColumnLayout.besideSubject(ListColumn.standard, width: 380) == [.flag, .attachment])
        #expect(ColumnLayout.besideSubject(ListColumn.standard, width: 480).isEmpty)
        #expect(!ColumnLayout.usesTable(.rows, width: 900))
        #expect(ColumnLayout.toggled(.subject, in: all) == all)
        #expect(ColumnLayout.toggled(.tags, in: all) == [.flag, .attachment, .from, .subject, .date, .mailbox])
        #expect(ColumnLayout.toggled(.tags, in: [.from, .subject, .date]) == [.from, .subject, .tags, .date])
        #expect(ColumnLayout.toggled(.size, in: all) == all + [.size])
        // Dragged while Tags was left out for width: it stays where it was.
        #expect(ColumnLayout.reordered([.date, .from, .subject], in: [.from, .subject, .tags, .date]) == [.date, .from, .tags, .subject])
    }
}

@Suite("AI provider")
struct AIProviderTests {
    @Test func openAIPreset() {
        #expect(AIProviderChoice(provider: "openai-compatible", baseUrl: "https://api.openai.com") == .openai)
        #expect(AIProviderChoice(provider: "openai-compatible", baseUrl: "https://api.openai.com/v1/") == .openai)
        #expect(AIProviderChoice(provider: "openai-compatible", baseUrl: "http://ollama.local:11434/v1") == .compatible)
        #expect(AIProviderChoice(provider: "anthropic", baseUrl: nil) == .anthropic)
        #expect(AIProviderChoice.openai.provider == "openai-compatible")
        #expect(AIProviderChoice.openai.baseUrl(typed: "x") == "https://api.openai.com")
        #expect(AIProviderChoice.compatible.field(from: "https://api.openai.com") == "")
        #expect(AIProviderChoice.anthropic.baseUrl(typed: "x") == nil)
    }

    @Test func ready() throws {
        func config(_ s: String) throws -> Bool { try JSONDecoder().decode(SettingsAIConfig.self, from: Data(s.utf8)).ready }
        #expect(try !config(#"{"provider":"anthropic","hasKey":false}"#))
        #expect(try config(#"{"provider":"anthropic","hasKey":true}"#))
        #expect(try config(#"{"provider":"openai-compatible","baseUrl":"http://x","hasKey":false}"#))
    }
}

@Suite("Fake-mail warnings: demo")
@MainActor
struct ScamDemoTests {
    @Test func markSafeUndoAndCheck() async throws {
        let url = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("../../../ios/Resources/demo.json").standardized
        let demo = try #require(DemoHub(snapshot: Data(contentsOf: url)))
        let store = MailStore(api: demo.client(), listens: false)
        try await store.load()
        #expect(store.has("scamCheck") && store.has("aiScreening") && store.has("listColumns"))
        let d = try await store.api.thread("thr_demo_scam1")
        store.remember([d.thread])
        #expect(d.thread.risk == .dangerous && d.messages.first?.senderDomain == "x7kqz2.top" && d.messages.first?.aiCheck?.verdict == .dangerous)

        let command = MailCommand.markSafe(threadIds: ["thr_demo_scam1"], safe: true)
        let inverse = try #require(store.inverse(for: [command]))
        store.applyOptimistic([command])
        #expect(store.cachedThread("thr_demo_scam1")?.risk == nil)
        try await store.run([command])
        var now = try await store.api.thread("thr_demo_scam1")
        #expect(now.thread.risk == nil && now.messages.first?.risk == nil && now.messages.first?.markedSafe == true)

        store.applyOptimistic(inverse)
        #expect(store.cachedThread("thr_demo_scam1")?.risk == .dangerous)
        try await store.run(inverse)
        now = try await store.api.thread("thr_demo_scam1")
        #expect(now.thread.risk == .dangerous && now.messages.first?.risk == .dangerous && now.messages.first?.markedSafe == false)

        let check = try await store.api.aiCheck(messageId: "msg_demo_scam3")
        #expect(check.verdict == .legit)

        #expect(try await !store.api.aiConfig().ready)
        let saved = try await store.api.setAIConfig(provider: "openai-compatible", model: nil, baseUrl: AIProviderChoice.openAIBase, apiKey: "test-key")
        #expect(saved.ready && AIProviderChoice(provider: saved.provider, baseUrl: saved.baseUrl) == .openai)
        store.stop()
    }
}
