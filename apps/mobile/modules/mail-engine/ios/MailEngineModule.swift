import ExpoModulesCore
import Foundation
#if canImport(Engine)
import Engine
#endif

/// Runs the Go mail engine (gomobile package `postern/hub/engine`, see
/// docs/dev/DIRECT-MODE.md §9) inside the app process.
///
/// The Go calls block (Start waits until the local server is ready), so they run
/// on the module's own queue: Expo's default AsyncFunction queue is serial and
/// shared by every module, and a slow engine start must not stall SecureStore or
/// SQLite calls behind it.
public final class MailEngineModule: Module {
  private let queue = DispatchQueue(label: "app.postern.mail-engine", qos: .userInitiated)

  #if canImport(Engine)
  private static let linked = true
  #else
  private static let linked = false
  #endif

  public func definition() -> ModuleDefinition {
    Name("MailEngine")

    /// False when this build was made without Engine.xcframework.
    Constant("available") { MailEngineModule.linked }

    /// Absolute path under which per-Hub engine data dirs live (Documents/engine).
    Constant("dataRoot") { MailEngineModule.dataRoot.path }

    /// config: JSON {"hubUrl","hubToken","dataDir","deviceName"}; dataDir may be a
    /// file:// URL. Resolves with the engine's JSON {"url","token"}.
    AsyncFunction("start") { (configJSON: String, promise: Promise) in
      #if canImport(Engine)
      let config: String
      do {
        config = try MailEngineModule.prepare(configJSON)
      } catch {
        promise.reject(Exception(name: "EngineConfigException", description: error.localizedDescription, code: "ERR_ENGINE_CONFIG"))
        return
      }
      queue.async {
        var error: NSError?
        let result = EngineStart(config, &error)
        if let error {
          promise.reject(Exception(name: "EngineStartException", description: error.localizedDescription, code: "ERR_ENGINE_START"))
          return
        }
        promise.resolve(result)
      }
      #else
      promise.reject(MailEngineModule.unavailable())
      #endif
    }

    AsyncFunction("stop") { (promise: Promise) in
      #if canImport(Engine)
      queue.async {
        EngineStop()
        promise.resolve(nil)
      }
      #else
      promise.resolve(nil)
      #endif
    }

    /// Deletes an engine data dir (call stop() first). Only paths inside dataRoot.
    AsyncFunction("removeData") { (path: String, promise: Promise) in
      queue.async {
        let target = MailEngineModule.fileURL(path).standardizedFileURL
        let root = MailEngineModule.dataRoot.standardizedFileURL
        guard target.path == root.path || target.path.hasPrefix(root.path + "/") else {
          promise.reject(Exception(name: "EngineDataException", description: "refusing to delete \(target.path): not inside \(root.path)", code: "ERR_ENGINE_DATA"))
          return
        }
        do {
          if FileManager.default.fileExists(atPath: target.path) {
            try FileManager.default.removeItem(at: target)
          }
          promise.resolve(nil)
        } catch {
          promise.reject(Exception(name: "EngineDataException", description: error.localizedDescription, code: "ERR_ENGINE_DATA"))
        }
      }
    }

    /// JSON {"running": bool, "error"?: string, ...}. Synchronous and cheap.
    Function("status") { () -> String in
      #if canImport(Engine)
      return EngineStatus()
      #else
      return #"{"running":false,"error":"engine not available on this build"}"#
      #endif
    }
  }

  private static let dataRoot: URL = FileManager.default
    .urls(for: .documentDirectory, in: .userDomainMask)[0]
    .appendingPathComponent("engine", isDirectory: true)

  private static func fileURL(_ raw: String) -> URL {
    raw.hasPrefix("file://") ? (URL(string: raw) ?? URL(fileURLWithPath: raw)) : URL(fileURLWithPath: raw)
  }

  private static func unavailable() -> Exception {
    Exception(name: "EngineUnavailableException", description: "engine not available on this build", code: "ERR_ENGINE_UNAVAILABLE")
  }

  /// Turns a file:// dataDir into a plain path, creates it and keeps it out of
  /// iCloud/iTunes backups (it holds the device's sealed mailbox credentials and
  /// its mail cache; both are re-fetched from the Hub after a restore).
  private static func prepare(_ configJSON: String) throws -> String {
    guard
      let data = configJSON.data(using: .utf8),
      var config = try JSONSerialization.jsonObject(with: data) as? [String: Any]
    else {
      throw NSError(domain: "MailEngine", code: 1, userInfo: [NSLocalizedDescriptionKey: "config must be a JSON object"])
    }
    guard let raw = config["dataDir"] as? String, !raw.isEmpty else {
      throw NSError(domain: "MailEngine", code: 2, userInfo: [NSLocalizedDescriptionKey: "config.dataDir is required"])
    }
    var url = fileURL(raw)
    try FileManager.default.createDirectory(at: url, withIntermediateDirectories: true)
    var values = URLResourceValues()
    values.isExcludedFromBackup = true
    try? url.setResourceValues(values)
    config["dataDir"] = url.path
    let out = try JSONSerialization.data(withJSONObject: config)
    return String(decoding: out, as: UTF8.self)
  }
}
