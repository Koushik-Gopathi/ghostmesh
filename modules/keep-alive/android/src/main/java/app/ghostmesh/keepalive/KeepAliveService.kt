package app.ghostmesh.keepalive

import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Intent
import android.content.pm.ServiceInfo
import android.net.wifi.WifiManager
import android.os.Build
import android.os.IBinder
import android.os.PowerManager
import androidx.core.app.NotificationCompat

// A foreground service does no work itself. Its job is the notification:
// while it shows, Android (and Vivo's battery saver) keeps GhostMesh running,
// so the WebRTC link survives the file picker and a locked screen. The wake
// and WiFi locks keep the CPU and WiFi awake while the screen is off.
class KeepAliveService : Service() {
  private var wakeLock: PowerManager.WakeLock? = null
  private var wifiLock: WifiManager.WifiLock? = null

  override fun onBind(intent: Intent?): IBinder? = null

  private fun holdLocks() {
    if (wakeLock == null) {
      wakeLock = getSystemService(PowerManager::class.java)
        .newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "GhostMesh:room")
        .apply {
          setReferenceCounted(false)
          acquire(MAX_LOCK_MS)
        }
    }
    if (wifiLock == null) {
      val mode = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
        WifiManager.WIFI_MODE_FULL_LOW_LATENCY
      } else {
        @Suppress("DEPRECATION") WifiManager.WIFI_MODE_FULL_HIGH_PERF
      }
      wifiLock = (applicationContext.getSystemService(WIFI_SERVICE) as WifiManager)
        .createWifiLock(mode, "GhostMesh:room")
        .apply {
          setReferenceCounted(false)
          acquire()
        }
    }
  }

  private fun releaseLocks() {
    wakeLock?.takeIf { it.isHeld }?.release()
    wifiLock?.takeIf { it.isHeld }?.release()
    wakeLock = null
    wifiLock = null
  }

  override fun onDestroy() {
    releaseLocks()
    super.onDestroy()
  }

  override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
    val title = intent?.getStringExtra(EXTRA_TITLE) ?: "GhostMesh"
    val text = intent?.getStringExtra(EXTRA_TEXT) ?: "Connected"

    val manager = getSystemService(NotificationManager::class.java)
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
      manager.createNotificationChannel(
        NotificationChannel(CHANNEL_ID, "Connection", NotificationManager.IMPORTANCE_LOW).apply {
          description = "Shown while GhostMesh keeps a room open"
        },
      )
    }

    // Tapping the notification brings GhostMesh back.
    val open = packageManager.getLaunchIntentForPackage(packageName)?.let {
      PendingIntent.getActivity(this, 0, it, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
    }

    val notification = NotificationCompat.Builder(this, CHANNEL_ID)
      .setContentTitle(title)
      .setContentText(text)
      .setSmallIcon(applicationInfo.icon)
      .setOngoing(true)
      .setOnlyAlertOnce(true)
      .setContentIntent(open)
      .build()

    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
      startForeground(NOTIFICATION_ID, notification, ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC)
    } else {
      startForeground(NOTIFICATION_ID, notification)
    }
    holdLocks()
    return START_NOT_STICKY
  }

  // Swiping GhostMesh away from Recents ends the room, so end the service too.
  override fun onTaskRemoved(rootIntent: Intent?) {
    stopSelf()
  }

  companion object {
    const val CHANNEL_ID = "ghostmesh-connection"
    const val NOTIFICATION_ID = 7041
    const val EXTRA_TITLE = "title"
    const val EXTRA_TEXT = "text"
    // A room lasts at most 10 minutes on the server; never hold the CPU longer than this.
    const val MAX_LOCK_MS = 30 * 60 * 1000L
  }
}
