import Foundation

/// Handoff of the open conversation to the iPhone ("Open on iPhone"). The phone's watch-link
/// module turns it into postern://thread/lookup?messageIdHeader=…&threadId=…, which finds the
/// conversation on the phone even when the phone keeps its own thread ids (direct mode).
enum Handoff {
    static let conversationType = "app.postern.conversation"

    @MainActor static func configure(_ activity: NSUserActivity, thread: ThreadSummary?, newest: Message?) {
        activity.title = thread.map { MailFormat.subject($0.subject) }
        var info: [String: String] = [:]
        if let thread { info["threadId"] = thread.id }
        if let header = newest?.messageIdHeader, !header.isEmpty { info["messageIdHeader"] = header }
        if let hub = AppModel.shared.credentials?.hubURL { info["hubUrl"] = hub }
        activity.addUserInfoEntries(from: info)
        activity.isEligibleForHandoff = true
        activity.isEligibleForSearch = false
    }
}
