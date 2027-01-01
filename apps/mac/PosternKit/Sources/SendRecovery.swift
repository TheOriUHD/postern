import Foundation

/// The answer to a send can get lost on the way back. The Hub then has the message in its
/// outbox while the composer still shows it, and a save must never make a second draft of it
/// without the person knowing (hub/internal/mail/compose/drafts.go, "already_sending").
public enum SendRecovery {
    /// Asked before a message that may already be out goes a second time.
    public static var sendAgainQuestion: String { String(localized: "It may already have been delivered. Send it again?") }

    /// A send that failed and is tried again: why, and when. Nil for everything else.
    public static func notSentYet(_ item: OutboxItem) -> String? {
        guard item.status == .scheduled, let error = item.error else { return nil }
        return String(localized: "Not sent yet: \(error) Trying again \(item.sendAt.formatted(date: .abbreviated, time: .shortened)).")
    }

    /// The draft's place in the outbox, if it has one.
    public static func item(in items: [OutboxItem], draftId: ID) -> OutboxItem? {
        items.first { $0.draftId == draftId && $0.status != .canceled }
    }

    /// The same message: what was handed over and what is on screen, whatever version each
    /// was based on.
    public static func sameMessage(_ a: DraftInput, _ b: DraftInput) -> Bool {
        var a = a, b = b
        a.id = nil
        b.id = nil
        a.baseUpdatedAt = nil
        b.baseUpdatedAt = nil
        return a == b
    }

    /// The outbox has exactly what is on screen: said as the composer closes.
    public static func notice(_ item: OutboxItem) -> String {
        if item.status == .sent { return String(localized: "This message was already sent.") }
        if item.status == .scheduled, !item.isUndoWindow { return String(localized: "This message is scheduled to be sent.") }
        return String(localized: "This message is being sent.")
    }

    /// The text changed after it was handed over: it stays as a new message, saying why.
    public static func earlierVersion(_ item: OutboxItem) -> String {
        if item.status == .sent { return String(localized: "An earlier version of this message has already been sent. Your latest changes are not in it.") }
        if item.status == .scheduled, !item.isUndoWindow { return String(localized: "An earlier version of this message is scheduled to be sent. Your latest changes are not in it.") }
        return String(localized: "An earlier version of this message is already being sent. Your latest changes are not in it.")
    }
}

extension APIError {
    /// 409: the draft being saved is in the outbox.
    public var isAlreadySending: Bool {
        if case .server(_, "already_sending", _) = self { true } else { false }
    }
}
