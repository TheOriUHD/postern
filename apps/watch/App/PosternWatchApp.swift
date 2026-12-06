import SwiftUI
import UserNotifications
import WatchKit

@main
struct PosternWatchApp: App {
    @WKApplicationDelegateAdaptor(AppDelegate.self) private var delegate

    var body: some Scene {
        WindowGroup {
            RootView()
        }
    }
}

/// Launch, background refresh and notification actions.
@MainActor
final class AppDelegate: NSObject, WKApplicationDelegate, UNUserNotificationCenterDelegate {
    /// The iPhone app's notification category and actions (apps/mobile/src/lib/push.ts): the same
    /// identifiers, so an action the system hands to the watch is understood here.
    nonisolated static let mailCategory = "mail"
    nonisolated static let archiveAction = "archive"
    nonisolated static let markReadAction = "markRead"

    func applicationDidFinishLaunching() {
        let center = UNUserNotificationCenter.current()
        center.delegate = self
        center.setNotificationCategories([
            UNNotificationCategory(identifier: Self.mailCategory, actions: [
                UNNotificationAction(identifier: Self.archiveAction, title: String(localized: "Archive"), options: []),
                UNNotificationAction(identifier: Self.markReadAction, title: String(localized: "Mark as Read"), options: []),
            ], intentIdentifiers: [], options: []),
        ])
        AppModel.shared.start()
        AppModel.scheduleBackgroundRefresh()
    }

    func applicationDidBecomeActive() {
        // Coming back to the app: show what is new without a pull.
        if AppModel.shared.phase == .ready { Task { await AppModel.shared.refresh() } }
    }

    func handle(_ backgroundTasks: Set<WKRefreshBackgroundTask>) {
        for task in backgroundTasks {
            switch task {
            case let refresh as WKApplicationRefreshBackgroundTask:
                Task { @MainActor in
                    await AppModel.shared.backgroundRefresh()
                    AppModel.scheduleBackgroundRefresh()
                    refresh.setTaskCompletedWithSnapshot(false)
                }
            case let wc as WKWatchConnectivityRefreshBackgroundTask:
                // Give WatchConnectivity a moment to deliver the hand-over that woke the app.
                AppModel.shared.start()
                Task { @MainActor in
                    try? await Task.sleep(for: .seconds(5))
                    wc.setTaskCompletedWithSnapshot(false)
                }
            case let snapshot as WKSnapshotRefreshBackgroundTask:
                snapshot.setTaskCompleted(restoredDefaultState: true, estimatedSnapshotExpiration: .distantFuture, userInfo: nil)
            default:
                task.setTaskCompletedWithSnapshot(false)
            }
        }
    }

    nonisolated func userNotificationCenter(_ center: UNUserNotificationCenter, willPresent notification: UNNotification) async -> UNNotificationPresentationOptions {
        [.banner, .list, .sound]
    }

    nonisolated func userNotificationCenter(_ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse) async {
        let action = response.actionIdentifier
        let threadId = Self.field("threadId", in: response.notification.request.content.userInfo)
        if action == Self.archiveAction || action == Self.markReadAction {
            await AppModel.shared.notificationAction(action, threadId: threadId)
        } else if action == UNNotificationDefaultActionIdentifier {
            // A tap on the notification itself: open its conversation, whatever was open before.
            await AppModel.shared.openFromNotification(threadId: threadId)
        }
    }

    /// The relay puts mail keys at the top level or under "body" (see notificationField in push.ts).
    nonisolated static func field(_ key: String, in info: [AnyHashable: Any]) -> String? {
        if let v = info[key] as? String, !v.isEmpty { return v }
        if let body = info["body"] as? [String: Any], let v = body[key] as? String, !v.isEmpty { return v }
        return nil
    }
}
