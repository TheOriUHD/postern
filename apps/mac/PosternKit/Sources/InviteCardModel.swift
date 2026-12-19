import Foundation
import Observation

/// The state behind an invitation card, the same on Mac and iOS: answer (with a note, or
/// without telling the organizer), propose a new time, conflicts (the Hub's view of the
/// mailbox's calendar, or this device's calendar), Add to Calendar and Remove from calendar.
@MainActor
@Observable
public final class InviteCardModel {
    public let messageId: ID
    public private(set) var invite: CalendarInvite
    /// Typed under the buttons; sent with the answer as a note to the organizer.
    public var note = ""
    public var noteShown = false
    /// false: record the answer without telling the organizer.
    public var sendResponse = true
    public var proposing = false
    public var proposeStart: Date
    public var proposeEnd: Date
    public private(set) var conflicts: InviteConflicts?
    /// The conflicts come from this device's calendar (the Hub has none for this mailbox).
    public private(set) var conflictsAreLocal = false
    public private(set) var busy = false
    public private(set) var error: String?
    /// The answer given here (shown until the conversation reloads with it).
    public private(set) var answered: String?
    public private(set) var inLocalCalendar = false
    public private(set) var removed = false

    private let api: APIClient
    private let run: @MainActor ([MailCommand]) async throws -> CommandBatchResult
    private let calendar = InviteCalendar.shared

    public init(messageId: ID, invite: CalendarInvite, api: APIClient, run: @escaping @MainActor ([MailCommand]) async throws -> CommandBatchResult) {
        self.messageId = messageId
        self.invite = invite
        self.api = api
        self.run = run
        let r = invite.proposalRange
        proposeStart = r.start
        proposeEnd = r.end
    }

    public var status: String? { answered ?? invite.myStatus }
    public var canAnswer: Bool { invite.canRespond && !invite.isCanceled }
    public var proposalValid: Bool { proposeEnd > proposeStart }

    /// "Repeats: Every week" / "One occurrence" / nil.
    public var repeatText: String? {
        if invite.recurrenceId != nil { return String(localized: "One occurrence") }
        if invite.recurring { return InviteWords.repeats(invite.rrule) }
        return nil
    }

    /// Loads conflicts from the Hub; falls back to this device's calendar when the Hub can't
    /// read one and calendar access was already granted.
    public func loadConflicts() async {
        guard !invite.isCanceled else { return }
        inLocalCalendar = calendar.existingEvent(invite) != nil
        var hub: InviteConflicts?
        do { hub = try await api.inviteConflicts(messageId: messageId) } catch { hub = nil }
        if let hub, hub.isConnected {
            conflicts = hub
            conflictsAreLocal = false
            canConnectHub = false
            return
        }
        if let local = calendar.conflicts(invite) {
            conflicts = InviteConflicts(calendar: "connected", conflicts: local.conflicts, dayEvents: local.dayEvents,
                                        error: nil)
            conflictsAreLocal = true
            // Keep "Connect calendar" on offer for Google / Outlook mailboxes.
            canConnectHub = hub?.canConnect == true
            return
        }
        conflicts = hub
        canConnectHub = hub?.canConnect == true
    }

    /// The Hub could read the mailbox's calendar after "Connect calendar".
    public private(set) var canConnectHub = false

    /// Answers; returns the toast text.
    public func respond(_ answer: String) async -> String? {
        guard !busy else { return nil }
        busy = true
        error = nil
        defer { busy = false }
        do {
            let note = self.note.trimmingCharacters(in: .whitespacesAndNewlines)
            let batch = try await run([.inviteRespond(messageId: messageId, response: answer, comment: note.isEmpty ? nil : note,
                                                      sendResponse: sendResponse ? nil : false)])
            answered = answer
            self.note = ""
            noteShown = false
            return InviteWords.toast(answer: answer, result: InviteActionResult.from(batch), sent: sendResponse)
        } catch {
            self.error = String(localized: "Your answer wasn't sent: \(error.localizedDescription)")
            return nil
        }
    }

    /// Proposes the picked time (answers Maybe); returns the toast text.
    public func propose() async -> String? {
        guard !busy, proposalValid else { return nil }
        busy = true
        error = nil
        defer { busy = false }
        do {
            let note = self.note.trimmingCharacters(in: .whitespacesAndNewlines)
            let batch = try await run([.invitePropose(messageId: messageId, start: proposeStart, end: proposeEnd, comment: note.isEmpty ? nil : note)])
            answered = "tentative"
            proposing = false
            self.note = ""
            return InviteWords.proposedToast(InviteActionResult.from(batch))
        } catch {
            self.error = String(localized: "The new time wasn't proposed: \(error.localizedDescription)")
            return nil
        }
    }

    /// A cancelled invite: removes the event from the provider calendar and from this device's
    /// calendar when it is there.
    public func removeEvent() async -> String? {
        guard !busy else { return nil }
        busy = true
        error = nil
        defer { busy = false }
        var result: InviteActionResult?
        var hubError: Error?
        do { result = InviteActionResult.from(try await run([.inviteRemoveEvent(messageId: messageId)])) } catch { hubError = error }
        let local = (try? calendar.remove(invite)) ?? false
        if let hubError, !local {
            self.error = String(localized: "It wasn't removed: \(hubError.localizedDescription)")
            return nil
        }
        removed = true
        inLocalCalendar = false
        return InviteWords.removedToast(result, local: local)
    }

    /// Adds the event to this device's calendar (asks for access the first time).
    public func addToCalendar() async -> String? {
        error = nil
        do {
            let added = try await calendar.add(invite)
            inLocalCalendar = true
            if conflicts == nil || conflictsAreLocal { await loadConflicts() }
            return added ? String(localized: "Added to your calendar") : String(localized: "It's already in your calendar")
        } catch {
            self.error = error.localizedDescription
            return nil
        }
    }
}

extension Message {
    /// Attachments shown under the message: the invite's own .ics stays hidden next to its card.
    public var visibleAttachments: [Attachment] {
        guard invite != nil else { return fileAttachments }
        return fileAttachments.filter { !CalendarInvite.isCalendarFile($0) }
    }
}
