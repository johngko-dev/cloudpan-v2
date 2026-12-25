package com.cloudpan.mobile.ui

import android.app.Activity
import android.content.Context
import android.content.Intent
import android.graphics.Bitmap
import android.graphics.pdf.PdfRenderer
import android.net.Uri
import android.os.ParcelFileDescriptor
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectTransformGestures
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.ArrowBack
import androidx.compose.material.icons.filled.Download
import androidx.compose.material.icons.filled.Edit
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material.icons.filled.Share
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.viewinterop.AndroidView
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.core.content.FileProvider
import coil.compose.AsyncImage
import coil.request.ImageRequest
import com.cloudpan.mobile.data.ApiClient
import com.cloudpan.mobile.data.TransferCoordinator
import androidx.media3.common.MediaItem
import androidx.media3.datasource.DefaultHttpDataSource
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.source.ProgressiveMediaSource
import androidx.media3.ui.PlayerView
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.File
import java.util.zip.ZipInputStream

private enum class PreviewKind { IMAGE, VIDEO, AUDIO, PDF, TEXT, OFFICE, OTHER }

private fun kindOf(name: String): PreviewKind {
    val ext = name.substringAfterLast('.', "").lowercase()
    return when (ext) {
        "jpg", "jpeg", "png", "webp", "gif", "bmp", "heic", "heif", "avif" -> PreviewKind.IMAGE
        "mp4", "webm", "mkv", "mov", "m4v", "3gp", "ts" -> PreviewKind.VIDEO
        "mp3", "flac", "wav", "aac", "ogg", "m4a", "opus" -> PreviewKind.AUDIO
        "pdf" -> PreviewKind.PDF
        "txt", "md", "markdown", "log", "json", "xml", "yml", "yaml", "ini", "conf", "csv", "tsv", "kt", "kts", "java", "go", "ts", "tsx", "js", "jsx", "css", "scss", "html", "htm", "vue", "py", "sh", "bat", "ps1", "sql", "c", "cpp", "h", "rs", "toml", "srt", "vtt", "properties", "gradle" -> PreviewKind.TEXT
        "docx", "xlsx", "pptx" -> PreviewKind.OFFICE
        else -> PreviewKind.OTHER
    }
}

