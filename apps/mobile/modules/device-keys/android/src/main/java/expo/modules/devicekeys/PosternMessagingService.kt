package expo.modules.devicekeys

import android.app.ActivityManager
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.pm.PackageManager
import android.os.Build
import android.os.Bundle
import android.util.Log
import com.google.firebase.messaging.RemoteMessage
import expo.modules.notifications.service.ExpoFirebaseMessagingService
import org.json.JSONObject

/**
 * Postern's FCM handler (replaces expo-notifications' service in the manifest, see
 * plugins/withDeviceKeys.js) for zero-access pushes, then hands every message on to
 * expo-notifications as before:
 *
 * - a mail push with `sealed`: data-only. The preview is opened with the device key and the
 *   message rewritten into a normal one (sender, subject and first words), so expo-notifications
 *   shows it and a tap opens the mail as always. If it can't be opened, "New mail" is shown.
 * - a wake push with `reason: "unlock"`: the Hub restarted and keeps the user's mail locked. With
 *   the account key on this device the Hub is unlocked here; without it, a notification asks the
 *   user to open Postern.
 */
class PosternMessagingService : ExpoFirebaseMessagingService() {
  override fun onMessageReceived(remoteMessage: RemoteMessage) {
    val data = remoteMessage.data
    when {
      data["type"] == "mail" && !data["sealed"].isNullOrEmpty() -> {
        super.onMessageReceived(openPreview(remoteMessage) ?: remoteMessage)
      }
      data["type"] == "wake" && data["reason"] == "unlock" -> {
        handleUnlock()
        super.onMessageReceived(remoteMessage)
      }
      else -> super.onMessageReceived(remoteMessage)
    }
  }

  private fun openPreview(message: RemoteMessage): RemoteMessage? {
    val data = message.data
    return try {
      val device = DeviceKeyStore.deviceKey(this, create = false) ?: return null
      val plain = SealedBox.open(device.agreement, device.publicKey, DeviceKeyStore.unb64(data["sealed"]!!), SealedBox.PURPOSE_PUSH)
      val preview = JSONObject(String(plain, Charsets.UTF_8))
      val next = HashMap(data)
      next.remove("sealed")
      next.remove("body") // a JSON "body" would replace the data the app reads from the notification
      next["title"] = preview.optString("title").ifBlank { data["title"] ?: getString(R.string.postern_new_mail) }
      val text = listOf(preview.optString("subtitle"), preview.optString("body")).map { it.trim() }.filter { it.isNotEmpty() }
      if (text.isNotEmpty()) next["message"] = text.joinToString("\n")
      preview.optString("messageIdHeader").takeIf { it.isNotEmpty() }?.let { next["messageIdHeader"] = it }
      preview.optString("senderEmail").takeIf { it.isNotEmpty() }?.let { next["senderEmail"] = it }
      // Archive / Mark as Read on the notification (the app registers the "mail" category).
      next["categoryId"] = "mail"
      // A newer notification for the same conversation replaces the older one.
      (message.collapseKey ?: data["threadId"])?.let { next["tag"] = it }
      rebuild(message, next)
    } catch (e: Exception) {
      Log.w(TAG, "couldn't open the push preview: ${e.javaClass.simpleName}")
      null
    }
  }

  /** The same message with other data (id, time and priority kept). */
  private fun rebuild(message: RemoteMessage, data: Map<String, String>): RemoteMessage {
    val bundle = Bundle()
    for ((k, v) in data) bundle.putString(k, v)
    message.from?.let { bundle.putString("from", it) }
    message.messageId?.let { bundle.putString("google.message_id", it) }
    message.collapseKey?.let { bundle.putString("collapse_key", it) }
    bundle.putLong("google.sent_time", message.sentTime)
    val priority = if (message.priority == RemoteMessage.PRIORITY_HIGH) "high" else "normal"
    bundle.putString("google.delivered_priority", priority)
    bundle.putString("google.priority", priority)
    bundle.putString("google.original_priority", if (message.originalPriority == RemoteMessage.PRIORITY_HIGH) "high" else "normal")
    return try {
      val ctor = RemoteMessage::class.java.getDeclaredConstructor(Bundle::class.java)
      ctor.isAccessible = true
      ctor.newInstance(bundle)
    } catch (_: Throwable) {
      RemoteMessage.Builder(message.from ?: "postern").setData(data).apply { message.messageId?.let { setMessageId(it) } }.build()
    }
  }

