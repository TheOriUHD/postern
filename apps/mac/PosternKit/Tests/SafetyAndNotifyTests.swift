import Foundation
import Testing
@testable import PosternKit

private func decode<T: Decodable>(_ type: T.Type, _ json: String) throws -> T {
    try APIJSON.decoder().decode(T.self, from: Data(json.utf8))
}

@Suite("Link tracking")
struct LinkCleanerTests {
    @Test func removesTrackingParametersAndKeepsTheRest() {
        #expect(LinkCleaner.clean("https://shop.test/p?id=7&utm_source=news&utm_Medium=mail&ref=a#top") == "https://shop.test/p?id=7&ref=a#top")
        #expect(LinkCleaner.clean("https://x.test/?fbclid=abc") == "https://x.test/")
        #expect(LinkCleaner.clean("http://x.test/a?GCLID=1&b=2&mc_eid=3&_hsenc=4&__hstc=5") == "http://x.test/a?b=2")
        #expect(LinkCleaner.clean("https://x.test/a?b=2&ml_subscriber_hash=9&trk_sid=1#frag?utm_source=x") == "https://x.test/a?b=2#frag?utm_source=x")
    }

    @Test func leavesOtherLinksAlone() {
        let plain = "https://x.test/a?b=2&c=%20d#e"
        #expect(LinkCleaner.clean(plain) == plain)
        #expect(LinkCleaner.clean("mailto:a@b.test?utm_source=x") == "mailto:a@b.test?utm_source=x")
        #expect(LinkCleaner.clean("ftp://x.test/?utm_source=x") == "ftp://x.test/?utm_source=x")
        #expect(LinkCleaner.clean("https://x.test/utm_source") == "https://x.test/utm_source")
        // Encoded names are still recognised.
        #expect(LinkCleaner.clean("https://x.test/?utm%5Fsource=a&k=v") == "https://x.test/?k=v")
        #expect(LinkCleaner.clean(URL(string: "https://x.test/?utm_campaign=z")!) == URL(string: "https://x.test/")!)
    }
}

@Suite("Recipient checks")
struct RecipientChecksTests {
    private func people(_ n: Int, _ domain: String) -> [Address] { (0..<n).map { Address(email: "p\($0)@\(domain)") } }

    @Test func externalRecipientsAreOutsideTheIdentitysSite() {
        let r = RecipientChecks(.init(to: [Address(email: "kim@mail.example.com"), Address(email: "lee@partner.test")],
                                      cc: [Address(email: "sam@gmail.com")], from: "me@example.com"))
        #expect(r.organisation == "example.com")
        #expect(r.externalCount == 2)
        #expect(r.isExternal("LEE@partner.test"))
        #expect(!r.isExternal("kim@mail.example.com"))
        #expect(r.externalLine != nil)
        #expect(r.hints.count == 1)
    }

    @Test func publicMailServicesAndTheSwitchTurnItOff() {
        let free = RecipientChecks(.init(to: [Address(email: "lee@partner.test")], from: "me@gmx.de"))
        #expect(free.organisation == nil)
        #expect(free.externalCount == 0)
        let off = RecipientChecks(.init(to: [Address(email: "lee@partner.test")], from: "me@example.com", warnExternal: false))
        #expect(off.externalCount == 0)
        #expect(off.hints.isEmpty)
    }

    @Test func replyAllToManyAndBcc() {
        let many = RecipientChecks(.init(to: people(6, "example.com"), cc: people(4, "other.test"), from: "me@example.com",
                                         isReplyAll: true, originalVisible: [Address(email: "me@example.com")]))
        #expect(many.replyAllCount == 10)
        #expect(!many.wasBcc)
        let fewer = RecipientChecks(.init(to: people(9, "example.com"), from: "me@example.com", isReplyAll: true))
        #expect(fewer.replyAllCount == nil)
        let notReplyAll = RecipientChecks(.init(to: people(12, "example.com"), from: "me@example.com"))
        #expect(notReplyAll.replyAllCount == nil)
        let bcc = RecipientChecks(.init(to: people(2, "example.com"), from: "me@example.com", isReplyAll: true,
                                        originalVisible: people(2, "example.com"), ownAddresses: ["me@example.com", "me@home.test"]))
        #expect(bcc.wasBcc)
        #expect(bcc.hints.contains(RecipientChecks.bccLine))
    }