@Composable
fun PreviewScreen(policyId: Long, path: String, name: String, onBack: () -> Unit) {
    val ctx = LocalContext.current
    val scope = rememberCoroutineScope()
    val kind = remember(name) { kindOf(name) }
    val url = remember(policyId, path) { ApiClient.downloadUrl(policyId, path) }
    var refreshing by remember { mutableStateOf(0) }
    var textContent by remember { mutableStateOf("") }
    var originalText by remember { mutableStateOf("") }
    var editing by remember { mutableStateOf(false) }
    var loading by remember { mutableStateOf(kind == PreviewKind.TEXT || kind == PreviewKind.OFFICE || kind == PreviewKind.PDF) }
    var error by remember { mutableStateOf("") }
    var notice by remember { mutableStateOf("") }
    var pdfPages by remember { mutableStateOf<List<Bitmap>>(emptyList()) }
    var officeText by remember { mutableStateOf("") }
    var zoom by remember { mutableStateOf(false) }

    LaunchedEffect(policyId, path, refreshing) {
        error = ""
        when (kind) {
            PreviewKind.TEXT -> {
                loading = true
                try {
                    val content = withContext(Dispatchers.IO) { ApiClient.readText(policyId, path) }
                    textContent = content; originalText = content
                } catch (e: Exception) { error = e.message ?: "读取失败" }
                loading = false
            }
            PreviewKind.OFFICE -> {
                loading = true
                try {
                    officeText = withContext(Dispatchers.IO) {
                        val bytes = ApiClient.downloadBytes(policyId, path)
                        extractOfficeText(bytes, name.substringAfterLast('.', "").lowercase())
                    }
                    if (officeText.isBlank()) officeText = "（文档中没有可提取的文本内容）"
                } catch (e: Exception) { error = e.message ?: "解析 Office 文档失败" }
                loading = false
            }
            PreviewKind.PDF -> {
                loading = true
                try {
                    pdfPages = withContext(Dispatchers.IO) {
                        val bytes = ApiClient.downloadBytes(policyId, path)
                        renderPdf(ctx, bytes)
                    }
                } catch (e: Exception) { error = e.message ?: "PDF 渲染失败" }
                loading = false
            }
            else -> Unit
        }
    }

    fun shareLocal(file: File) {
        runCatching {
            val uri = FileProvider.getUriForFile(ctx, "${ctx.packageName}.files", file)
            val i = Intent(Intent.ACTION_SEND).apply {
                type = ctx.contentResolver.getType(uri) ?: "*/*"
                putExtra(Intent.EXTRA_STREAM, uri)
                addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
            }
            ctx.startActivity(Intent.createChooser(i, "分享或发送给其他应用"))
        }.onFailure { notice = "无法分享：${it.message}" }
    }

    Column(Modifier.fillMaxSize().background(if (kind == PreviewKind.IMAGE || kind == PreviewKind.VIDEO) Color(0xFF0D1117) else MaterialTheme.colorScheme.background).statusBarsPadding()) {
        Row(Modifier.fillMaxWidth().padding(horizontal = 4.dp, vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
            IconButton(onClick = onBack) { Icon(Icons.Default.ArrowBack, null, tint = if (kind == PreviewKind.IMAGE || kind == PreviewKind.VIDEO) Color.White else MaterialTheme.colorScheme.onSurface) }
            Column(Modifier.weight(1f)) {
                Text(name, color = if (kind == PreviewKind.IMAGE || kind == PreviewKind.VIDEO) Color.White else MaterialTheme.colorScheme.onSurface, maxLines = 1, style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.SemiBold)
                Text(kindLabel(kind), color = Color(0xFF9AA7BD), style = MaterialTheme.typography.bodySmall)
            }
            if (kind == PreviewKind.TEXT) IconButton(onClick = { editing = !editing }) { Icon(Icons.Default.Edit, null, tint = if (editing) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurface) }
            if (kind != PreviewKind.TEXT) IconButton(onClick = { refreshing++ }) { Icon(Icons.Default.Refresh, null, tint = if (kind == PreviewKind.IMAGE || kind == PreviewKind.VIDEO) Color.White else MaterialTheme.colorScheme.onSurface) }
            IconButton(onClick = { TransferCoordinator.enqueueDownload(ctx, policyId, path, name) { f -> shareLocal(f) }; notice = "已加入下载队列，完成后会自动弹出分享面板" }) {
                Icon(Icons.Default.Download, null, tint = if (kind == PreviewKind.IMAGE || kind == PreviewKind.VIDEO) Color.White else MaterialTheme.colorScheme.onSurface)
            }
        }
        if (notice.isNotBlank()) {
            Surface(color = MaterialTheme.colorScheme.primary.copy(alpha = 0.14f)) { Text(notice, modifier = Modifier.fillMaxWidth().padding(10.dp), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.primary) }
        }
        if (error.isNotBlank()) {
            Column(Modifier.fillMaxSize(), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.Center) {
                Text("⚠️", fontSize = 30.sp, textAlign = TextAlign.Center)
                Text(error, color = Color(255, 138, 138), modifier = Modifier.padding(20.dp), textAlign = TextAlign.Center)
                Button(onClick = { refreshing++ }) { Text("重试") }
            }
            return@Column
        }
        when (kind) {
            PreviewKind.IMAGE -> {
                var scale by remember { mutableStateOf(1f) }
                Box(Modifier.fillMaxSize().clipToBounds().pointerInput(Unit) {
                    detectTransformGestures { _, pan, z, _ ->
                        scale = (scale * z).coerceIn(1f, 5f)
                        if (scale > 1f) Unit
                    }
                }, contentAlignment = Alignment.Center) {
                    AsyncImage(
                        model = ImageRequest.Builder(ctx).data(url).addHeader("Authorization", "Bearer ${ApiClient.token()}").crossfade(true).build(),
                        contentDescription = name, contentScale = ContentScale.Fit,
                        modifier = Modifier.fillMaxSize().graphicsLayer(scaleX = scale, scaleY = scale)
                    )
                    if (scale > 1f) Surface(modifier = Modifier.align(Alignment.BottomCenter).padding(18.dp), shape = RoundedCornerShape(20.dp), color = Color.Black.copy(alpha = 0.55f)) {
                        Text("双指缩放 ${"%.1f".format(scale)}x", color = Color.White, modifier = Modifier.padding(horizontal = 12.dp, vertical = 6.dp), style = MaterialTheme.typography.bodySmall)
                    }
                }
            }
            PreviewKind.VIDEO, PreviewKind.AUDIO -> {
                val exo = remember(policyId, path) {
                    val u = ApiClient.downloadUrl(policyId, path)
                    val token = ApiClient.token()
                    val headers = mapOf("Authorization" to "Bearer $token")
                    val factory = DefaultHttpDataSource.Factory().setDefaultRequestProperties(headers).setAllowCrossProtocolRedirects(true)
                    val media = ProgressiveMediaSource.Factory(factory).createMediaSource(MediaItem.fromUri(u))
                    ExoPlayer.Builder(ctx).build().apply { setMediaSource(media); prepare(); playWhenReady = true }
                }
                if (kind == PreviewKind.AUDIO) {
                    Column(Modifier.fillMaxSize().padding(24.dp), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.Center) {
                        Text("🎵", fontSize = 64.sp)
                        Text(name, color = Color.White, style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.Bold, textAlign = TextAlign.Center)
                        Spacer(Modifier.height(22.dp))
                        AndroidView(factory = { c -> PlayerView(c).apply { player = exo; useController = true } }, modifier = Modifier.fillMaxWidth().height(92.dp))
                    }
                } else {
                    AndroidView(factory = { c -> PlayerView(c).apply { player = exo; useController = true; keepScreenOn = true } }, modifier = Modifier.fillMaxSize())
                }
                DisposableEffect(exo) { onDispose { exo.release() } }
            }
            PreviewKind.PDF -> {
                if (loading) CenterSpinner("正在渲染 PDF…")
                else LazyColumn(Modifier.fillMaxSize().padding(horizontal = 10.dp), verticalArrangement = Arrangement.spacedBy(8.dp), contentPadding = PaddingValues(bottom = 24.dp)) {
                    itemsIndexed(pdfPages) { i, bmp ->
                        Column(Modifier.fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally) {
                            Image(bmp.asImageBitmap(), contentDescription = "第 ${i + 1} 页", modifier = Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp)), contentScale = ContentScale.FillWidth)
                            Text("第 ${i + 1} / ${pdfPages.size} 页", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(4.dp))
                        }
                    }
                }
            }
            PreviewKind.OFFICE -> {
                if (loading) CenterSpinner("正在提取 Office 文本…")
                else LazyColumn(Modifier.fillMaxSize().padding(horizontal = 14.dp), contentPadding = PaddingValues(bottom = 30.dp)) {
                    item {
                        Surface(shape = RoundedCornerShape(14.dp), color = MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.5f), modifier = Modifier.padding(vertical = 8.dp)) {
                            Text("手机端以只读文本方式在线解析 Office 文档；保留排版请下载后使用 WPS/Word 打开，或管理员安装移动端 Office 插件。", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(12.dp))
                        }
                    }
                    item { Text(officeText, style = MaterialTheme.typography.bodyMedium, lineHeight = 24.sp) }
                }
            }
            PreviewKind.TEXT -> {
                if (loading) CenterSpinner("正在读取文本…")
                else Column(Modifier.fillMaxSize().padding(horizontal = 10.dp)) {
                    if (editing) {
                        Row(Modifier.fillMaxWidth().padding(bottom = 6.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            Button(onClick = {
                                val content = textContent
                                scope.launch {
                                    try {
                                        withContext(Dispatchers.IO) { ApiClient.writeText(policyId, path, content) }
                                        originalText = content; editing = false; notice = "已保存到云端"
                                    } catch (e: Exception) { error = e.message ?: "保存失败" }
                                }
                            }, modifier = Modifier.weight(1f)) { Text("保存") }
                            OutlinedButton(onClick = { textContent = originalText; editing = false }, modifier = Modifier.weight(1f)) { Text("取消") }
                        }
                    }
                    OutlinedTextField(
                        value = textContent, onValueChange = { if (editing) textContent = it },
                        modifier = Modifier.fillMaxSize().padding(bottom = 12.dp), readOnly = !editing,
                        textStyle = MaterialTheme.typography.bodyMedium.copy(fontFamily = FontFamily.Monospace, lineHeight = 22.sp),
                        shape = RoundedCornerShape(12.dp)
                    )
                }
            }
            PreviewKind.OTHER -> Column(Modifier.fillMaxSize().padding(28.dp), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.Center) {
                Text("📦", fontSize = 58.sp)
                Spacer(Modifier.height(10.dp))
                Text("这个文件类型暂不支持在线预览", style = MaterialTheme.typography.titleMedium)
                Spacer(Modifier.height(6.dp))
                Text("可以加入下载队列保存到手机后用第三方应用打开或分享。", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.Center)
                Spacer(Modifier.height(18.dp))
                Button(onClick = { TransferCoordinator.enqueueDownload(ctx, policyId, path, name) { f -> shareLocal(f) }; notice = "已加入下载队列" }) { Icon(Icons.Default.Download, null); Spacer(Modifier.width(6.dp)); Text("下载并打开方式") }
                if (notice.isNotBlank()) Text(notice, color = MaterialTheme.colorScheme.primary, modifier = Modifier.padding(top = 12.dp), style = MaterialTheme.typography.bodySmall)
            }
        }
    }
}