  private fun handleUnlock() {
    when (HubUnlock.run(this)) {
      // In front, the app asks for the password itself.
      HubUnlock.Result.NO_KEY, HubUnlock.Result.WRONG_KEY -> if (!inForeground()) postUnlockNotification()
      // Not signed in on this device (no config), already unlocked, or the Hub didn't answer
      // (it sends another wake-up later): nothing to show.
      else -> Unit
    }
  }

  private fun postUnlockNotification() {
    val nm = getSystemService(Context.NOTIFICATION_SERVICE) as? NotificationManager ?: return
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O && nm.getNotificationChannel(CHANNEL) == null) {
      nm.createNotificationChannel(NotificationChannel(CHANNEL, getString(R.string.postern_new_mail), NotificationManager.IMPORTANCE_HIGH))
    }
    val launch = packageManager.getLaunchIntentForPackage(packageName)
    val tap = launch?.let {
      PendingIntent.getActivity(this, UNLOCK_ID, it, PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE)
    }
    val builder = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) Notification.Builder(this, CHANNEL) else @Suppress("DEPRECATION") Notification.Builder(this)
    builder
      .setSmallIcon(smallIcon())
      .setContentTitle(getString(R.string.postern_locked_title))
      .setContentText(getString(R.string.postern_locked_text))
      .setAutoCancel(true)
      .setCategory(Notification.CATEGORY_STATUS)
    accentColor()?.let { builder.setColor(it) }
    tap?.let { builder.setContentIntent(it) }
    try {
      nm.notify(UNLOCK_TAG, UNLOCK_ID, builder.build())
    } catch (e: SecurityException) {
      Log.w(TAG, "notifications not allowed")
    }
  }

  private fun inForeground(): Boolean {
    val info = ActivityManager.RunningAppProcessInfo()
    ActivityManager.getMyMemoryState(info)
    return info.importance <= ActivityManager.RunningAppProcessInfo.IMPORTANCE_FOREGROUND
  }

  /** expo-notifications' icon and colour from app.json (manifest meta-data), else the app icon. */
  private fun smallIcon(): Int {
    val meta = appMeta()
    val icon = meta?.getInt("expo.modules.notifications.default_notification_icon", 0) ?: 0
    return if (icon != 0) icon else applicationInfo.icon
  }

  private fun accentColor(): Int? {
    val res = appMeta()?.getInt("expo.modules.notifications.default_notification_color", 0) ?: 0
    if (res == 0) return null
    return try {
      if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.M) getColor(res) else @Suppress("DEPRECATION") resources.getColor(res)
    } catch (_: Exception) {
      null
    }
  }

  private fun appMeta(): Bundle? = try {
    packageManager.getApplicationInfo(packageName, PackageManager.GET_META_DATA).metaData
  } catch (_: Exception) {
    null
  }

  internal companion object {
    private const val TAG = "PosternDeviceKeys"
    private const val CHANNEL = "mail"
    private const val UNLOCK_TAG = "postern.unlock"
    private const val UNLOCK_ID = 7301

    /** The data was unlocked on this device (or it signed out): "Your mail is locked" goes. */
    fun cancelUnlockNotification(ctx: Context) {
      try {
        (ctx.getSystemService(Context.NOTIFICATION_SERVICE) as? NotificationManager)?.cancel(UNLOCK_TAG, UNLOCK_ID)
      } catch (_: Exception) {
      }
    }
  }
}
