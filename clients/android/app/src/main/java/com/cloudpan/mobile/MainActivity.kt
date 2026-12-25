package com.cloudpan.mobile

import android.Manifest
import android.content.pm.PackageManager
import android.os.Build
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.core.content.ContextCompat
import com.cloudpan.mobile.data.ApiClient
import com.cloudpan.mobile.ui.CloudPanTheme
import com.cloudpan.mobile.ui.HomeScreen
import com.cloudpan.mobile.ui.SetupScreen

class MainActivity : ComponentActivity() {
    private val notifPermission = registerForActivityResult(ActivityResultContracts.RequestPermission()) {}

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        ApiClient.init(applicationContext)
        if (Build.VERSION.SDK_INT >= 33 && ContextCompat.checkSelfPermission(this, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) {
            runCatching { notifPermission.launch(Manifest.permission.POST_NOTIFICATIONS) }
        }
        setContent {
            CloudPanTheme {
                var loggedIn by remember { mutableStateOf(ApiClient.isLoggedIn()) }
                if (!loggedIn) {
                    SetupScreen(onLoggedIn = { loggedIn = true })
                } else {
                    HomeScreen(onLogout = { loggedIn = false })
                }
            }
        }
    }
}
