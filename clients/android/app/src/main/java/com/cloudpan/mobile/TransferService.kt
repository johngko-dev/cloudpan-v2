package com.cloudpan.mobile

import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.os.IBinder
import androidx.core.app.NotificationCompat
import androidx.core.content.ContextCompat

/** 传输期间前台保活通知：Android 14+ 使用 dataSync 类型，切后台继续上传/下载。 */
class TransferService : Service() {
    override fun onBind(intent: Intent?): IBinder? = null
    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        val name = intent?.getStringExtra("name") ?: "传输任务"
        val progress = intent?.getIntExtra("progress", 0) ?: 0
        val text = intent?.getStringExtra("text") ?: "正在传输"
        val pi = PendingIntent.getActivity(this, 0, Intent(this, MainActivity::class.java), PendingIntent.FLAG_IMMUTABLE)
        val notif = NotificationCompat.Builder(this, "transfer")
            .setSmallIcon(R.drawable.ic_stat_transfer)
            .setContentTitle("CloudPan · $name").setContentText(text)
            .setProgress(100, progress.coerceIn(0, 100), progress <= 0)
            .setOngoing(true).setOnlyAlertOnce(true).setContentIntent(pi).build()
        startForeground(NOTIF_FOREGROUND, notif)
        return START_NOT_STICKY
    }

    companion object {
        private const val NOTIF_FOREGROUND = 4071
        fun notify(ctx: Context, id: String, name: String, progress: Int, text: String, done: Boolean = false) {
            val app = ctx.applicationContext
            val nm = app.getSystemService(NotificationManager::class.java)
            if (!done) {
                runCatching { ContextCompat.startForegroundService(app, Intent(app, TransferService::class.java).putExtra("name", name).putExtra("progress", progress).putExtra("text", text)) }
            } else {
                runCatching { app.stopService(Intent(app, TransferService::class.java)) }
            }
            val pi = PendingIntent.getActivity(app, 0, Intent(app, MainActivity::class.java), PendingIntent.FLAG_IMMUTABLE)
            val n = NotificationCompat.Builder(app, "transfer")
                .setSmallIcon(R.drawable.ic_stat_transfer).setContentTitle("CloudPan · $name").setContentText(text)
                .setProgress(100, progress, false).setOngoing(!done).setOnlyAlertOnce(true)
                .setAutoCancel(done).setContentIntent(pi).build()
            runCatching { nm.notify(id.hashCode(), n) }
        }
    }
}
