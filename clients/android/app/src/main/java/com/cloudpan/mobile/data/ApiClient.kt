package com.cloudpan.mobile.data

import android.content.Context
import android.net.Uri
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import org.json.JSONArray
import org.json.JSONObject
import java.io.IOException
import java.net.URLEncoder
import java.util.concurrent.TimeUnit

class ApiException(message: String, val businessCode: Int = -1) : IOException(message)

/** CloudPan 核心 API 客户端：Android 原生直连 HTTPS，不依赖 Cookie/WebView。 */
object ApiClient {
    private const val PREFS = "cp_session"
    private var vault: SecureStore? = null
    private var prefs: android.content.SharedPreferences? = null

    @Volatile var baseUrl: String = ""
        private set
    @Volatile var token: String = ""
        private set
    @Volatile var refreshToken: String = ""
        private set
    @Volatile var user: User? = null
        private set
    @Volatile var site: SiteInfo = SiteInfo("CloudPan", "", false, "")
        private set
    var lastError: String = ""

    private val http = OkHttpClient.Builder()
        .connectTimeout(15, TimeUnit.SECONDS)
        .readTimeout(60, TimeUnit.SECONDS)
        .writeTimeout(120, TimeUnit.SECONDS)
        .retryOnConnectionFailure(true)
        .build()

    private val jsonType = "application/json; charset=utf-8".toMediaType()
    private val binType = "application/octet-stream".toMediaType()

    fun init(context: Context) {
        val app = context.applicationContext
        if (vault == null) {
            vault = SecureStore(app)
            prefs = app.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
            val v = vault!!
            baseUrl = v.get("baseUrl").orEmpty()
            token = v.get("token").orEmpty()
            refreshToken = v.get("refreshToken").orEmpty()
            user = v.get("user")?.let { runCatching { User.from(JSONObject(it)) }.getOrNull() }
        }
    }

    fun isLoggedIn(): Boolean = baseUrl.isNotBlank() && token.isNotBlank() && user != null

    fun normalizeBase(raw: String): String {
        var s = raw.trim().trimEnd('/')
        if (s.isBlank()) return ""
        if (!s.startsWith("http://") && !s.startsWith("https://")) s = "https://$s"
        return s
    }

    private fun saveSession() {
        val v = vault ?: return
        v.put("baseUrl", baseUrl)
        v.put("token", token)
        v.put("refreshToken", refreshToken)
        v.put("user", user?.let { JSONObject().put("id", it.id).put("username", it.username).put("nickname", it.nickname).put("role", it.role).toString() })
    }

    fun clearSession(context: Context? = null) {
        token = ""; refreshToken = ""; user = null
        vault?.put("token", null); vault?.put("refreshToken", null); vault?.put("user", null)
        context?.getSharedPreferences("cp_local", Context.MODE_PRIVATE)?.edit()?.clear()?.apply()
        context?.cacheDir?.listFiles()?.forEach { it.deleteRecursively() }
    }

    fun logout() {
        val t = token; val rt = refreshToken
        runCatching {
            if (baseUrl.isNotBlank() && t.isNotBlank()) {
                val body = JSONObject().put("refreshToken", rt).toString().toRequestBody(jsonType)
                http.newCall(Request.Builder().url("$baseUrl/api/auth/logout").header("Authorization", "Bearer $t").post(body).build()).execute().close()
            }
        }
        token = ""; refreshToken = ""; user = null
        vault?.put("token", null); vault?.put("refreshToken", null); vault?.put("user", null)
    }

    fun siteInfo(base: String): SiteInfo {
        val b = normalizeBase(base)
        val res = rawCall("GET", "$b/api/site/public", null, null, null)
        val data = JSONObject(res).optJSONObject("data")
        site = SiteInfo.from(data)
        return site
    }

