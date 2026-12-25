package com.cloudpan.mobile

import android.annotation.SuppressLint
import android.app.Activity
import android.content.Intent
import android.graphics.Color
import android.net.Uri
import android.os.Bundle
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.webkit.JavascriptInterface
import android.webkit.ValueCallback
import android.webkit.WebChromeClient
import android.webkit.WebResourceRequest
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebViewClient
import android.widget.FrameLayout
import android.widget.LinearLayout
import android.widget.ProgressBar
import android.widget.TextView
import android.widget.Toast
import com.cloudpan.mobile.data.ApiClient
import com.cloudpan.mobile.data.PluginSession
import java.net.URLEncoder
import java.util.concurrent.Executors

/**
 * 仅用于承载应用中心在线安装的 HTML 移动应用插件。
 * CloudPan 客户端本身（桌面/文件/应用中心/预览）全部为原生 Jetpack Compose；
 * 这里只加载受控的 /api/appstore/content/{sid}/ 插件页面，并注入最小 CloudPan 移动桥。
 */
class PluginActivity : Activity() {
    private lateinit var web: WebView
    private lateinit var progress: ProgressBar
    private var fileCallback: ValueCallback<Array<Uri>>? = null
    private val io = Executors.newSingleThreadExecutor()
    @Volatile private var session: PluginSession? = null

    @SuppressLint("SetJavaScriptEnabled")
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val appId = intent.getStringExtra("appId") ?: ""
        val appName = intent.getStringExtra("appName").orEmpty().ifBlank { "应用" }
        val dark = Color.parseColor("#0B1220")

