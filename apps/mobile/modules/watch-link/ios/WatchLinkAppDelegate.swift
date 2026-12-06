import ExpoModulesCore
import UIKit

/// Starts WatchConnectivity at launch (a watch can wake the phone in the background, before any
/// JS runs) and opens conversations handed off from the watch ("Open on iPhone").
public final class WatchLinkAppDelegate: ExpoAppDelegateSubscriber {
  /// Set by the watch app (apps/watch/App/Handoff.swift).
  static let conversationActivity = "app.postern.conversation"

  public func application(_ application: UIApplication, didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]? = nil) -> Bool {
    WatchLinkHub.shared.activate()
    return true
  }

  public func application(_ application: UIApplication, willContinueUserActivityWithType userActivityType: String) -> Bool {
    userActivityType == Self.conversationActivity
  }

  public func application(
    _ application: UIApplication,
    continue userActivity: NSUserActivity,
    restorationHandler: @escaping ([UIUserActivityRestoring]?) -> Void
  ) -> Bool {
    guard userActivity.activityType == Self.conversationActivity, let url = Self.link(for: userActivity.userInfo ?? [:]) else {
      return false
    }
    // The app's own link, so it takes the same way as a notification tap: thread ids differ between
    // the Hub and this phone's own mail copy, and /thread/lookup finds the conversation either way.
    DispatchQueue.main.async { UIApplication.shared.open(url) }
    restorationHandler(nil)
    return true
  }

  static func link(for info: [AnyHashable: Any]) -> URL? {
    let header = info["messageIdHeader"] as? String
    let thread = info["threadId"] as? String
    guard (header?.isEmpty == false) || (thread?.isEmpty == false) else { return nil }
    var c = URLComponents()
    c.scheme = "postern"
    c.host = "thread"
    c.path = "/lookup"
    var q: [URLQueryItem] = []
    if let header, !header.isEmpty { q.append(URLQueryItem(name: "messageIdHeader", value: header)) }
    if let thread, !thread.isEmpty { q.append(URLQueryItem(name: "threadId", value: thread)) }
    c.queryItems = q
    return c.url
  }
}
