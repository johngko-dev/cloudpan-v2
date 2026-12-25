@file:OptIn(androidx.compose.material3.ExperimentalMaterial3Api::class, androidx.compose.foundation.ExperimentalFoundationApi::class)
package com.cloudpan.mobile.ui

import android.content.Context
import android.net.Uri
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.cloudpan.mobile.data.ApiClient
import com.cloudpan.mobile.data.FileItem
import com.cloudpan.mobile.data.Policy
import com.cloudpan.mobile.data.TransferCoordinator
import com.cloudpan.mobile.data.TransferState
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

@Composable
fun FilesScreen(onBack: () -> Unit, onOpen: (Long, String, String) -> Unit) {
    val ctx = LocalContext.current
    val scope = rememberCoroutineScope()
    var policies by remember { mutableStateOf<List<Policy>>(emptyList()) }
    var policy by remember { mutableStateOf<Policy?>(null) }
    var path by remember { mutableStateOf("/") }
    var items by remember { mutableStateOf<List<FileItem>>(emptyList()) }
    var loading by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf("") }
    var query by remember { mutableStateOf("") }
    var selecting by remember { mutableStateOf(false) }
    var selected by remember { mutableStateOf(setOf<String>()) }
    var showPolicyPicker by remember { mutableStateOf(false) }
    var renameTarget by remember { mutableStateOf<FileItem?>(null) }
    var renameText by remember { mutableStateOf("") }
    var mkdirOpen by remember { mutableStateOf(false) }
    var mkdirName by remember { mutableStateOf("") }
    var sortByTime by remember { mutableStateOf(false) }
    val transfers by TransferCoordinator.tasks.collectAsState()

    val pickFiles = rememberLauncherForActivityResult(ActivityResultContracts.OpenMultipleDocuments()) { uris: List<Uri> ->
        val p = policy ?: return@rememberLauncherForActivityResult
        for (u in uris) {
            runCatching { ctx.contentResolver.takePersistableUriPermission(u, android.content.Intent.FLAG_GRANT_READ_URI_PERMISSION) }
            TransferCoordinator.enqueueUpload(ctx, p.id, path, u)
        }
    }

    suspend fun loadList() {
        val p = policy ?: return
        loading = true; error = ""
        try { items = withContext(Dispatchers.IO) { ApiClient.listFiles(p.id, path) } }
        catch (e: Exception) { error = e.message ?: "目录加载失败" }
        finally { loading = false }
    }

    LaunchedEffect(Unit) {
        try {
            policies = withContext(Dispatchers.IO) { ApiClient.policies() }
            policy = policies.firstOrNull { it.type == "local" } ?: policies.firstOrNull()
        } catch (e: Exception) { error = e.message ?: "无法加载存储策略" }
    }
    LaunchedEffect(policy, path) { loadList() }

    Column(Modifier.fillMaxSize().background(MaterialTheme.colorScheme.background).statusBarsPadding()) {
        Row(Modifier.fillMaxWidth().padding(horizontal = 6.dp, vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
            IconButton(onClick = onBack) { Icon(Icons.Default.ArrowBack, null) }
            Column(Modifier.weight(1f)) {
                Text(if (selecting) "已选 ${selected.size} 项" else policy?.name ?: "文件", style = MaterialTheme.typography.titleMedium, maxLines = 1)
                Text(if (path == "/") "根目录" else path, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
            if (selecting) {
                IconButton(onClick = { selecting = false; selected = emptySet() }) { Icon(Icons.Default.Close, null) }
            } else {
                IconButton(onClick = { showPolicyPicker = true }) { Text("☰", fontSize = 20.sp) }
                IconButton(onClick = {
                    selecting = true
                    val sel = selected.toMutableSet()
                    if (sel.isEmpty()) items.forEach { sel.add(it.path) } else sel.clear()
                    selected = sel
                }) { Text("✓", fontSize = 18.sp, fontWeight = FontWeight.Bold) }
            }
        }

        if (policies.size > 1 && policy != null && !selecting) {
            Row(Modifier.padding(horizontal = 12.dp).horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                policies.forEach { p ->
                    FilterChip(selected = p.id == policy?.id, onClick = { policy = p; path = "/"; selected = emptySet() }, label = { Text(p.name) })
                }
            }
        }

        OutlinedTextField(
            value = query, onValueChange = { query = it }, modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 6.dp),
            singleLine = true, placeholder = { Text("在当前目录搜索") }, leadingIcon = { Icon(Icons.Default.Search, null) },
            shape = RoundedCornerShape(18.dp)
        )

        val activeUploads = transfers.filter { it.status == "uploading" || it.status == "queued" || it.status == "error" || it.status == "done" }.take(3)
        if (activeUploads.isNotEmpty()) {
            Column(Modifier.padding(horizontal = 12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                activeUploads.forEach { t -> TransferRow(t) }
            }
        }

        Row(Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
            Text("${items.size} 个项目", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.weight(1f))
            TextButton(onClick = { sortByTime = !sortByTime }) { Text(if (sortByTime) "按时间排序" else "按名称排序") }
        }

        if (error.isNotBlank()) {
            Surface(shape = RoundedCornerShape(14.dp), color = MaterialTheme.colorScheme.error.copy(alpha = 0.1f), modifier = Modifier.padding(horizontal = 12.dp)) {
                Row(Modifier.fillMaxWidth().padding(12.dp), verticalAlignment = Alignment.CenterVertically) {
                    Text(error, color = MaterialTheme.colorScheme.error, modifier = Modifier.weight(1f), style = MaterialTheme.typography.bodySmall)
                    TextButton(onClick = { scope.launch { loadList() } }) { Text("重试") }
                }
            }
        }

        val visible = remember(items, query, sortByTime) {
            val list = if (query.isBlank()) items else items.filter { it.name.contains(query, true) }
            list.sortedWith(if (sortByTime) compareByDescending<FileItem> { it.isDir }.thenByDescending { it.modTime } else compareByDescending<FileItem> { it.isDir }.thenBy { it.name.lowercase() })
        }
        if (loading && items.isEmpty()) {
            Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) { CircularProgressIndicator() }
        } else {
            LazyColumn(Modifier.weight(1f).padding(horizontal = 10.dp), verticalArrangement = Arrangement.spacedBy(2.dp), contentPadding = PaddingValues(bottom = 90.dp)) {
                if (path != "/") {
                    item("up") {
                        Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).clickable { path = path.substringBeforeLast('/').ifBlank { "/" } }.padding(10.dp), verticalAlignment = Alignment.CenterVertically) {
                            Icon(Icons.Default.ArrowBack, null, tint = MaterialTheme.colorScheme.primary)
                            Spacer(Modifier.width(12.dp)); Text("返回上级目录", fontWeight = FontWeight.Medium)
                        }
                    }
                }
                items(visible, key = { it.path }) { f ->
                    val checked = selected.contains(f.path)
                    Row(
                        Modifier.fillMaxWidth().clip(RoundedCornerShape(14.dp))
                            .background(if (checked) MaterialTheme.colorScheme.primary.copy(alpha = 0.12f) else Color.Transparent)
                            .combinedClickable(
                                onClick = {
                                    if (selecting) selected = if (checked) selected - f.path else selected + f.path
                                    else if (f.isDir) { path = f.path; selected = emptySet() }
                                    else onOpen(policy!!.id, f.path, f.name)
                                },
                                onLongClick = {
                                    selecting = true
                                    if (f.isDir && path != f.path) { path = f.path; selected = emptySet(); scope.launch { loadList() } }
                                    else selected = selected + f.path
                                }
                            ).padding(horizontal = 8.dp, vertical = 10.dp),
                        verticalAlignment = Alignment.CenterVertically
                    ) {
                        if (selecting) {
                            Checkbox(checked = checked, onCheckedChange = { selected = if (checked) selected - f.path else selected + f.path })
                        }
                        Box(Modifier.size(42.dp).clip(RoundedCornerShape(12.dp)).background(fileTint(f)), contentAlignment = Alignment.Center) {
                            Text(fileGlyph(f), fontSize = 20.sp)
                        }
                        Spacer(Modifier.width(11.dp))
                        Column(Modifier.weight(1f)) {
                            Text(f.name, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            Text(if (f.isDir) "文件夹" else ApiClient.formatBytes(f.size), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                        IconButton(onClick = {
                            if (f.isDir) { path = f.path; scope.launch { loadList() } } else onOpen(policy!!.id, f.path, f.name)
                        }) { Icon(Icons.Default.KeyboardArrowRight, null) }
                    }
                }
                if (!loading && visible.isEmpty()) item("empty") {
                    Column(Modifier.fillMaxWidth().padding(50.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                        Text("📂", fontSize = 38.sp)
                        Text(if (query.isBlank()) "这个文件夹还是空的" else "没有匹配的文件", color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                }
            }
        }

        // 底部操作条
        Surface(tonalElevation = 2.dp, color = MaterialTheme.colorScheme.surface) {
            Row(Modifier.fillMaxWidth().navigationBarsPadding().padding(horizontal = 8.dp, vertical = 6.dp), horizontalArrangement = Arrangement.SpaceEvenly) {
                if (selecting) {
                    FileAction("下载", Icons.Default.Download, enabled = selected.size == 1) {
                        val f = items.firstOrNull { it.path == selected.first() }
                        if (f != null && !f.isDir) TransferCoordinator.enqueueDownload(ctx, policy!!.id, f.path, f.name)
                    }
                    FileAction("重命名", Icons.Default.Edit, enabled = selected.size == 1) {
                        val f = items.firstOrNull { it.path == selected.first() }
                        if (f != null) { renameTarget = f; renameText = f.name }
                    }
                    FileAction("删除", Icons.Default.Delete, tint = MaterialTheme.colorScheme.error, enabled = selected.isNotEmpty()) {
                        val p = policy ?: return@FileAction
                        scope.launch {
                            try { withContext(Dispatchers.IO) { ApiClient.delete(p.id, selected.toList()) }; selected = emptySet(); selecting = false; loadList() }
                            catch (e: Exception) { error = e.message ?: "删除失败" }
                        }
                    }
                } else {
                    FileAction("上传", Icons.Default.Upload, enabled = policy?.uploadCapable != false) { pickFiles.launch(arrayOf("*/*")) }
                    FileAction("新建文件夹", Icons.Default.Add, enabled = policy?.uploadCapable != false) { mkdirOpen = true; mkdirName = "" }
                    FileAction("刷新", Icons.Default.Refresh) { scope.launch { loadList() } }
                }
            }
        }
    }

    if (showPolicyPicker) {
        AlertDialog(onDismissRequest = { showPolicyPicker = false }, title = { Text("选择存储位置") }, text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                policies.forEach { p ->
                    Surface(onClick = { policy = p; path = "/"; showPolicyPicker = false }, shape = RoundedCornerShape(14.dp), tonalElevation = 1.dp) {
                        Row(Modifier.fillMaxWidth().padding(12.dp), verticalAlignment = Alignment.CenterVertically) {
                            Column(Modifier.weight(1f)) { Text(p.name, fontWeight = FontWeight.Medium); Text("${p.letter}: · ${p.type}", style = MaterialTheme.typography.bodySmall) }
                            if (p.id == policy?.id) Icon(Icons.Default.Check, null, tint = MaterialTheme.colorScheme.primary)
                        }
                    }
                }
            }
        }, confirmButton = { TextButton(onClick = { showPolicyPicker = false }) { Text("关闭") } })
    }
    if (mkdirOpen) {
        AlertDialog(onDismissRequest = { mkdirOpen = false }, title = { Text("新建文件夹") }, text = {
            OutlinedTextField(value = mkdirName, onValueChange = { mkdirName = it }, singleLine = true, label = { Text("文件夹名称") })
        }, confirmButton = {
            TextButton(enabled = mkdirName.isNotBlank(), onClick = {
                val p = policy ?: return@TextButton
                val n = mkdirName.trim(); mkdirOpen = false
                scope.launch { try { withContext(Dispatchers.IO) { ApiClient.mkdir(p.id, path, n) }; loadList() } catch (e: Exception) { error = e.message ?: "新建失败" } }
            }) { Text("创建") }
        }, dismissButton = { TextButton(onClick = { mkdirOpen = false }) { Text("取消") } })
    }
    renameTarget?.let { target ->
        AlertDialog(onDismissRequest = { renameTarget = null }, title = { Text("重命名") }, text = {
            OutlinedTextField(value = renameText, onValueChange = { renameText = it }, singleLine = true, label = { Text("新名称") })
        }, confirmButton = {
            TextButton(enabled = renameText.isNotBlank(), onClick = {
                val p = policy ?: return@TextButton
                val n = renameText.trim(); renameTarget = null
                scope.launch { try { withContext(Dispatchers.IO) { ApiClient.rename(p.id, target.path, n) }; selected = emptySet(); selecting = false; loadList() } catch (e: Exception) { error = e.message ?: "重命名失败" } }
            }) { Text("保存") }
        }, dismissButton = { TextButton(onClick = { renameTarget = null }) { Text("取消") } })
    }
}

@Composable
private fun TransferRow(t: TransferState) {
    Surface(shape = RoundedCornerShape(14.dp), color = MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.55f)) {
        Column(Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 8.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(if (t.kind == "upload") "⬆" else "⬇", modifier = Modifier.padding(end = 6.dp))
                Text(t.name, style = MaterialTheme.typography.bodySmall, modifier = Modifier.weight(1f), maxLines = 1, overflow = TextOverflow.Ellipsis)
                Text(when (t.status) { "done" -> "完成"; "error" -> "失败"; "queued" -> "排队中"; else -> "${t.progress}%" }, style = MaterialTheme.typography.bodySmall, color = if (t.status == "error") MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.primary)
            }
            LinearProgressIndicator(progress = { if (t.status == "done") 1f else t.progress / 100f }, modifier = Modifier.fillMaxWidth().padding(top = 6.dp))
            if (t.status == "error") Text(t.message, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.error, maxLines = 2)
        }
    }
}

@Composable
private fun FileAction(label: String, icon: androidx.compose.ui.graphics.vector.ImageVector, enabled: Boolean = true, tint: Color = MaterialTheme.colorScheme.onSurface, onClick: () -> Unit) {
    TextButton(onClick = onClick, enabled = enabled, colors = ButtonDefaults.textButtonColors(contentColor = tint)) {
        Column(horizontalAlignment = Alignment.CenterHorizontally) {
            Icon(icon, label, modifier = Modifier.size(21.dp)); Text(label, fontSize = 11.sp)
        }
    }
}

private fun fileGlyph(f: FileItem): String {
    if (f.isDir) return "📁"
    return when (f.extLower) {
        "jpg", "jpeg", "png", "webp", "gif", "bmp", "heic" -> "🖼"
        "mp4", "mkv", "webm", "mov", "avi" -> "🎬"
        "mp3", "flac", "wav", "aac", "ogg", "m4a" -> "🎵"
        "pdf" -> "📕"
        "txt", "md", "log", "json", "xml", "yml", "yaml", "kt", "go", "ts", "js", "css", "html", "py", "sh" -> "📄"
        "doc", "docx", "xls", "xlsx", "ppt", "pptx" -> "📊"
        else -> "📦"
    }
}

private fun fileTint(f: FileItem): Color {
    if (f.isDir) return Color(255, 179, 71).copy(alpha = 0.18f)
    return when (f.extLower) {
        "jpg", "jpeg", "png", "webp", "gif", "bmp", "heic" -> Color(90, 150, 255).copy(alpha = 0.16f)
        "mp4", "mkv", "webm", "mov", "avi" -> Color(166, 107, 255).copy(alpha = 0.16f)
        "mp3", "flac", "wav", "aac", "ogg", "m4a" -> Color(54, 179, 126).copy(alpha = 0.16f)
        "pdf" -> Color(240, 90, 126).copy(alpha = 0.16f)
        else -> Color(120, 135, 170).copy(alpha = 0.15f)
    }
}

