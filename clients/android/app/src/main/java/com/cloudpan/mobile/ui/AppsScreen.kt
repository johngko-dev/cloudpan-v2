package com.cloudpan.mobile.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.ArrowBack
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material.icons.filled.Search
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.cloudpan.mobile.data.ApiClient
import com.cloudpan.mobile.data.CatalogRow
import com.cloudpan.mobile.data.InstalledPackage
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

@Composable
fun AppsScreen(
    installed: List<InstalledPackage>, catalog: List<CatalogRow>, canInstall: Boolean,
    loading: Boolean, error: String, onBack: () -> Unit, onRefresh: () -> Unit,
    onOpen: (InstalledPackage) -> Unit, onReload: () -> Unit
) {
    val scope = rememberCoroutineScope()
    var query by remember { mutableStateOf("") }
    var busyId by remember { mutableStateOf("") }
    var notice by remember { mutableStateOf("") }
    var localRefresh by remember { mutableStateOf(false) }

    val rows = remember(catalog, installed, query) {
        val instMap = installed.associateBy { it.appId }
        val fromCatalog = catalog.map { row ->
            val inst = instMap[row.entry.id]
            when {
                inst != null -> row.copy(installed = true, enabled = inst.enabled, installedVersion = inst.version, updateAvailable = row.updateAvailable || (row.entry.version != inst.version && row.entry.version.isNotBlank()))
                else -> row
            }
        }.toMutableList()
        // 已安装但目录暂未返回的插件仍然可以打开/卸载
        installed.forEach { p ->
            if (fromCatalog.none { it.entry.id == p.appId }) {
                fromCatalog.add(CatalogRow(p.manifest, true, p.version, p.enabled, false))
            }
        }
        fromCatalog.filter { (it.entry.displayName + it.entry.id + it.entry.summary).contains(query, true) }
    }
    val installedById = remember(installed) { installed.associateBy { it.appId } }

    fun runAction(id: String, action: suspend () -> Unit, okMsg: String) {
        if (busyId.isNotBlank()) return
        busyId = id; notice = ""
        scope.launch {
            try {
                withContext(Dispatchers.IO) { action() }
                notice = okMsg
                onReload()
                onRefresh()
            } catch (e: Exception) { notice = "操作失败：${e.message ?: "未知错误"}" }
            finally { busyId = "" }
        }
    }

    Column(Modifier.fillMaxSize().background(MaterialTheme.colorScheme.background).statusBarsPadding()) {
        Row(Modifier.fillMaxWidth().padding(horizontal = 6.dp, vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
            IconButton(onClick = onBack) { Icon(Icons.Default.ArrowBack, null) }
            Column(Modifier.weight(1f)) {
                Text("云应用中心", style = MaterialTheme.typography.titleLarge)
                Text("只展示声明支持 mobile 的应用插件 · ${rows.size} 个", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            IconButton(onClick = onRefresh, enabled = !loading) { Icon(Icons.Default.Refresh, null) }
        }
        OutlinedTextField(
            value = query, onValueChange = { query = it }, modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp),
            singleLine = true, placeholder = { Text("搜索移动应用") }, leadingIcon = { Icon(Icons.Default.Search, null) },
            shape = RoundedCornerShape(18.dp)
        )
        if (!canInstall) {
            Surface(shape = RoundedCornerShape(14.dp), color = Color(255, 159, 67).copy(alpha = 0.14f), modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp)) {
                Text("当前账号不是管理员：可以浏览移动应用并打开已安装插件；安装、更新、卸载需管理员操作。", color = Color(0xFFA66712), style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(11.dp))
            }
        }
        if (error.isNotBlank()) Text(error, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(horizontal = 14.dp, vertical = 4.dp))
        if (notice.isNotBlank()) Text(notice, color = MaterialTheme.colorScheme.primary, style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(horizontal = 14.dp, vertical = 4.dp))
        if (loading && catalog.isEmpty()) Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) { CircularProgressIndicator() }
        LazyColumn(Modifier.weight(1f).padding(horizontal = 12.dp), verticalArrangement = Arrangement.spacedBy(10.dp), contentPadding = PaddingValues(top = 8.dp, bottom = 30.dp)) {
            items(rows, key = { it.entry.id }) { row ->
                val m = row.entry
                val inst = installedById[m.id]
                Card(shape = RoundedCornerShape(20.dp)) {
                    Column(Modifier.fillMaxWidth().padding(14.dp)) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Box(Modifier.size(48.dp).clip(RoundedCornerShape(15.dp)).background(Color(0xFF5B8FFF)), contentAlignment = Alignment.Center) {
                                Text("🧩", fontSize = 23.sp)
                            }
                            Spacer(Modifier.width(11.dp))
                            Column(Modifier.weight(1f)) {
                                Text(m.displayName, fontWeight = FontWeight.Bold, style = MaterialTheme.typography.titleMedium)
                                Text("v${row.installedVersion.ifBlank { m.version }}${if (m.summary.isNotBlank()) " · " + m.summary else ""}", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 2, overflow = TextOverflow.Ellipsis)
                            }
                            Surface(shape = RoundedCornerShape(20.dp), color = if (row.installed) Color(54, 179, 126).copy(alpha = 0.16f) else MaterialTheme.colorScheme.surfaceVariant) {
                                Text(if (!row.installed) "未安装" else if (row.enabled) "已安装" else "已停用", fontSize = 11.sp, fontWeight = FontWeight.Medium, modifier = Modifier.padding(horizontal = 10.dp, vertical = 5.dp), color = if (row.installed) Color(34, 136, 93) else MaterialTheme.colorScheme.onSurfaceVariant)
                            }
                        }
                        if (m.summary.isNotBlank()) { Spacer(Modifier.height(8.dp)); Text(m.summary, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant) }
                        Row(Modifier.padding(top = 6.dp), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                            if (row.updateAvailable) Pill("新版本 v${m.version}", Color(59, 130, 246))
                            if (m.privileged) Pill("高权限插件", Color(138, 85, 224))
                            Pill(if (m.devices.contains("mobile")) "适配手机" else "桌面", Color(54, 179, 126))
                        }
                        Spacer(Modifier.height(10.dp))
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            if (!row.installed) {
                                Button(onClick = { runAction(m.id, { ApiClient.installApp(m.id) }, "已安装「${m.displayName}」，回到桌面即可看到图标") }, enabled = canInstall && busyId.isBlank(), modifier = Modifier.weight(1f)) {
                                    Text(if (busyId == m.id) "正在安装…" else "安装到云手机")
                                }
                            } else {
                                Button(onClick = { inst?.let(onOpen) }, modifier = Modifier.weight(1f)) { Text("打开") }
                                if (row.updateAvailable) OutlinedButton(onClick = { runAction(m.id, { ApiClient.installApp(m.id, m.version) }, "「${m.displayName}」已更新到 v${m.version}") }, enabled = canInstall && busyId.isBlank()) { Text("更新") }
                                OutlinedButton(onClick = {
                                    val enable = !row.enabled
                                    runAction(m.id, { ApiClient.toggleApp(m.id, enable) }, if (enable) "已启用" else "已停用")
                                }, enabled = canInstall && busyId.isBlank()) { Text(if (row.enabled) "停用" else "启用") }
                                OutlinedButton(onClick = { runAction(m.id, { ApiClient.uninstallApp(m.id) }, "已卸载「${m.displayName}」") }, enabled = canInstall && busyId.isBlank(), colors = ButtonDefaults.outlinedButtonColors(contentColor = MaterialTheme.colorScheme.error)) { Text("卸载") }
                            }
                        }
                    }
                }
            }
            if (!loading && rows.isEmpty()) item("empty") {
                Column(Modifier.fillMaxWidth().padding(40.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                    Text("🧩", fontSize = 38.sp)
                    Text("官方应用中心暂未上架移动端插件", style = MaterialTheme.typography.titleMedium)
                    Spacer(Modifier.height(6.dp))
                    Text("管理员在插件 manifest 声明 devices 包含 mobile 后，这里会自动显示并支持安装到云手机。", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
        }
    }
}

@Composable
private fun Pill(text: String, color: Color) {
    Surface(shape = RoundedCornerShape(8.dp), color = color.copy(alpha = 0.13f)) {
        Text(text, fontSize = 11.sp, color = color, modifier = Modifier.padding(horizontal = 7.dp, vertical = 3.dp))
    }
}
