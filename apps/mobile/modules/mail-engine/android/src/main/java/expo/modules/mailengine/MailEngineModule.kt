package expo.modules.mailengine

import android.net.Uri
import expo.modules.kotlin.Promise
import expo.modules.kotlin.exception.CodedException
import expo.modules.kotlin.modules.Module
import expo.modules.kotlin.modules.ModuleDefinition
import org.json.JSONObject
import java.io.File
import java.lang.reflect.InvocationTargetException
import java.lang.reflect.Method
import java.util.concurrent.Executors

internal class EngineUnavailableException :
  CodedException("ERR_ENGINE_UNAVAILABLE", "engine not available on this build", null)

internal class EngineStartException(message: String?, cause: Throwable?) :
  CodedException("ERR_ENGINE_START", message ?: "engine failed to start", cause)

/**
 * Runs the Go mail engine (gomobile package postern/hub/engine, Java class
 * `engine.Engine`, see docs/dev/DIRECT-MODE.md §9) inside the app process.
 * The AAR is optional: the class is looked up reflectively so the app builds
 * and runs (in "through your Hub" mode) without it.
 */
class MailEngineModule : Module() {
  // Engine calls block (start waits for the local server); keep them off the
  // shared module queue.
  private val executor = Executors.newSingleThreadExecutor { r -> Thread(r, "mail-engine").apply { isDaemon = true } }

  private class Binding(val start: Method, val stop: Method, val status: Method, val setAccountKey: Method?)

  private val binding: Binding? by lazy {
    try {
      val cls = Class.forName("engine.Engine")
      Binding(
        cls.getMethod("start", String::class.java),
        cls.getMethod("stop"),
        cls.getMethod("status"),
        // Zero-access (engines from phase 2 on): absent in an older AAR.
        try {
          cls.getMethod("setAccountKey", String::class.java)
        } catch (_: NoSuchMethodException) {
          null
        },
      )
    } catch (_: Throwable) {
      null // ClassNotFoundException / UnsatisfiedLinkError: no engine in this build
    }
  }

  override fun definition() = ModuleDefinition {
    Name("MailEngine")

    Constant("available") { binding != null }

    // noBackupFilesDir: the engine holds sealed mailbox credentials and a mail
    // cache; neither belongs in Android Auto Backup.
    Constant("dataRoot") { dataRoot().path }

    AsyncFunction("start") { configJSON: String, promise: Promise ->
      val b = binding ?: return@AsyncFunction promise.reject(EngineUnavailableException())
      executor.execute {
        try {
          val result = b.start.invoke(null, prepare(configJSON)) as String
          promise.resolve(result)
        } catch (e: InvocationTargetException) {
          promise.reject(EngineStartException(e.targetException?.message, e.targetException))
        } catch (e: Throwable) {
          promise.reject(EngineStartException(e.message, e))
        }
      }
    }

    AsyncFunction("stop") { promise: Promise ->
      val b = binding ?: return@AsyncFunction promise.resolve(null)
      executor.execute {
        try {
          b.stop.invoke(null)
        } catch (_: Throwable) {
        }
        promise.resolve(null)
      }
    }

    AsyncFunction("removeData") { path: String, promise: Promise ->
      executor.execute {
        try {
          val root = dataRoot().canonicalFile
          val target = File(toPath(path)).canonicalFile
          if (target != root && !target.path.startsWith(root.path + File.separator)) {
            promise.reject(CodedException("ERR_ENGINE_DATA", "refusing to delete ${target.path}: not inside ${root.path}", null))
            return@execute
          }
          target.deleteRecursively()
          promise.resolve(null)
        } catch (e: Throwable) {
          promise.reject(CodedException("ERR_ENGINE_DATA", e.message ?: "delete failed", e))
        }
      }
    }

    // Zero-access: hands the running engine the account key (base64; "" forgets it). False for
    // an invalid key, or when this engine can't take one.
    AsyncFunction("setAccountKey") { key: String, promise: Promise ->
      val m = binding?.setAccountKey ?: return@AsyncFunction promise.resolve(false)
      executor.execute {
        try {
          promise.resolve(m.invoke(null, key) as? Boolean ?: false)
        } catch (_: Throwable) {
          promise.resolve(false)
        }
      }
    }

    Function("status") {
      val b = binding ?: return@Function """{"running":false,"error":"engine not available on this build"}"""
      try {
        b.status.invoke(null) as String
      } catch (e: Throwable) {
        JSONObject().put("running", false).put("error", e.message ?: "status failed").toString()
      }
    }
  }

  private fun dataRoot(): File {
    val ctx = appContext.reactContext ?: throw IllegalStateException("React context lost")
    return File(ctx.noBackupFilesDir, "engine")
  }

  private fun toPath(raw: String): String =
    if (raw.startsWith("file://")) Uri.parse(raw).path ?: raw.removePrefix("file://") else raw

  /** file:// dataDir → plain path; creates the directory. */
  private fun prepare(configJSON: String): String {
    val config = JSONObject(configJSON)
    val raw = config.optString("dataDir")
    require(raw.isNotEmpty()) { "config.dataDir is required" }
    val path = toPath(raw)
    File(path).mkdirs()
    config.put("dataDir", path)
    return config.toString()
  }
}