private fun kindLabel(k: PreviewKind) = when (k) {
    PreviewKind.IMAGE -> "图片 · 双指缩放"
    PreviewKind.VIDEO -> "视频 · 在线播放"
    PreviewKind.AUDIO -> "音频 · 在线播放"
    PreviewKind.PDF -> "PDF · 分页渲染"
    PreviewKind.TEXT -> "文本 · 可在线编辑"
    PreviewKind.OFFICE -> "Office 文档 · 在线文本解析"
    PreviewKind.OTHER -> "文件"
}

@Composable
private fun CenterSpinner(text: String) {
    Column(Modifier.fillMaxSize(), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.Center) {
        CircularProgressIndicator(); Spacer(Modifier.height(12.dp)); Text(text, color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

private fun renderPdf(ctx: Context, bytes: ByteArray): List<Bitmap> {
    val file = File(ctx.cacheDir, "preview-${System.nanoTime()}.pdf")
    file.writeBytes(bytes)
    val out = mutableListOf<Bitmap>()
    val fd: ParcelFileDescriptor = ParcelFileDescriptor.open(file, ParcelFileDescriptor.MODE_READ_ONLY)
    try {
        PdfRenderer(fd).use { renderer ->
            val count = minOf(renderer.pageCount, 80)
            for (i in 0 until count) {
                renderer.openPage(i).use { page ->
                    val scale = 2f
                    val w = (page.width * scale).toInt().coerceIn(400, 2400)
                    val h = (page.height * scale).toInt().coerceIn(400, 3200)
                    val bmp = Bitmap.createBitmap(w, h, Bitmap.Config.ARGB_8888)
                    bmp.eraseColor(android.graphics.Color.WHITE)
                    page.render(bmp, null, null, PdfRenderer.Page.RENDER_MODE_FOR_DISPLAY)
                    out.add(bmp)
                }
            }
        }
    } finally {
        fd.close()
        file.delete()
    }
    return out
}

private fun extractOfficeText(bytes: ByteArray, ext: String): String {
    val sb = StringBuilder()
    ZipInputStream(bytes.inputStream()).use { zip ->
        var entry = zip.nextEntry
        while (entry != null) {
            val n = entry.name
            val wanted = when (ext) {
                "docx" -> n == "word/document.xml"
                "pptx" -> n.startsWith("ppt/slides/slide") && n.endsWith(".xml")
                "xlsx" -> n == "xl/sharedStrings.xml" || (n.startsWith("xl/worksheets/sheet") && n.endsWith(".xml"))
                else -> false
            }
            if (wanted) {
                val xml = zip.readBytes().toString(Charsets.UTF_8)
                if (ext == "docx") {
                    Regex("<w:p[ >].*?</w:p>", RegexOption.DOT_MATCHES_ALL).findAll(xml).forEach { m ->
                        val text = Regex("<w:t[^>]*>(.*?)</w:t>", RegexOption.DOT_MATCHES_ALL).findAll(m.value).joinToString("") { it.groupValues[1] }
                        if (text.isNotBlank()) sb.append(xmlUnescape(text)).append('\n')
                    }
                } else if (ext == "pptx") {
                    sb.append("—— ${n.substringAfter("slide").substringBefore(".xml")} ——\n")
                    Regex("<a:t[^>]*>(.*?)</a:t>", RegexOption.DOT_MATCHES_ALL).findAll(xml).forEach { sb.append(xmlUnescape(it.groupValues[1])).append(' ') }
                    sb.append("\n\n")
                } else if (n == "xl/sharedStrings.xml") {
                    Regex("<t[^>]*>(.*?)</t>", RegexOption.DOT_MATCHES_ALL).findAll(xml).forEach { sb.append(xmlUnescape(it.groupValues[1])).append(" | ") }
                    sb.append('\n')
                } else {
                    sb.append("[${n.substringAfterLast('/').substringBefore('.')}]\n")
                    Regex("<v>(.*?)</v>").findAll(xml).forEach { sb.append(it.groupValues[1]).append("  ") }
                    sb.append('\n')
                }
            }
            entry = zip.nextEntry
        }
    }
    return sb.toString().replace(Regex("\n{3,}"), "\n\n").trim()
}

private fun xmlUnescape(s: String): String = s.replace("&amp;", "&").replace("&lt;", "<").replace("&gt;", ">").replace("&quot;", "\"").replace("&apos;", "'")