    fun login(server: String, username: String, password: String, onSite: (SiteInfo) -> Unit = {}): User {
        val base = normalizeBase(server)
        if (!base.startsWith("https://")) throw ApiException("为保护账号安全，仅支持 HTTPS 服务器地址（局域网自签请使用受信任证书）")
        baseUrl = base
        site = siteInfo(base)
        onSite(site)
        val body = JSONObject().put("username", username.trim()).put("password", password).toString().toRequestBody(jsonType)
        val env = rawCall("POST", "$baseUrl/api/auth/login", body, null, null)
        val data = JSONObject(env).getJSONObject("data")
        token = data.optString("token")
        refreshToken = data.optString("refreshToken")
        user = User.from(data.optJSONObject("user"))
        saveSession()
        return user!!
    }

    fun loadMe(): User {
        val data = getData("/auth/me")
        val u = if (data is JSONObject && data.has("user")) User.from(data.optJSONObject("user")) else User.from(data as? JSONObject)
        user = u
        saveSession()
        return u
    }

    fun refresh(): Boolean {
        if (refreshToken.isBlank()) return false
        return try {
            val body = JSONObject().put("refreshToken", refreshToken).toString().toRequestBody(jsonType)
            val env = rawCall("POST", "$baseUrl/api/auth/refresh", body, null, null)
            val data = JSONObject(env).getJSONObject("data")
            val nt = data.optString("token")
            if (nt.isBlank()) return false
            token = nt
            if (data.has("refreshToken")) refreshToken = data.optString("refreshToken")
            saveSession()
            true
        } catch (_: Throwable) { false }
    }

    private fun rawCall(method: String, url: String, body: okhttp3.RequestBody?, bearer: String?, contentType: String?): String {
        try {
            val b = Request.Builder().url(url)
            if (!bearer.isNullOrBlank()) b.header("Authorization", "Bearer $bearer")
            if (contentType != null) b.header("Accept", contentType)
            when (method) {
                "GET" -> b.get()
                "POST" -> b.post(body ?: ByteArray(0).toRequestBody(jsonType))
                "PUT" -> b.put(body ?: ByteArray(0).toRequestBody(jsonType))
                "DELETE" -> if (body != null) b.delete(body) else b.delete()
            }
            http.newCall(b.build()).execute().use { resp ->
                val text = resp.body?.string().orEmpty()
                if (!resp.isSuccessful) {
                    val msg = runCatching { JSONObject(text).optString("msg") }.getOrDefault("")
                    throw ApiException(msg.ifBlank { if (resp.code == 401) "登录已失效，请重新登录" else "服务器返回 HTTP ${resp.code}" }, resp.code)
                }
                if (text.isBlank()) return "{}"
                return text
            }
        } catch (e: ApiException) { throw e }
        catch (e: java.net.UnknownHostException) { throw ApiException("无法连接服务器：请检查域名、网络或 HTTPS 证书") }
        catch (e: java.net.SocketTimeoutException) { throw ApiException("连接服务器超时，请稍后重试") }
    }

    private fun envelope(method: String, path: String, body: JSONObject? = null, retry: Boolean = true): JSONObject {
        val rb: okhttp3.RequestBody? = body?.toString()?.toRequestBody(jsonType)
        val text = try {
            rawCall(method, "$baseUrl/api$path", rb, token, "application/json")
        } catch (e: ApiException) {
            if ((e.businessCode == 401 || e.message?.contains("登录已失效") == true) && retry && refresh()) {
                val rb2: okhttp3.RequestBody? = body?.toString()?.toRequestBody(jsonType)
                rawCall(method, "$baseUrl/api$path", rb2, token, "application/json")
            } else throw e
        }
        val env = JSONObject(text)
        val code = env.optInt("code", 0)
        if (code != 0) {
            if ((code == 401 || env.optString("msg").contains("Unauthorized")) && retry && refresh()) return envelope(method, path, body, false)
            throw ApiException(env.optString("msg").ifBlank { "请求失败（$code）" }, code)
        }
        return env
    }

    private fun getData(path: String): Any? = envelope("GET", path).opt("data")
    private fun postData(path: String, body: JSONObject = JSONObject()): Any? = envelope("POST", path, body).opt("data")

    fun policies(): List<Policy> {
        val arr = getData("/policies") as? JSONArray ?: return emptyList()
        return (0 until arr.length()).mapNotNull { arr.optJSONObject(it)?.let { o -> Policy.from(o) } }
    }

