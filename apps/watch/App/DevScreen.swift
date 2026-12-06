import Foundation

/// DEBUG only: open a given screen at launch, for simulator screenshots without tapping
/// (apps/watch/scripts/screenshots.sh). POSTERN_DEV_SCREEN is one of
///   inbox · conversation:<n> · actions:<n> · reply:<n> · snooze:<n> · search:<words> · setup
/// where <n> is the row in the Inbox (0 = first). POSTERN_DEV_OFFLINE=1 makes every Hub request
/// fail as if there were no network (shows the cached Inbox and the offline states).
enum DevScreen: Equatable {
    case inbox
    case conversation(Int)
    case actions(Int)
    case reply(Int)
    case snooze(Int)
    case search(String)
    case setup

    static let current: DevScreen? = {
        #if DEBUG
        guard let raw = ProcessInfo.processInfo.environment["POSTERN_DEV_SCREEN"], !raw.isEmpty else { return nil }
        let parts = raw.split(separator: ":", maxSplits: 1).map(String.init)
        let n = parts.count > 1 ? Int(parts[1]) ?? 0 : 0
        switch parts[0] {
        case "conversation": return .conversation(n)
        case "actions": return .actions(n)
        case "reply": return .reply(n)
        case "snooze": return .snooze(n)
        case "search": return .search(parts.count > 1 ? parts[1] : "")
        case "setup": return .setup
        default: return .inbox
        }
        #else
        return nil
        #endif
    }()

    /// POSTERN_DEV_SCROLL=end: a conversation opens scrolled to its end (the action buttons).
    static var scrollToEnd: Bool {
        #if DEBUG
        ProcessInfo.processInfo.environment["POSTERN_DEV_SCROLL"] == "end"
        #else
        false
        #endif
    }

    static var offline: Bool {
        #if DEBUG
        ProcessInfo.processInfo.environment["POSTERN_DEV_OFFLINE"] == "1"
        #else
        false
        #endif
    }

    /// The Inbox row a screen starts from.
    var row: Int? {
        switch self {
        case .conversation(let n), .actions(let n), .reply(let n), .snooze(let n): n
        default: nil
        }
    }
}
