package expo.modules.devicekeys

import android.content.Context
import android.util.Log
import org.json.JSONObject
import java.net.HttpURLConnection
import java.net.URL
import java.security.GeneralSecurityException

/**
 * Unlocks a locked Hub with the account key K, without the app's JavaScript (a "wake" push with
 * reason "unlock") and for the app when mail comes straight from the Hub: GET
 * /api/v1/account/encryption, open `wrappedDek` with K (zakeys.Open, AAD "dek:<userId>") and POST
 * the data key to /api/v1/account/unlock — what the mail engine does (clientmode/unlock.go).
 * When the in-app engine runs it is given K as well, so it notices at once.
 */
internal object HubUnlock {
  private const val TAG = "PosternDeviceKeys"
  private const val TIMEOUT_MS = 8_000

  enum class Result(val code: String) {
    UNLOCKED("unlocked"),
    NOT_LOCKED("notLocked"),
    NO_KEY("noKey"),
    NO_CONFIG("noConfig"),
    WRONG_KEY("wrongKey"),
    FAILED("failed"),
  }

  fun run(ctx: Context): Result {
    val cfg = DeviceKeyStore.unlockConfig(ctx) ?: return Result.NO_CONFIG
    val k = DeviceKeyStore.accountKey(ctx) ?: return Result.NO_KEY
    val result = try {
      unlock(cfg, k)
    } catch (e: Exception) {
      Log.w(TAG, "unlock failed: ${e.javaClass.simpleName}")
      Result.FAILED
    }
    // The in-app engine (if it runs) unlocks with K too, and clears its "locked" state.
    EngineBridge.setAccountKey(DeviceKeyStore.b64(k))
    if (result == Result.UNLOCKED || result == Result.NOT_LOCKED) PosternMessagingService.cancelUnlockNotification(ctx)
    return result
  }

  private fun unlock(cfg: DeviceKeyStore.UnlockConfig, k: ByteArray): Result {
    val enc = request(cfg, "GET", "/api/v1/account/encryption", null)
      ?: return Result.FAILED
    if (!enc.optBoolean("enabled") || !enc.optBoolean("locked")) return Result.NOT_LOCKED
    val wrapped = enc.optString("wrappedDek").takeIf { it.isNotEmpty() } ?: return Result.FAILED
    val dek = try {
      SealedBox.unwrap(k, DeviceKeyStore.unb64(wrapped), "dek:" + cfg.userId)
    } catch (_: GeneralSecurityException) {
      // The password was changed on another device: this K is old.
      return Result.WRONG_KEY
    }
    request(cfg, "POST", "/api/v1/account/unlock", JSONObject().put("key", DeviceKeyStore.b64(dek)))
    return Result.UNLOCKED
  }

  /** JSON request to the Hub with the device token; throws on a non-2xx answer. */
  private fun request(cfg: DeviceKeyStore.UnlockConfig, method: String, path: String, body: JSONObject?): JSONObject? {
    val conn = URL(cfg.hubUrl + path).openConnection() as HttpURLConnection
    try {
      conn.requestMethod = method
      conn.connectTimeout = TIMEOUT_MS
      conn.readTimeout = TIMEOUT_MS
      conn.instanceFollowRedirects = false
      conn.setRequestProperty("Authorization", "Bearer ${cfg.token}")
      conn.setRequestProperty("X-MC-Client", "android")
      conn.setRequestProperty("Accept", "application/json")
      for ((name, value) in cfg.edgeHeaders) conn.setRequestProperty(name, value)
      if (body != null) {
        conn.doOutput = true
        conn.setRequestProperty("Content-Type", "application/json")
        conn.outputStream.use { it.write(body.toString().toByteArray(Charsets.UTF_8)) }
      }
      val status = conn.responseCode
      if (status !in 200..299) throw IllegalStateException("HTTP $status")
      if (status == 204) return null
      val text = conn.inputStream.use { it.readBytes().toString(Charsets.UTF_8) }
      return if (text.isBlank()) null else JSONObject(text)
    } finally {
      conn.disconnect()
    }
  }
}

/** The gomobile engine (Java class engine.Engine), when this build has it. */
internal object EngineBridge {
  private val cls: Class<*>? by lazy {
    try {
      Class.forName("engine.Engine")
    } catch (_: Throwable) {
      null
    }
  }

  fun running(): Boolean = try {
    val s = cls?.getMethod("status")?.invoke(null) as? String
    s != null && JSONObject(s).optBoolean("running")
  } catch (_: Throwable) {
    false
  }

  /** Gives a running engine the account key; false when there is none (or it is too old). */
  fun setAccountKey(b64: String): Boolean {
    if (!running()) return false
    return try {
      cls?.getMethod("setAccountKey", String::class.java)?.invoke(null, b64) as? Boolean ?: false
    } catch (_: Throwable) {
      false
    }
  }
}