        val root = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setBackgroundColor(dark) }
        val bar = LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL; gravity = Gravity.CENTER_VERTICAL
            setBackgroundColor(Color.parseColor("#111A2C"))
            setPadding(dp(4), 0, dp(8), 0)
        }
        val topPadding = resources.getIdentifier("status_bar_height", "dimen", "android").let { if (it > 0) resources.getDimensionPixelSize(it) else dp(24) }
        bar.setPadding(dp(4), topPadding, dp(8), 0)
        val back = TextView(this).apply {
            text = "‹"; textSize = 30f; setTextColor(Color.WHITE); gravity = Gravity.CENTER
            setOnClickListener { finish() }
            layoutParams = LinearLayout.LayoutParams(dp(46), dp(48))
        }
        val title = TextView(this).apply {
            text = appName; textSize = 16f; setTextColor(Color.WHITE); maxLines = 1
            layoutParams = LinearLayout.LayoutParams(0, dp(48), 1f).apply { gravity = Gravity.CENTER_VERTICAL }
        }
        val reload = TextView(this).apply {
            text = "↻"; textSize = 24f; setTextColor(Color.parseColor("#A8B8D8")); gravity = Gravity.CENTER
            setOnClickListener { web.reload() }
            layoutParams = LinearLayout.LayoutParams(dp(44), dp(48))
        }
        bar.addView(back); bar.addView(title); bar.addView(reload)
        root.addView(bar)

        val holder = FrameLayout(this)
        root.addView(holder, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f))

        progress = ProgressBar(this, null, android.R.attr.progressBarStyleHorizontal).apply {
            max = 100; visibility = View.GONE
            layoutParams = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, dp(3))
        }
        root.addView(progress)
        web = WebView(this).apply {
            setBackgroundColor(dark)
            settings.javaScriptEnabled = true
            settings.domStorageEnabled = true
            settings.databaseEnabled = true
            settings.allowFileAccess = false
            settings.allowContentAccess = false
            settings.mediaPlaybackRequiresUserGesture = false
            settings.mixedContentMode = WebSettings.MIXED_CONTENT_NEVER_ALLOW
            settings.cacheMode = WebSettings.LOAD_DEFAULT
            settings.textZoom = 100
            webChromeClient = object : WebChromeClient() {
                override fun onProgressChanged(view: WebView?, newProgress: Int) {
                    this@PluginActivity.progress.progress = newProgress
                    this@PluginActivity.progress.visibility = if (newProgress >= 100) View.GONE else View.VISIBLE
                }
                override fun onShowFileChooser(wv: WebView?, cb: ValueCallback<Array<Uri>>?, params: FileChooserParams?): Boolean {
                    fileCallback?.onReceiveValue(null)
                    fileCallback = cb
                    return try {
                        val i = Intent(Intent.ACTION_OPEN_DOCUMENT).apply {
                            addCategory(Intent.CATEGORY_OPENABLE)
                            type = "*/*"
                            putExtra(Intent.EXTRA_ALLOW_MULTIPLE, params?.mode == FileChooserParams.MODE_OPEN_MULTIPLE)
                        }
                        @Suppress("DEPRECATION") startActivityForResult(Intent.createChooser(i, "选择文件"), REQ_FILE)
                        true
                    } catch (e: Exception) { fileCallback = null; false }
                }
            }
            webViewClient = object : WebViewClient() {
                override fun shouldOverrideUrlLoading(view: WebView?, request: WebResourceRequest?): Boolean {
                    val u = request?.url ?: return false
                    val base = Uri.parse(ApiClient.baseUrl)
                    // 插件内页面与 core 同源时留在容器内，其余外链交给系统浏览器
                    if (u.host == base.host && u.port == base.port) return false
                    return try { startActivity(Intent(Intent.ACTION_VIEW, u)); true } catch (_: Exception) { true }
                }
            }
            addJavascriptInterface(Bridge(), "CloudPanAndroid")
            setOnLongClickListener { true }
        }
        holder.addView(web, FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT))
        progress = ProgressBar(this, null, android.R.attr.progressBarStyleHorizontal).apply {
            max = 100; progressTintList = android.content.res.ColorStateList.valueOf(Color.parseColor("#5B8FFF"))
        }
        holder.addView(progress, FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, dp(3), Gravity.TOP))
        setContentView(root)

        io.execute {
            try {
                val s = ApiClient.createSession(appId)
                session = s
                val url = ApiClient.pluginEntryUrl(s.sid, s.manifest)
                runOnUiThread { web.loadUrl(url) }
            } catch (e: Exception) {
                runOnUiThread { showError(e.message ?: "无法加载插件") }
            }
        }
    }

    private fun showError(msg: String) {
        val tv = TextView(this).apply {
            text = "插件加载失败\n\n$msg"; textSize = 15f; setTextColor(Color.parseColor("#FFB4B4")); gravity = Gravity.CENTER
            setPadding(dp(24), dp(24), dp(24), dp(24))
        }
        val holder = (web.parent as? ViewGroup) ?: return
        holder.addView(tv, FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT))
        Toast.makeText(this, msg, Toast.LENGTH_LONG).show()
    }

    private fun dp(v: Int) = (v * resources.displayMetrics.density).toInt()

    @Deprecated("Activity result for WebView file chooser")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        super.onActivityResult(requestCode, resultCode, data)
        if (requestCode == REQ_FILE) {
            val uris: Array<Uri>? = when {
                resultCode != RESULT_OK -> null
                data?.clipData != null -> Array(data.clipData!!.itemCount) { i -> data.clipData!!.getItemAt(i).uri }
                data?.data != null -> arrayOf(data.data!!)
                else -> null
            }
            fileCallback?.onReceiveValue(uris)
            fileCallback = null
        }
    }

    override fun onBackPressed() {
        if (::web.isInitialized && web.canGoBack()) web.goBack() else super.onBackPressed()
    }

    override fun onDestroy() {
        web.removeJavascriptInterface("CloudPanAndroid")
        web.stopLoading(); web.destroy(); io.shutdownNow()
        super.onDestroy()
    }

    inner class Bridge {
        @JavascriptInterface fun appName(): String = intent.getStringExtra("appName").orEmpty()
        @JavascriptInterface fun appVersion(): String = session?.version.orEmpty()
        @JavascriptInterface fun appId(): String = intent.getStringExtra("appId").orEmpty()
        @JavascriptInterface fun serverUrl(): String = ApiClient.baseUrl
        @JavascriptInterface fun token(): String = ApiClient.token()
        @JavascriptInterface fun userJson(): String = org.json.JSONObject().put("id", ApiClient.user?.id ?: 0).put("username", ApiClient.user?.username.orEmpty()).put("nickname", ApiClient.user?.displayName.orEmpty()).put("role", ApiClient.user?.role.orEmpty()).toString()
        @JavascriptInterface fun platform(): String = "android"
        @JavascriptInterface fun close(): Unit = runOnUiThread { finish() }
        @JavascriptInterface fun toast(msg: String): Unit = runOnUiThread { Toast.makeText(this@PluginActivity, msg, Toast.LENGTH_SHORT).show() }
        @JavascriptInterface fun rawUrl(policyId: Long, path: String): String = ApiClient.rawUrl(policyId, path)
        @JavascriptInterface fun downloadUrl(policyId: Long, path: String): String = ApiClient.downloadUrl(policyId, path)
        @JavascriptInterface fun encode(s: String): String = URLEncoder.encode(s, "UTF-8")
    }

    companion object { private const val REQ_FILE = 9071 }
}
