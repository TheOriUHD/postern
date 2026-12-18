package expo.modules.devicekeys

import android.content.Context
import expo.modules.kotlin.Promise
import expo.modules.kotlin.exception.CodedException
import expo.modules.kotlin.modules.Module
import expo.modules.kotlin.modules.ModuleDefinition
import java.util.concurrent.Executors

internal class DeviceKeyException(message: String, cause: Throwable? = null) :
  CodedException("ERR_DEVICE_KEY", message, cause)

/**
 * Zero-access on this device (docs/dev/ZERO-ACCESS.md, "Device keys, sealed pushes and
 * pairing"): the P-256 device key, sealed boxes, the account key K and unlocking the Hub with it.
 * Everything is base64 (standard alphabet) across the bridge.
 */
class DeviceKeysModule : Module() {
  // Keystore work and the Hub request block: keep them off the shared module queue.
  private val executor = Executors.newSingleThreadExecutor { r -> Thread(r, "device-keys").apply { isDaemon = true } }

  private val context: Context
    get() = appContext.reactContext?.applicationContext ?: throw DeviceKeyException("React context lost")

  private fun runAsync(promise: Promise, block: () -> Any?) {
    executor.execute {
      try {
        promise.resolve(block())
      } catch (e: CodedException) {
        promise.reject(e)
      } catch (e: Throwable) {
        promise.reject(DeviceKeyException(e.message ?: e.javaClass.simpleName, e))
      }
    }
  }

  private fun checkPurpose(purpose: String) {
    if (purpose != SealedBox.PURPOSE_PUSH && purpose != SealedBox.PURPOSE_PAIRING) throw DeviceKeyException("unknown purpose")
  }

  override fun definition() = ModuleDefinition {
    Name("PosternDeviceKeys")

    Constant("available") { true }

    /** This device's public key (65-byte uncompressed point); made on first use. */
    AsyncFunction("publicKey") { promise: Promise ->
      runAsync(promise) { DeviceKeyStore.b64(DeviceKeyStore.deviceKey(context, create = true)!!.publicKey) }
    }

    /** Opens a box sealed to this device; resolves with the plaintext. */
    AsyncFunction("openSealed") { box: String, purpose: String, promise: Promise ->
      runAsync(promise) {
        checkPurpose(purpose)
        val device = DeviceKeyStore.deviceKey(context, create = false) ?: throw DeviceKeyException("no device key")
        DeviceKeyStore.b64(SealedBox.open(device.agreement, device.publicKey, DeviceKeyStore.unb64(box), purpose))
      }
    }

    /** Seals plaintext to another device's public key. */
    AsyncFunction("sealTo") { publicKey: String, plaintext: String, purpose: String, promise: Promise ->
      runAsync(promise) {
        checkPurpose(purpose)
        DeviceKeyStore.b64(SealedBox.sealTo(DeviceKeyStore.unb64(publicKey), DeviceKeyStore.unb64(plaintext), purpose))
      }
    }

    AsyncFunction("accountKey") { promise: Promise ->
      runAsync(promise) { DeviceKeyStore.accountKey(context)?.let { DeviceKeyStore.b64(it) } }
    }

    /** Keeps (or with null forgets) K; a running engine gets it at once. */
    AsyncFunction("setAccountKey") { key: String?, promise: Promise ->
      runAsync(promise) {
        val bytes = key?.let { DeviceKeyStore.unb64(it) }
        if (bytes != null && bytes.size != 32) throw DeviceKeyException("the account key must be 32 bytes")
        DeviceKeyStore.setAccountKey(context, bytes)
        if (key != null) {
          EngineBridge.setAccountKey(key)
          PosternMessagingService.cancelUnlockNotification(context)
        }
        null
      }
    }

    /** {hubUrl, token, userId, edgeHeaders?} for unlocking without the app (null forgets it). */
    AsyncFunction("setUnlockConfig") { json: String?, promise: Promise ->
      runAsync(promise) {
        DeviceKeyStore.setUnlockConfig(context, json)
        null
      }
    }

    /** Unlocks the Hub with K: "unlocked" | "notLocked" | "noKey" | "noConfig" | "wrongKey" | "failed". */
    AsyncFunction("unlockHub") { promise: Promise ->
      runAsync(promise) { HubUnlock.run(context).code }
    }

    /** Sign-out: deletes the device key, K and the unlock config. */
    AsyncFunction("reset") { promise: Promise ->
      runAsync(promise) {
        DeviceKeyStore.reset(context)
        PosternMessagingService.cancelUnlockNotification(context)
        null
      }
    }
  }
}