    fun listFiles(policyId: Long, path: String): List<FileItem> {
        val q = "policyId=$policyId&path=${enc(path)}"
        val data = getData("/fs/list?$q") as? JSONObject ?: return emptyList()
        val arr = data.optJSONArray("items") ?: return emptyList()
        return (0 until arr.length()).mapNotNull { arr.optJSONObject(it)?.let { o -> FileItem.from(o) } }
    }

    fun readText(policyId: Long, path: String): String {
        val data = getData("/fs/text?policyId=$policyId&path=${enc(path)}") as? JSONObject
        return data?.optString("content").orEmpty()
    }

    fun downloadBytes(policyId: Long, path: String): ByteArray {
        var resp = http.newCall(authRequest(downloadUrl(policyId, path)).get().build()).execute()
        if (resp.code == 401 && refresh()) {
            resp.close()
            resp = http.newCall(authRequest(downloadUrl(policyId, path)).get().build()).execute()
        }
        resp.use {
            if (!it.isSuccessful) throw ApiException("下载失败 HTTP ${it.code}")
            return it.body?.bytes() ?: throw ApiException("下载内容为空")
        }
    }

    fun token(): String = token

    fun writeText(policyId: Long, path: String, content: String) {
        envelope("POST", "/fs/text", JSONObject().put("policyId", policyId).put("path", path).put("content", content))
    }

    fun mkdir(policyId: Long, path: String, name: String) {
        envelope("POST", "/fs/mkdir", JSONObject().put("policyId", policyId).put("path", path).put("name", name))
    }

    fun rename(policyId: Long, path: String, newName: String) {
        envelope("POST", "/fs/rename", JSONObject().put("policyId", policyId).put("path", path).put("newName", newName))
    }

    fun delete(policyId: Long, paths: List<String>) {
        val arr = JSONArray(); paths.forEach { arr.put(it) }
        envelope("POST", "/fs/delete", JSONObject().put("policyId", policyId).put("paths", arr))
    }

    fun rawUrl(policyId: Long, path: String, thumb: Boolean = false): String =
        "$baseUrl/api/fs/raw?policyId=$policyId&path=${enc(path)}${if (thumb) "&thumb=1" else ""}"

    fun downloadUrl(policyId: Long, path: String): String =
        "$baseUrl/api/fs/download?policyId=$policyId&path=${enc(path)}"

    fun authHeaders(): Map<String, String> = mapOf("Authorization" to "Bearer $token")

    /** 分片上传（8MB 分片，与网页端同协议，可断点续传） */
    fun uploadStream(
        policyId: Long, parent: String, name: String, size: Long, open: (Long, Int) -> ByteArray,
        onProgress: (Int) -> Unit, isCancelled: () -> Boolean = { false }
    ): String {
        val chunkSize = 8 * 1024 * 1024
        val init = postData("/upload/init", JSONObject()
            .put("policyId", policyId).put("parent", parent).put("name", name).put("size", size)
            .put("chunkSize", chunkSize).put("hash", "").put("strategy", "rename")) as? JSONObject
            ?: throw ApiException("上传初始化失败")
        if (init.optBoolean("instant") || init.optBoolean("skipped")) {
            onProgress(100)
            return init.optString("path", "$parent/$name")
        }
        val sid = init.optString("sessionId")
        val total = init.optInt("totalChunks", ((size + chunkSize - 1) / chunkSize).toInt().coerceAtLeast(1))
        val received = init.optJSONArray("received")
        val done = HashSet<Int>()
        if (received != null) for (i in 0 until received.length()) done.add(received.optInt(i))
        var buf = ByteArray(0)
        for (idx in 0 until total) {
            if (isCancelled()) throw ApiException("已暂停上传", 499)
            val want = minOf(chunkSize.toLong(), (size - idx.toLong() * chunkSize).coerceAtLeast(0)).toInt()
            if (want <= 0) break
            if (done.contains(idx)) { onProgress(((idx + 1) * 100) / total); continue }
            buf = open(idx.toLong() * chunkSize, want)
            val text = rawCall("PUT", "$baseUrl/api/upload/chunk/$sid/$idx", buf.toRequestBody(binType), token, "application/octet-stream")
            if (text.isNotBlank() && text.trimStart().startsWith("{")) {
                val env = JSONObject(text)
                if (env.optInt("code", 0) != 0) throw ApiException(env.optString("msg").ifBlank { "上传分片失败" }, env.optInt("code"))
            }
            onProgress(((idx + 1) * 100) / total)
        }
        envelope("POST", "/upload/complete", JSONObject().put("sessionId", sid))
        return "$parent/$name"
    }

