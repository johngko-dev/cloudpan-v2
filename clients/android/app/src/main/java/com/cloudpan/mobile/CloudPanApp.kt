package com.cloudpan.mobile

import android.app.Application
import android.app.NotificationChannel
import android.app.NotificationManager
import android.os.Build
import com.cloudpan.mobile.data.ApiClient

class CloudPanApp : Application() {
    override fun onCreate() {
        super.onCreate()
        ApiClient.init(this)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            val nm = getSystemService(NotificationManager::class.java)
            nm.createNotificationChannel(NotificationChannel("transfer", "CloudPan 传输", NotificationManager.IMPORTANCE_LOW))
            nm.createNotificationChannel(NotificationChannel("helper", "CloudPan 本机增强", NotificationManager.IMPORTANCE_LOW))
        }
    }
}
