package expo.modules.devicekeys

import android.content.Context
import android.os.Build
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import android.util.Log
import org.json.JSONObject
import java.io.File
import java.security.KeyFactory
import java.security.KeyPairGenerator
import java.security.KeyStore
import java.security.interfaces.ECPublicKey
import java.security.spec.ECGenParameterSpec
import java.security.spec.PKCS8EncodedKeySpec
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/**
 * Zero-access secrets of this device (docs/dev/ZERO-ACCESS.md), readable by the app and by the
 * push handler when the app isn't running:
 *
 * - the device key (P-256): in the Android Keystore where it can do ECDH (Android 12+), else a
 *   software key stored encrypted;
 * - the account key K;
 * - what the push handler needs to unlock the Hub without the app (Hub address, device token,
 *   user id, access-gateway headers).
 *
 * Secrets sit in noBackupFilesDir (never in Android Auto Backup), each encrypted with an AES key
 * that never leaves the Keystore.
 */
internal object DeviceKeyStore {
  private const val TAG = "PosternDeviceKeys"
  private const val KEYSTORE = "AndroidKeyStore"
  private const val WRAP_ALIAS = "postern.zeroaccess.wrap"
  private const val DEVICE_ALIAS = "postern.device.p256"
  private const val DEVICE_SOFT = "device.key"
  private const val DEVICE_PUB = "device.pub"
  private const val ACCOUNT_KEY = "account.key"
  private const val UNLOCK_CONFIG = "unlock.json"

  private val lock = Any()

  class DeviceKey(val agreement: SealedBox.Agreement, val publicKey: ByteArray)

  class UnlockConfig(
    val hubUrl: String,
    val token: String,
    val userId: String,
    val edgeHeaders: Map<String, String>,
  )

  // ── device key ──

  /** The device key; with [create], made on first use. */
  fun deviceKey(ctx: Context, create: Boolean): DeviceKey? = synchronized(lock) {
    readDeviceKey(ctx) ?: if (create) createDeviceKey(ctx) else null
  }