    fun uploadBytes(policyId: Long, parent: String, name: String, bytes: ByteArray, onProgress: (Int) -> Unit) =
        uploadStream(policyId, parent, name, bytes.size.toLong(), { off, len -> bytes.copyOfRange(off.toInt(), off.toInt() + len) }, onProgress)

    // ---- 移动应用中心 ----
    fun installedPackages(): List<InstalledPackage> {
        val arr = getData("/appstore/apps?device=mobile") as? JSONArray ?: return emptyList()
        return (0 until arr.length()).mapNotNull { arr.optJSONObject(it)?.let { it2 -> InstalledPackage.from(it2) } }
            .filter { it.manifest.supportsMobile }
    }

    data class CatalogResult(val rows: List<CatalogRow>, val canInstall: Boolean, val url: String)

    fun mobileCatalog(refresh: Boolean = false): CatalogResult {
        val data = getData("/mobile/appstore/catalog${if (refresh) "?refresh=1" else ""}") as? JSONObject
            ?: return CatalogResult(emptyList(), false, "")
        val arr = data.optJSONArray("apps")
        val rows = mutableListOf<CatalogRow>()
        if (arr != null) for (i in 0 until arr.length()) arr.optJSONObject(i)?.let { rows.add(CatalogRow.from(it)) }
        return CatalogResult(rows.filter { it.entry.supportsMobile }, data.optBoolean("canInstall"), data.optString("url"))
    }

    fun installApp(id: String, version: String = ""): InstalledPackage {
        val data = postData("/admin/appstore/install", JSONObject().put("id", id).put("version", version)) as JSONObject
        return InstalledPackage.from(data)
    }

    fun toggleApp(id: String, enabled: Boolean) { postData("/admin/appstore/toggle", JSONObject().put("id", id).put("enabled", enabled)) }
    fun uninstallApp(id: String) { envelope("DELETE", "/admin/appstore/install/${enc(id)}") }

    fun createSession(appId: String): PluginSession {
        val data = postData("/appstore/apps/${enc(appId)}/session") as JSONObject
        val m = PackageManifest.from(data.optJSONObject("manifest"))
        if (!m.supportsMobile) throw ApiException("此应用仅支持桌面端，手机端不能打开")
        return PluginSession(data.optString("sid"), data.optString("expiresAt"), data.optString("version"), m)
    }

    fun pluginEntryUrl(sid: String, manifest: PackageManifest, file: String = ""): String {
        val entry = (manifest.mobileEntry.ifBlank { manifest.entry }.ifBlank { "index.html" }).trimStart('/')
        val path = if (file.isBlank()) entry else "$entry/$file"
        return "$baseUrl/api/appstore/content/${enc(sid)}/${path.split('/').joinToString("/") { enc(it) }}"
    }

    fun authRequest(url: String): Request.Builder = Request.Builder().url(url).header("Authorization", "Bearer $token")

    fun httpClient(): OkHttpClient = http

    fun enc(s: String): String = URLEncoder.encode(s, "UTF-8").replace("+", "%20")

    fun formatBytes(n: Long): String {
        if (n < 1024) return "$n B"
        val kb = n / 1024.0
        if (kb < 1024) return String.format("%.1f KB", kb)
        val mb = kb / 1024.0
        if (mb < 1024) return String.format("%.1f MB", mb)
        return String.format("%.2f GB", mb / 1024.0)
    }
}