    @Test func suggestsBccForManyVisibleOutsiders() {
        let colleagues = RecipientChecks(.init(to: people(20, "example.com"), from: "me@example.com"))
        #expect(!colleagues.suggestBcc)
        let outsiders = RecipientChecks(.init(to: people(10, "a.test"), cc: people(6, "b.test"), from: "me@example.com"))
        #expect(outsiders.suggestBcc)
        let hidden = RecipientChecks(.init(to: people(2, "a.test"), bcc: people(20, "b.test"), from: "me@example.com"))
        #expect(!hidden.suggestBcc)
        let freemail = RecipientChecks(.init(to: people(16, "gmail.com"), from: "me@gmail.com"))
        #expect(freemail.suggestBcc)
    }

    @Test func countsEachAddressOnce() {
        let r = RecipientChecks(.init(to: [Address(email: "a@x.test"), Address(email: "A@x.test")], cc: [Address(email: "a@x.test")], bcc: [Address(email: "b@x.test")], from: "me@example.com"))
        #expect(r.toCount == 1)
        #expect(r.ccCount == 0)
        #expect(r.bccCount == 1)
        #expect(r.total == 2)
        #expect(r.confirmSummary.contains("2"))
    }
}

@Suite("Trust and notification fields")
struct TrustAndNotifyDecodingTests {
    @Test func brandTrackersAndNewWarnings() throws {
        let m = try decode(Message.self, #"{"id":"m1","threadId":"t1","mailboxId":"mbx","from":{"email":"a@bank.test"},"subject":"s","date":"2026-12-04T09:30:00.000Z","messageIdHeader":"x","bodyState":"available","warnings":[{"kind":"impersonation","message":"Not Kim"},{"kind":"something_new","message":"Careful"},{"kind":"first_time_sender","message":"First"}],"brand":{"logo":"/api/v1/proxy/bimi?d=bank.test&sig=1","verified":true}}"#)
        #expect(m.brand?.verified == true)
        #expect(m.brand?.url(base: URL(string: "https://hub.test")!)?.absoluteString == "https://hub.test/api/v1/proxy/bimi?d=bank.test&sig=1")
        #expect(m.dangerWarnings.map(\.kind) == ["impersonation", "something_new"])
        let old = try decode(Message.self, #"{"id":"m1","threadId":"t1","mailboxId":"mbx","subject":"s","messageIdHeader":"x"}"#)
        #expect(old.brand == nil)

        let b = try decode(MessageBody.self, #"{"messageId":"m1","remoteContent":"blocked","trackersBlocked":3,"trackers":["Mailchimp","HubSpot"],"linksCleaned":2}"#)
        #expect(b.trackers == ["Mailchimp", "HubSpot"])
        #expect(b.linksCleaned == 2)
        let plain = try decode(MessageBody.self, #"{"messageId":"m1","remoteContent":"none","trackersBlocked":0}"#)
        #expect(plain.trackers.isEmpty && plain.linksCleaned == 0)
    }

    @Test func trackerLine() {
        #expect(TrackerText.line(blocked: 0, names: []) == nil)
        #expect(TrackerText.line(blocked: 2, names: [])?.contains("2") == true)
        #expect(TrackerText.line(blocked: 3, names: ["Mailchimp", "HubSpot"])?.contains("Mailchimp, HubSpot") == true)
        #expect(TrackerText.line(blocked: 0, names: [], linksCleaned: 2) != nil)
    }

    @Test func settingsAndMailboxes() throws {
        let doc = try decode(SettingsDocument.self, #"{"account":{"notifyMode":"people","stripLinkTracking":false,"confirmBeforeSend":true,"phishingReportAddress":"abuse@x.test"},"device":{"imagesThroughHub":true}}"#)
        #expect(doc.account.notifyMode == .people)
        #expect(!doc.account.stripLinkTracking)
        #expect(!doc.account.warnExternalRecipients)
        #expect(doc.account.confirmBeforeSend)
        #expect(doc.account.phishingReportAddress == "abuse@x.test")
        #expect(doc.device.imagesThroughHub)
        let defaults = try decode(SettingsDocument.self, "{}")
        #expect(defaults.account.stripLinkTracking && !defaults.account.confirmBeforeSend && !defaults.device.imagesThroughHub)
        let patched = SettingsPatch.account(.confirmBeforeSend, .bool(false)).applied(to: doc)
        #expect(!patched.account.confirmBeforeSend)
        #expect(patched.account.phishingReportAddress == "abuse@x.test")

        let mb = try decode(AccountsMailbox.self, ##"{"id":"mbx","email":"a@b.test","displayName":"A","provider":"imap","providerLabel":"IMAP","color":"#000","status":"live","notify":"people","sound":"bell","sortOrder":0}"##)
        #expect(mb.notify == .people)
        #expect(mb.sound == .bell)
        #expect(mb.sound.fileName == "bell.wav")
        let odd = try decode(AccountsMailbox.self, ##"{"id":"mbx","email":"a@b.test","displayName":"A","provider":"imap","providerLabel":"IMAP","color":"#000","status":"live","sound":"trumpet","sortOrder":0}"##)
        #expect(odd.sound == .default)

        let f = try decode(Folder.self, #"{"id":"f","mailboxId":"mbx","name":"Receipts","path":"Receipts","role":"custom","notify":true}"#)
        #expect(f.notify && f.offersNotifyToggle)
        let inbox = try decode(Folder.self, #"{"id":"i","mailboxId":"mbx","name":"Inbox","path":"INBOX","role":"inbox"}"#)
        #expect(!inbox.notify && !inbox.offersNotifyToggle)
    }

    @Test func notificationSoundsAndIdentifiers() throws {
        let n = try decode(MailNotification.self, #"{"id":"n1","kind":"mail","threadId":"t1","messageId":"m9","title":"Kim","body":"Hi","sound":"chime"}"#)
        #expect(n.soundFile == "chime.wav")
        #expect(n.notificationIdentifier == "msg-m9")
        let summary = try decode(MailNotification.self, #"{"id":"n2","kind":"mail","title":"12 more new messages","body":"","count":12}"#)
        #expect(summary.notificationIdentifier == NotificationSound.summaryIdentifier)
        #expect(summary.soundFile == "default")
        #expect(NotificationSound.file(for: "none") == nil)
        #expect(NotificationSound.file(for: "bell.wav") == "bell.wav")
        #expect(NotificationSound.file(for: "trumpet") == "default")
    }
}

@Suite("Notify and phishing commands")
struct NotifyAndPhishingCommandTests {
    private func summary(_ id: String, notify: Bool = false) throws -> ThreadSummary {
        try decode(ThreadSummary.self, #"{"id":"\#(id)","subject":"s","snippet":"","participants":[],"lastFrom":{"email":"a@b.test"},"messageCount":1,"unreadCount":0,"lastMessageAt":"2026-12-04T09:30:00.000Z","mailboxIds":["mbx_1"],"folderIds":["inb"],"flagged":false,"hasAttachments":false,"draftCount":0,"inInbox":true,"pinned":false,"muted":false,"notifyReplies":\#(notify),"category":"people","isVip":false,"screened":false}"#)
    }

    private func folders() throws -> FolderIndex {
        FolderIndex(try ["inbox", "spam"].map { role in
            try decode(Folder.self, #"{"id":"\#(role)","mailboxId":"mbx_1","name":"\#(role)","path":"\#(role)","role":"\#(role)"}"#)
        })
    }

    @Test func notifyReplies() throws {
        let a = try summary("a"), b = try summary("b", notify: true)
        #expect(a.notifyReplies == false && b.notifyReplies)
        let cmd = MailCommand.notifyReplies(threadIds: ["a", "b"], notifyReplies: true)
        #expect(cmd.json(id: "c")["type"] == .string("thread.notifyReplies"))
        #expect(cmd.json(id: "c")["notifyReplies"] == .bool(true))
        #expect(Optimistic.apply(cmd, to: a, folders: try folders())?.notifyReplies == true)
        #expect(Inverse.of(cmd, before: [a, b], folders: try folders()) == [.notifyReplies(threadIds: ["a"], notifyReplies: false)])
        #expect(!cmd.removesFromInbox)
    }

    @Test func reportPhishingMovesToSpam() throws {
        let a = try summary("a")
        let cmd = MailCommand.reportPhishing(threadIds: ["a"])
        #expect(cmd.json(id: "c") == ["id": .string("c"), "type": .string("thread.reportPhishing"), "threadIds": .array([.string("a")])])
        let after = try #require(Optimistic.apply(cmd, to: a, folders: try folders()))
        #expect(!after.inInbox && after.folderIds == ["spam"])
        #expect(cmd.removesFromInbox)
        #expect(Inverse.of(cmd, before: [a], folders: try folders()) == [.spam(threadIds: ["a"], spam: false)])
    }
}
