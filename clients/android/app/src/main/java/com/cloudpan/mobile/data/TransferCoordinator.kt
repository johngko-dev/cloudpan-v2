package com.cloudpan.mobile.data

import android.content.ContentResolver
import android.content.Context
import android.net.Uri
import android.os.Environment
import android.provider.OpenableColumns
import com.cloudpan.mobile.TransferService
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.launch
import java.io.File
import java.io.InputStream

data class TransferState(
    val id: String, val name: String, val kind: String = "upload",
    val progress: Int = 0, val status: String = "queued", val message: String = ""
)

/** 应用内传输队列：串行上传（分片可续传）与下载，活动退到后台时仍继续，完成后写通知。 */
object TransferCoordinator {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private val _tasks = MutableStateFlow<List<TransferState>>(emptyList())
    val tasks: StateFlow<List<TransferState>> = _tasks
    private var seq = 0

    private fun update(id: String, transform: (TransferState) -> TransferState) {
        _tasks.value = _tasks.value.map { if (it.id == id) transform(it) else it }
    }

    fun nameOf(resolver: ContentResolver, uri: Uri): String {
        resolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use { c ->
            if (c.moveToFirst()) c.getString(0)?.let { return it }
        }
        return uri.lastPathSegment ?: "upload.bin"
    }

    fun sizeOf(resolver: ContentResolver, uri: Uri): Long {
        resolver.query(uri, arrayOf(OpenableColumns.SIZE), null, null, null)?.use { c ->
            if (c.moveToFirst() && !c.isNull(0)) return c.getLong(0)
        }
        return -1L
    }

    fun enqueueUpload(ctx: Context, policyId: Long, parent: String, uri: Uri, displayName: String? = null) {
        val app = ctx.applicationContext
        val resolver = app.contentResolver
        val name = displayName ?: nameOf(resolver, uri)
        val id = "u${++seq}-${System.currentTimeMillis()}"
        _tasks.value = listOf(TransferState(id, name, "upload", 0, "queued", parent)) + _tasks.value
        TransferService.notify(app, id, name, 0, "排队中")
        scope.launch {
            var lastNotified = -10
            try {
                val size = sizeOf(resolver, uri)
                if (size <= 0) throw ApiException("无法读取文件大小或空文件")
                update(id) { it.copy(status = "uploading", message = "0%") }
                val path = ApiClient.uploadStream(policyId, parent, name, size, { offset, len ->
                    resolver.openInputStream(uri)?.use { input ->
                        skipFully(input, offset)
                        readFully(input, len)
                    } ?: throw ApiException("无法读取所选文件")
                }, { pct ->
                    update(id) { it.copy(progress = pct, message = "$pct%") }
                    if (pct - lastNotified >= 10) { lastNotified = pct; TransferService.notify(app, id, name, pct, "上传中 $pct%") }
                })
                update(id) { it.copy(progress = 100, status = "done", message = path) }
                TransferService.notify(app, id, name, 100, "上传完成", done = true)
            } catch (e: Exception) {
                update(id) { it.copy(status = "error", message = e.message ?: "上传失败") }
                TransferService.notify(app, id, name, 0, "上传失败：${e.message ?: "未知错误"}", done = true)
            }
        }
    }

    fun enqueueDownload(ctx: Context, policyId: Long, path: String, name: String, openAfter: ((File) -> Unit)? = null) {
        val app = ctx.applicationContext
        val id = "d${++seq}-${System.currentTimeMillis()}"
        _tasks.value = listOf(TransferState(id, name, "download", 0, "queued", path)) + _tasks.value
        scope.launch {
            var last = -10
            try {
                val url = ApiClient.downloadUrl(policyId, path)
                val req = ApiClient.authRequest(url).get().build()
                ApiClient.httpClient().newCall(req).execute().use { resp ->
                    if (!resp.isSuccessful) throw ApiException("下载失败 HTTP ${resp.code}")
                    val body = resp.body ?: throw ApiException("下载内容为空")
                    val dir = File(app.getExternalFilesDir(Environment.DIRECTORY_DOWNLOADS), "CloudPan").apply { mkdirs() }
                    val target = File(dir, name.replace('/', '_'))
                    val total = body.contentLength()
                    var read = 0L
                    body.byteStream().use { input ->
                        target.outputStream().use { out ->
                            val buf = ByteArray(256 * 1024)
                            while (true) {
                                val n = input.read(buf); if (n < 0) break
                                out.write(buf, 0, n); read += n
                                val pct = if (total > 0) ((read * 100) / total).toInt() else 0
                                if (pct - last >= 10 || total <= 0) {
                                    last = pct; update(id) { it.copy(progress = pct, status = "downloading", message = "${ApiClient.formatBytes(read)} / ${if (total > 0) ApiClient.formatBytes(total) else "未知大小"}") }
                                    TransferService.notify(app, id, name, pct, "下载中 $pct%")
                                }
                            }
                        }
                    }
                    update(id) { it.copy(progress = 100, status = "done", message = target.absolutePath) }
                    TransferService.notify(app, id, name, 100, "已保存到 ${target.name}", done = true)
                    openAfter?.let { cb -> android.os.Handler(android.os.Looper.getMainLooper()).post { cb(target) } }
                }
            } catch (e: Exception) {
                update(id) { it.copy(status = "error", message = e.message ?: "下载失败") }
                TransferService.notify(app, id, name, 0, "下载失败：${e.message ?: "未知错误"}", done = true)
            }
        }
    }

    fun clearFinished() { _tasks.value = _tasks.value.filter { it.status != "done" && it.status != "error" } }

    private fun skipFully(input: InputStream, offset: Long) {
        var left = offset
        while (left > 0) {
            val skipped = input.skip(left)
            if (skipped > 0) { left -= skipped; continue }
            if (input.read() < 0) throw ApiException("读取文件时提前到达末尾")
            left--
        }
    }

    private fun readFully(input: InputStream, len: Int): ByteArray {
        val out = ByteArray(len)
        var off = 0
        while (off < len) {
            val n = input.read(out, off, len - off)
            if (n < 0) throw ApiException("读取文件分片失败")
            off += n
        }
        return out
    }
}
