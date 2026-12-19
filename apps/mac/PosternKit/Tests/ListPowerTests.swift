import Foundation
import Testing
@testable import PosternKit

private func row(_ id: String, subject: String = "s", from: String = "A <a@b.test>", date: String = "2026-12-04T09:30:00.000Z", size: Int? = nil,
                 pinned: Bool = false, flagged: Bool = false, color: Int? = nil, due: String? = nil, messageId: String? = nil) throws -> ThreadSummary {
    let parts = from.split(separator: "<")
    let name = parts.count > 1 ? parts[0].trimmingCharacters(in: .whitespaces) : ""
    let email = parts.count > 1 ? String(parts[1].dropLast()) : from
    var extra = ""
    if let size { extra += #","size":\#(size)"# }
    if let color { extra += #","flagColor":\#(color)"# }
    if let due { extra += #","flagDueAt":"\#(due)""# }
    if let messageId { extra += #","messageId":"\#(messageId)""# }
    let json = #"{"id":"\#(id)","subject":"\#(subject)","snippet":"","participants":[],"lastFrom":{"name":"\#(name)","email":"\#(email)"},"messageCount":1,"unreadCount":0,"lastMessageAt":"\#(date)","mailboxIds":["mbx_1"],"folderIds":[],"tagIds":[],"flagged":\#(flagged),"hasAttachments":false,"draftCount":0,"inInbox":true,"pinned":\#(pinned),"muted":false,"category":"people","isVip":false,"screened":false\#(extra)}"#
    return try APIJSON.decoder().decode(ThreadSummary.self, from: Data(json.utf8))
}

private var berlin: Calendar {
    var c = Calendar(identifier: .gregorian)
    c.timeZone = TimeZone(identifier: "Europe/Berlin")!
    c.firstWeekday = 2 // Monday, as in Germany
    return c
}

private func local(_ s: String, _ cal: Calendar = berlin) -> Date {
    var c = DateComponents()
    let p = s.split(whereSeparator: { "- :".contains($0) }).map { Int($0)! }
    c.year = p[0]; c.month = p[1]; c.day = p[2]; c.hour = p.count > 3 ? p[3] : 12; c.minute = p.count > 4 ? p[4] : 0
    return cal.date(from: c)!
}

@Suite("List power: models")
struct ListPowerModelTests {
    @Test func threadFieldsDecodeAndRowKey() throws {
        let t = try row("t1", size: 2048, flagged: true, color: 4, due: "2026-12-05T16:00:00.000Z", messageId: "m7")
        #expect(t.flagColor == 4)
        #expect(t.shownFlagColor == 4)
        #expect(t.flagDueAt == APIJSON.parseDate("2026-12-05T16:00:00.000Z"))
        #expect(t.size == 2048)
        #expect(t.messageId == "m7")
        #expect(t.rowKey == "m7")
        #expect(t.isMessageRow)
        let old = try row("t2")
        #expect(old.flagColor == nil && old.shownFlagColor == 0 && old.size == nil && old.messageId == nil)
        #expect(old.rowKey == "t2")
        // A colour out of range shows red.
        #expect(try row("t3", flagged: true, color: 9).shownFlagColor == 0)
    }

    @Test func mailWindowSettingsAreLenient() throws {
        let json = #"{"sortBy":"subject","sortOrder":"asc","dateGroups":false,"previewLines":7,"showAvatars":false,"swipeLeftLong":"trash","shortcuts":"outlook","snoozeTimes":{"morning":"07:30","weekend":"sun"}}"#
        let s = try JSONDecoder().decode(AccountSettings.self, from: Data(json.utf8))
        #expect(s.sortBy == .subject && s.sortOrder == .asc)
        #expect(!s.dateGroups && !s.showAvatars)
        #expect(s.previewLines == 3)
        #expect(s.shortcuts == "outlook")
        #expect(s.swipeLeftLong == "trash" && s.swipeRightLong == "same")
        #expect(s.snoozeTimes == SnoozeTimes(morning: "07:30", evening: "18:00", weekend: .sun, weekendTime: "09:00"))
        #expect(s.swipeAction(right: false, long: true) == "trash")
        #expect(s.swipeAction(right: true, long: true) == "read") // "same" = the short swipe
        // An older Hub, or values this build doesn't know: the defaults.
        let old = try JSONDecoder().decode(AccountSettings.self, from: Data(#"{"sortBy":"weird","sortOrder":3,"snoozeTimes":"x"}"#.utf8))
        #expect(old.sortBy == .date && old.sortOrder == .desc && old.dateGroups && old.previewLines == 2 && old.showAvatars)
        #expect(old.snoozeTimes == .defaults)
    }

    @Test func settingsWindowRoundTripsTheNewKeys() throws {
        let json = #"{"account":{"shortcuts":"outlook","swipeRightLong":"archive","sortBy":"size","previewLines":0,"snoozeTimes":{"evening":"19:00"}}}"#
        let doc = try JSONDecoder().decode(SettingsDocument.self, from: Data(json.utf8))
        #expect(doc.account.shortcuts == .outlook)
        #expect(doc.account.swipeRightLong == .archive && doc.account.swipeLeftLong == .same)
        #expect(doc.account.sortBy == .size && doc.account.previewLines == 0)
        #expect(doc.account.snoozeTimes.evening == "19:00" && doc.account.snoozeTimes.morning == "08:00")
        // A patch applied locally keeps them (the document is re-encoded on the way).
        let next = SettingsPatch.account(.sortOrder, .of(ListOrder.asc)).applied(to: doc)
        #expect(next.account.sortOrder == .asc && next.account.sortBy == .size && next.account.shortcuts == .outlook)
        let times = SettingsPatch.account(.snoozeTimes, .of(SnoozeTimes(morning: "06:45", evening: "20:00", weekend: .sun, weekendTime: "10:00"))).applied(to: doc)
        #expect(times.account.snoozeTimes.weekend == .sun && times.account.snoozeTimes.morning == "06:45")
    }

    @Test func listQueryOnlyWithTheCapability() throws {
        let base = ThreadQuery(view: "inbox", mailbox: "mbx_1")
        let power = base.withListPower(sort: .from, order: .asc, filters: [.vip, .unread], conversations: false, hasCapability: true)
        let items = Dictionary(uniqueKeysWithValues: power.queryItems.map { ($0.name, $0.value ?? "") })
        #expect(items["sort"] == "from" && items["order"] == "asc" && items["filter"] == "unread,vip" && items["unit"] == "message")
        // Date, newest first, conversations: nothing extra; and nothing at all for older Hubs.
        let plain = base.withListPower(sort: .date, order: .desc, filters: [], conversations: true, hasCapability: true)
        #expect(plain == base && plain.queryItems.map(\.name) == ["view", "mailbox"])
        #expect(base.withListPower(sort: .size, order: .asc, filters: [.flagged], conversations: false, hasCapability: false) == base)
        // Each combination is its own list.
        #expect(power != base.withListPower(sort: .from, order: .asc, filters: [.vip], conversations: false, hasCapability: true))
        // Snoozed and Follow-ups always list conversations.
        #expect(!ThreadQuery(view: "snoozed").withListPower(sort: .date, order: .desc, filters: [], conversations: false, hasCapability: true).messageRows)
        #expect(QuickFilter.caption([]) == nil)
        #expect(QuickFilter.parse("vip,nope,unread") == [.vip, .unread])
    }

    @Test func ordering() throws {
        let a = try row("a", subject: "Re: AW: banana", from: "Zoe <z@x.test>", date: "2026-12-04T09:00:00.000Z", size: 10)
        let b = try row("b", subject: "apple", from: "bob@x.test", date: "2026-12-03T09:00:00.000Z", size: 30)
        let c = try row("c", subject: "Fwd: cherry", from: "Carl <c@x.test>", date: "2026-12-05T09:00:00.000Z", size: 20, pinned: true)
        func order(_ sort: ListSort, _ o: ListOrder, view: String = "all") -> [ID] {
            [a, b, c].sorted { ListOrdering.before($0, $1, view: view, sort: sort, order: o) }.map(\.id)
        }
        #expect(ListOrdering.subjectKey(a) == "banana")
        #expect(ListOrdering.senderKey(b) == "bob@x.test")
        #expect(order(.date, .desc) == ["c", "a", "b"])
        #expect(order(.date, .asc) == ["b", "a", "c"])
        #expect(order(.subject, .asc) == ["b", "a", "c"])
        #expect(order(.from, .asc) == ["b", "c", "a"])
        #expect(order(.size, .desc) == ["b", "c", "a"])
        // Pinned stay on top of the Inbox in every order.
        #expect(order(.size, .asc, view: "inbox") == ["c", "a", "b"])
    }
}

@Suite("List power: commands")
struct ListPowerCommandTests {
    @Test func json() throws {
        let due = try #require(APIJSON.parseDate("2026-12-05T16:00:00.000Z"))
        #expect(MailCommand.flagWith(threadIds: ["t"], color: 3, due: .at(due)).json(id: "c") == [
            "id": .string("c"), "type": .string("thread.flag"), "threadIds": .array([.string("t")]), "flagged": .bool(true),
            "color": .number(3), "dueAt": .string("2026-12-05T16:00:00.000Z"),
        ])
        let clear = MailCommand.flagWith(threadIds: ["t"], color: nil, due: .clear).json(id: "c")
        #expect(clear["dueAt"] == .null && clear["color"] == nil)
        #expect(MailCommand.flagWith(threadIds: ["t"], color: 2, due: .keep).json(id: "c")["dueAt"] == nil)
        #expect(MailCommand.messageArchive(messageIds: ["m"]).json(id: "c")["type"] == .string("message.archive"))
        #expect(MailCommand.messageMoveToInbox(messageIds: ["m"]).json(id: "c")["type"] == .string("message.moveToInbox"))
        #expect(MailCommand.messageMove(messageIds: ["m"], folderId: "f").json(id: "c")["folderId"] == .string("f"))
        #expect(MailCommand.messageSpam(messageIds: ["m"], spam: true).json(id: "c")["spam"] == .bool(true))
        #expect(MailCommand.viewEmpty(view: "trash", mailbox: nil).json(id: "c") == ["id": .string("c"), "type": .string("view.empty"), "view": .string("trash")])
        #expect(MailCommand.viewEmpty(view: "spam", mailbox: "mbx_1").json(id: "c")["mailbox"] == .string("mbx_1"))
    }

    @Test func optimisticAndUndoKeepColourAndDueDate() throws {
        let f = FolderIndex([])
        let due = try #require(APIJSON.parseDate("2026-12-05T16:00:00.000Z"))
        let red = try row("r", flagged: true)
        let blue = try row("b", flagged: true, color: 4, due: "2026-12-05T16:00:00.000Z")
        let none = try row("n")
        let coloured = try #require(Optimistic.apply(.flagWith(threadIds: ["n"], color: 1, due: .keep), to: none, folders: f))
        #expect(coloured.flagged && coloured.flagColor == 1 && coloured.flagDueAt == nil)
        let cleared = try #require(Optimistic.apply(.flagWith(threadIds: ["b"], color: nil, due: .clear), to: blue, folders: f))
        #expect(cleared.flagColor == 4 && cleared.flagDueAt == nil) // dueAt null keeps the colour
        let unflagged = try #require(Optimistic.apply(.flag(threadIds: ["b"], flagged: false), to: blue, folders: f))
        #expect(!unflagged.flagged && unflagged.flagColor == nil && unflagged.flagDueAt == nil)

        let inv = try #require(Inverse.of(.flagWith(threadIds: ["r", "b", "n"], color: 2, due: .keep), before: [red, blue, none], folders: f))
        #expect(inv.contains(.flagWith(threadIds: ["r"], color: 0, due: .clear)))
        #expect(inv.contains(.flagWith(threadIds: ["b"], color: 4, due: .at(due))))
        #expect(inv.contains(.flag(threadIds: ["n"], flagged: false)))
        // Unflagging a blue flag with a due date brings both back.
        #expect(Inverse.of(.flag(threadIds: ["b", "r"], flagged: false), before: [red, blue], folders: f)
                == [.flag(threadIds: ["r"], flagged: true), .flagWith(threadIds: ["b"], color: 4, due: .at(due))])
        #expect(Inverse.of(.messageArchive(messageIds: ["m"]), before: [], folders: f) == [.messageMoveToInbox(messageIds: ["m"])])
        #expect(Inverse.of(.viewEmpty(view: "trash", mailbox: nil), before: [], folders: f) == nil)
    }
}

@Suite("List power: dates")
struct ListPowerDateTests {
    @Test func snoozePresetsUseTheUsersTimes() {
        var cal = berlin
        cal.firstWeekday = 1
        let times = SnoozeTimes(morning: "07:30", evening: "20:15", weekend: .sun, weekendTime: "10:00")
        // Wednesday 2 December 2026, 10:15.
        let p = TimePresets.snooze(now: local("2026-12-02 10:15"), times: times, calendar: cal)
        #expect(p.map(\.id) == ["laterToday", "thisEvening", "tomorrow", "thisWeekend", "nextWeek", "nextMonth"])
        #expect(p[1].date == local("2026-12-02 20:15"))
        #expect(p[2].date == local("2026-12-03 07:30"))
        #expect(p[3].date == local("2026-12-06 10:00")) // Sunday
        #expect(p[4].date == local("2026-12-07 07:30"))
        #expect(p[5].date == local("2027-01-02 07:30"))
        // On a Saturday, a Sunday weekend is tomorrow: no "This Weekend" then.
        #expect(!TimePresets.snooze(now: local("2026-12-05 09:00"), times: times, calendar: cal).contains { $0.id == "thisWeekend" })
        // Evening less than an hour away: no "This Evening".
        #expect(!TimePresets.snooze(now: local("2026-12-02 19:30"), times: times, calendar: cal).contains { $0.id == "thisEvening" })
        // Unreadable times fall back to the defaults.
        let odd = TimePresets.snooze(now: local("2026-12-02 10:15"), times: SnoozeTimes(morning: "25:00", evening: "x", weekend: .sat, weekendTime: ""), calendar: cal)
        #expect(odd.first { $0.id == "tomorrow" }?.date == local("2026-12-03 08:00"))
        #expect(odd.first { $0.id == "thisEvening" }?.date == local("2026-12-02 18:00"))
    }

    @Test func dateBuckets() {
        let cal = berlin // weeks start on Monday
        let de = Locale(identifier: "de_DE"), en = Locale(identifier: "en_US")
        // Thursday 17 December 2026, 15:00.
        let now = local("2026-12-17 15:00")
        func key(_ s: String) -> String { DateGroups.bucket(local(s), now: now, calendar: cal, locale: en).key }
        #expect(key("2026-12-17 08:00") == "today")
        #expect(key("2026-12-18 08:00") == "today") // the future counts as today
        #expect(key("2026-12-16 23:00") == "yesterday")
        #expect(key("2026-12-14 09:00") == "thisWeek") // Monday
        #expect(key("2026-12-13 09:00") == "lastWeek") // Sunday
        #expect(key("2026-12-07 09:00") == "lastWeek")
        #expect(key("2026-12-06 09:00") == "thisMonth")
        #expect(key("2026-12-01 09:00") == "thisMonth")
        #expect(key("2026-11-30 09:00") == "m:2026-11")
        #expect(key("2026-01-15 09:00") == "m:2026-1")
        #expect(key("2025-12-31 09:00") == "y:2025")
        #expect(DateGroups.bucket(local("2026-11-30 09:00"), now: now, calendar: cal, locale: en).label == "November")
        #expect(DateGroups.bucket(local("2026-11-30 09:00"), now: now, calendar: cal, locale: de).label == "November")
        #expect(DateGroups.bucket(local("2026-10-30 09:00"), now: now, calendar: cal, locale: de).label == "Oktober")
        // In January, last December still gets its own month (with the year).
        let jan = local("2027-01-20 10:00")
        #expect(DateGroups.bucket(local("2026-12-03 09:00"), now: jan, calendar: cal, locale: en).label == "December 2026")
        #expect(DateGroups.bucket(local("2024-06-03 09:00"), now: jan, calendar: cal, locale: en).label == "2024")
        // Headers go before the first row and wherever the bucket changes.
        let rows = ["2026-12-17 09:00", "2026-12-17 08:00", "2026-12-16 09:00", "2026-11-02 09:00", "2026-11-01 09:00"].map { local($0) }
        #expect(DateGroups.headers(rows, now: now, calendar: cal, locale: en).map(\.row) == [0, 2, 3])
        // In the US the week starts on Sunday: Sunday the 13th is this week.
        var us = cal
        us.firstWeekday = 1
        #expect(DateGroups.bucket(local("2026-12-13 09:00"), now: now, calendar: us, locale: en).key == "thisWeek")
        #expect(DateGroups.shown(enabled: true, sort: .date) && !DateGroups.shown(enabled: true, sort: .size) && !DateGroups.shown(enabled: false, sort: .date))
    }

    @Test func flagDuePresetsAndLabels() {
        let cal = berlin
        let en = Locale(identifier: "en_US")
        // Wednesday 16 December 2026, 10:00.
        let wed = FlagDue.presets(now: local("2026-12-16 10:00"), calendar: cal)
        #expect(wed.map(\.id) == ["today", "tomorrow", "thisWeek", "nextWeek"])
        #expect(wed.map(\.date) == [local("2026-12-16 17:00"), local("2026-12-17 17:00"), local("2026-12-18 17:00"), local("2026-12-25 17:00")])
        // Thursday evening: no today, and this week's Friday is tomorrow (only once).
        #expect(FlagDue.presets(now: local("2026-12-17 18:00"), calendar: cal).map(\.id) == ["tomorrow", "nextWeek"])
        // Saturday: this week is over.
        #expect(FlagDue.presets(now: local("2026-12-19 10:00"), calendar: cal).map(\.id) == ["today", "tomorrow", "nextWeek"])
        let now = local("2026-12-16 10:00")
        #expect(FlagDue.label(local("2026-12-16 17:00"), now: now, calendar: cal, locale: en) == "Due today")
        #expect(FlagDue.label(local("2026-12-17 17:00"), now: now, calendar: cal, locale: en) == "Due tomorrow")
        #expect(FlagDue.label(local("2026-12-15 17:00"), now: now, calendar: cal, locale: en) == "Due yesterday")
        #expect(FlagDue.label(local("2026-12-19 17:00"), now: now, calendar: cal, locale: en) == "Due Sat")
        #expect(FlagDue.label(local("2027-02-03 17:00"), now: now, calendar: cal, locale: en).hasPrefix("Due Feb"))
        #expect(FlagDue.overdue(local("2026-12-15 17:00"), now: now))
        #expect(FlagColors.hex(4) == "#007aff" && FlagColors.hex(nil) == "#ff3b30" && FlagColors.hex(12) == "#ff3b30")
    }
}

@Suite("List power: shortcuts")
struct ListPowerShortcutTests {
    @Test func outlookSet() {
        let gmail = SettingsShortcuts.bindings([:])
        let outlook = SettingsShortcuts.bindings([:], set: .outlook)
        #expect(gmail["thread.archive"] == "e" && gmail["thread.deleteForever"] == nil)
        #expect(outlook["thread.reply"] == "mod+r" && outlook["thread.forward"] == "mod+shift+f" && outlook["thread.star"] == "mod+shift+l")
        #expect(outlook["thread.trash"] == "backspace" && outlook["thread.deleteForever"] == "shift+backspace")
        #expect(outlook["thread.snooze"] == "") // no single letters besides E
        let all = SettingsShortcuts.allBindings([:], set: .outlook)
        #expect(all.contains { $0.id == "thread.trash" && $0.keys == "delete" })
        #expect(all.contains { $0.id == "nav.search" && $0.keys == "f3" })
        // The user's own keys apply on top of either set.
        #expect(SettingsShortcuts.bindings(["thread.reply": "shift+r"], set: .outlook)["thread.reply"] == "shift+r")
        // Digits are the tag keys, except with shortcuts off.
        #expect(SettingsShortcuts.conflict(for: "thread.pin", keys: "3", custom: [:]) == "fixed.tags")
        #expect(SettingsShortcuts.conflict(for: "thread.pin", keys: "3", custom: [:], set: .off) == nil)
        #expect(SettingsShortcuts.conflict(for: "thread.pin", keys: "mod+t", custom: [:], set: .outlook) == "thread.read")
        #expect(SettingsShortcuts.tagIndex("1") == 0 && SettingsShortcuts.tagIndex("9") == 8 && SettingsShortcuts.tagIndex("0") == nil)
        #expect(SettingsShortcuts.KeySet(setting: "outlook") == .outlook && SettingsShortcuts.KeySet(setting: "?") == .gmail)
    }
}

@Suite("List power: demo")
@MainActor
struct ListPowerDemoTests {
    private func demo() throws -> DemoHub {
        let url = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("../../../ios/Resources/demo.json").standardized
        return try #require(DemoHub(snapshot: Data(contentsOf: url)))
    }

    @Test func sortFilterAndMessageRows() async throws {
        let store = MailStore(api: try demo().client(), listens: false)
        try await store.load()
        #expect(store.hub?.has("listPower") == true)
        let api = store.api
        func q(_ view: String, _ sort: ListSort = .date, _ order: ListOrder = .desc, filters: Set<QuickFilter> = [], conversations: Bool = true) -> ThreadQuery {
            ThreadQuery(view: view).withListPower(sort: sort, order: order, filters: filters, conversations: conversations, hasCapability: true)
        }
        let all = try await api.threads(q("all")).threads
        #expect(all.count > 5)
        #expect(all.allSatisfy { $0.size != nil })
        let bySubject = try await api.threads(q("all", .subject, .asc)).threads
        #expect(bySubject.map { ListOrdering.subjectKey($0) } == bySubject.map { ListOrdering.subjectKey($0) }.sorted())
        let oldest = try await api.threads(q("all", .date, .asc)).threads
        #expect(oldest.map(\.id) == all.map(\.id).reversed())
        let bySize = try await api.threads(q("all", .size)).threads
        #expect(zip(bySize, bySize.dropFirst()).allSatisfy { ($0.size ?? 0) >= ($1.size ?? 0) })

        let unread = try await api.threads(q("inbox", filters: [.unread])).threads
        #expect(!unread.isEmpty && unread.allSatisfy(\.isUnread))
        let flaggedUnread = try await api.threads(q("all", filters: [.unread, .flagged])).threads
        #expect(flaggedUnread.allSatisfy { $0.isUnread && $0.flagged })
        let toMe = try await api.threads(q("all", filters: [.tome])).threads
        #expect(!toMe.isEmpty && toMe.count <= all.count)
        // Some flags have colours, one a due date.
        #expect(all.contains { $0.flagColor == 1 && $0.flagDueAt != nil })

        let messages = try await api.threads(q("all", conversations: false)).threads
        #expect(messages.allSatisfy { $0.messageId != nil })
        #expect(messages.count >= all.count)
        #expect(Set(messages.map(\.rowKey)).count == messages.count)
        store.stop()
    }

    @Test func flagsMessageCommandsAndEmpty() async throws {
        let store = MailStore(api: try demo().client(), listens: false)
        try await store.load()
        let api = store.api
        let first = try #require(try await api.threads(ThreadQuery(view: "inbox")).threads.first { !$0.pinned })
        let due = Date().addingTimeInterval(86_400)
        try await store.run([.flagWith(threadIds: [first.id], color: 3, due: .at(due))])
        var now = try await api.thread(first.id).thread
        #expect(now.flagged && now.flagColor == 3 && now.flagDueAt != nil)
        try await store.run([.flagWith(threadIds: [first.id], color: nil, due: .clear)])
        now = try await api.thread(first.id).thread
        #expect(now.flagColor == 3 && now.flagDueAt == nil)
        try await store.run([.flag(threadIds: [first.id], flagged: false)])
        now = try await api.thread(first.id).thread
        #expect(!now.flagged && now.flagColor == nil)

        // Archive one message of the conversation: it leaves the Inbox's message list.
        let inboxRows = ThreadQuery(view: "inbox").withListPower(sort: .date, order: .desc, filters: [], conversations: false, hasCapability: true)
        let message = try #require(try await api.threads(inboxRows).threads.first)
        let mid = try #require(message.messageId)
        try await store.run([.messageArchive(messageIds: [mid])])
        #expect(!(try await api.threads(inboxRows).threads.contains { $0.rowKey == mid }))
        try await store.run([.messageMoveToInbox(messageIds: [mid])])
        #expect(try await api.threads(inboxRows).threads.contains { $0.rowKey == mid })

        // Empty Trash: everything there is gone, and the answer says how many.
        try await store.run([.trash(threadIds: [first.id])])
        let inTrash = try await api.threads(ThreadQuery(view: "trash")).threads.count
        #expect(inTrash > 0)
        let result = try await api.run([.viewEmpty(view: "trash", mailbox: nil)])
        #expect(result.results.first?.data?["count"]?.intValue == inTrash)
        #expect(try await api.threads(ThreadQuery(view: "trash")).threads.isEmpty)
        store.stop()
    }
}