  private fun readDeviceKey(ctx: Context): DeviceKey? {
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
      try {
        val entry = keyStore().getEntry(DEVICE_ALIAS, null) as? KeyStore.PrivateKeyEntry
        if (entry != null) {
          val pub = SealedBox.encodePublic(entry.certificate.publicKey as ECPublicKey)
          return DeviceKey(SealedBox.agreement(entry.privateKey, KEYSTORE), pub)
        }
      } catch (e: Exception) {
        Log.w(TAG, "Keystore device key unreadable", e)
      }
    }
    val pkcs8 = readSecret(ctx, DEVICE_SOFT) ?: return null
    val pub = file(ctx, DEVICE_PUB).takeIf { it.exists() }?.readBytes() ?: return null
    return try {
      val priv = KeyFactory.getInstance("EC").generatePrivate(PKCS8EncodedKeySpec(pkcs8))
      DeviceKey(SealedBox.agreement(priv, null), pub)
    } catch (e: Exception) {
      Log.w(TAG, "software device key unreadable", e)
      null
    }
  }

  private fun createDeviceKey(ctx: Context): DeviceKey {
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
      try {
        val g = KeyPairGenerator.getInstance(KeyProperties.KEY_ALGORITHM_EC, KEYSTORE)
        g.initialize(
          KeyGenParameterSpec.Builder(DEVICE_ALIAS, KeyProperties.PURPOSE_AGREE_KEY)
            .setAlgorithmParameterSpec(ECGenParameterSpec("secp256r1"))
            .build(),
        )
        val pair = g.generateKeyPair()
        val pub = SealedBox.encodePublic(pair.public as ECPublicKey)
        val key = DeviceKey(SealedBox.agreement(pair.private, KEYSTORE), pub)
        // Make sure this Keystore can really do ECDH before relying on it.
        key.agreement.agree(SealedBox.generate().public as ECPublicKey)
        return key
      } catch (e: Exception) {
        Log.w(TAG, "Keystore ECDH unavailable, using a stored software key", e)
        try {
          keyStore().deleteEntry(DEVICE_ALIAS)
        } catch (_: Exception) {
        }
      }
    }
    val pair = SealedBox.generate()
    val pub = SealedBox.encodePublic(pair.public as ECPublicKey)
    writeSecret(ctx, DEVICE_SOFT, pair.private.encoded)
    file(ctx, DEVICE_PUB).writeBytes(pub)
    return DeviceKey(SealedBox.agreement(pair.private, null), pub)
  }

  // ── account key and unlock config ──

  fun accountKey(ctx: Context): ByteArray? = synchronized(lock) {
    readSecret(ctx, ACCOUNT_KEY)?.takeIf { it.size == 32 }
  }

  fun setAccountKey(ctx: Context, key: ByteArray?) = synchronized(lock) {
    require(key == null || key.size == 32) { "the account key must be 32 bytes" }
    writeSecret(ctx, ACCOUNT_KEY, key)
  }

  fun unlockConfig(ctx: Context): UnlockConfig? = synchronized(lock) {
    val raw = readSecret(ctx, UNLOCK_CONFIG) ?: return null
    try {
      val j = JSONObject(String(raw, Charsets.UTF_8))
      val headers = mutableMapOf<String, String>()
      j.optJSONObject("edgeHeaders")?.let { h -> h.keys().forEach { k -> headers[k] = h.optString(k) } }
      val hubUrl = j.optString("hubUrl").trimEnd('/')
      val token = j.optString("token")
      val userId = j.optString("userId")
      if (hubUrl.isEmpty() || token.isEmpty() || userId.isEmpty()) null else UnlockConfig(hubUrl, token, userId, headers)
    } catch (_: Exception) {
      null
    }
  }

  fun setUnlockConfig(ctx: Context, json: String?) = synchronized(lock) {
    if (json != null) JSONObject(json) // must parse
    writeSecret(ctx, UNLOCK_CONFIG, json?.toByteArray(Charsets.UTF_8))
  }

  /** Sign-out: the device key, K and the unlock config go. */
  fun reset(ctx: Context) = synchronized(lock) {
    try {
      keyStore().deleteEntry(DEVICE_ALIAS)
    } catch (_: Exception) {
    }
    dir(ctx).deleteRecursively()
  }

  // ── storage ──

  private fun dir(ctx: Context) = File(ctx.noBackupFilesDir, "zeroaccess")

  private fun file(ctx: Context, name: String) = File(dir(ctx).apply { mkdirs() }, name)

  private fun keyStore(): KeyStore = KeyStore.getInstance(KEYSTORE).apply { load(null) }

  private fun wrapKey(): SecretKey {
    (keyStore().getKey(WRAP_ALIAS, null) as? SecretKey)?.let { return it }
    val g = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, KEYSTORE)
    g.init(
      KeyGenParameterSpec.Builder(WRAP_ALIAS, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
        .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
        .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
        .setKeySize(256)
        .build(),
    )
    return g.generateKey()
  }

  /** File: iv (12) | AES-GCM ciphertext. null deletes. */
  private fun writeSecret(ctx: Context, name: String, value: ByteArray?) {
    val f = file(ctx, name)
    if (value == null) {
      f.delete()
      return
    }
    val c = Cipher.getInstance("AES/GCM/NoPadding")
    c.init(Cipher.ENCRYPT_MODE, wrapKey())
    c.updateAAD(name.toByteArray(Charsets.UTF_8))
    val ct = c.doFinal(value)
    val tmp = File(f.parentFile, "$name.tmp")
    tmp.writeBytes(c.iv + ct)
    if (!tmp.renameTo(f)) {
      f.delete()
      tmp.renameTo(f)
    }
  }

  private fun readSecret(ctx: Context, name: String): ByteArray? {
    val f = file(ctx, name)
    if (!f.exists()) return null
    return try {
      val raw = f.readBytes()
      val c = Cipher.getInstance("AES/GCM/NoPadding")
      c.init(Cipher.DECRYPT_MODE, wrapKey(), GCMParameterSpec(128, raw, 0, 12))
      c.updateAAD(name.toByteArray(Charsets.UTF_8))
      c.doFinal(raw, 12, raw.size - 12)
    } catch (e: Exception) {
      // The Keystore key is gone (device restored, key invalidated): the secret is lost.
      Log.w(TAG, "couldn't read $name", e)
      null
    }
  }

  fun b64(bytes: ByteArray): String = Base64.encodeToString(bytes, Base64.NO_WRAP)

  fun unb64(s: String): ByteArray = Base64.decode(s.trim(), Base64.DEFAULT)
}
