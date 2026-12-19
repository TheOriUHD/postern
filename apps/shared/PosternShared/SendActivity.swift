#if os(iOS) && canImport(ActivityKit)
import ActivityKit
import Foundation

/// The Live Activity while a message waits to go: the undo-send countdown or a send-later time.
/// Started by the app after Send; shown by the widget extension.
public struct SendActivityAttributes: ActivityAttributes {
    public struct ContentState: Codable, Hashable, Sendable {
        public enum Phase: String, Codable, Sendable { case waiting, sent, canceled }
        public var sendAt: Date
        public var phase: Phase

        public init(sendAt: Date, phase: Phase) {
            self.sendAt = sendAt
            self.phase = phase
        }
    }

    /// The Hub's outbox item.
    public var outboxId: String
    public var subject: String
    public var recipients: String
    /// The undo window (seconds) rather than a later time the user picked.
    public var undoWindow: Bool

    public init(outboxId: String, subject: String, recipients: String, undoWindow: Bool) {
        self.outboxId = outboxId
        self.subject = subject
        self.recipients = recipients
        self.undoWindow = undoWindow
    }
}
#endif
