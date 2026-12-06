import ExpoModulesCore
import Foundation

/// JS face of `WatchLinkHub` (apps/mobile/modules/watch-link/index.ts, used by src/lib/watch.ts).
public final class WatchLinkModule: Module {
  public func definition() -> ModuleDefinition {
    Name("WatchLink")

    Events("onSetupRequest")

    OnStartObserving { [weak self] in
      WatchLinkHub.shared.activate()
      WatchLinkHub.shared.onSetupRequest = { request in
        self?.sendEvent("onSetupRequest", request.mapValues { Optional($0) })
      }
    }

    OnStopObserving {
      WatchLinkHub.shared.onSetupRequest = nil
    }

    /// {supported, activated, paired, appInstalled, reachable}
    Function("status") { () -> [String: Any] in
      WatchLinkHub.shared.activate()
      return WatchLinkHub.shared.status()
    }

    /// The Hub the phone is signed in to; relayed watch requests may only go there. "" turns it off.
    Function("setRelayOrigin") { (origin: String) in
      WatchLinkHub.shared.relayOrigin = origin.isEmpty ? nil : origin
    }

    /// payload: JSON of the setup.credentials fields (hubUrl, token, edgeHeaders, deviceId, setupId,
    /// userName, userEmail, hubName). Resolves "delivered", "queued" or "unavailable".
    AsyncFunction("sendCredentials") { (json: String, promise: Promise) in
      guard var message = Self.object(json) else {
        promise.reject(Exception(name: "WatchLinkPayload", description: "Bad credentials payload", code: "ERR_WATCH_PAYLOAD"))
        return
      }
      message["kind"] = "setup.credentials"
      message["v"] = WatchLinkHub.version
      WatchLinkHub.shared.send(message) { promise.resolve($0) }
    }

    AsyncFunction("sendSignOut") { (deviceId: String, promise: Promise) in
      var message: [String: Any] = ["kind": "setup.signOut", "v": WatchLinkHub.version]
      if !deviceId.isEmpty { message["deviceId"] = deviceId }
      WatchLinkHub.shared.send(message) { promise.resolve($0) }
    }

    /// state: JSON {signedIn, hubName?, watchDeviceId?}; kept by the system for the watch's next start.
    Function("updatePhoneState") { (json: String) in
      guard var context = Self.object(json) else { return }
      context["kind"] = "phone.state"
      context["v"] = WatchLinkHub.version
      try? WatchLinkHub.shared.updateContext(context)
    }
  }

  /// A JSON object as a property-list dictionary (WatchConnectivity takes only those): nulls dropped.
  private static func object(_ json: String) -> [String: Any]? {
    guard let data = json.data(using: .utf8),
          let any = try? JSONSerialization.jsonObject(with: data),
          let dict = any as? [String: Any]
    else { return nil }
    return dict.filter { !($0.value is NSNull) }
  }
}
