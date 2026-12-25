@file:OptIn(androidx.compose.foundation.ExperimentalFoundationApi::class)
package com.cloudpan.mobile.ui

import android.content.Context
import android.content.Intent
import android.os.Build
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.cloudpan.mobile.PluginActivity
import com.cloudpan.mobile.data.ApiClient
import com.cloudpan.mobile.data.AppEntry
import com.cloudpan.mobile.data.CatalogRow
import com.cloudpan.mobile.data.InstalledPackage
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

private sealed interface Panel {
    data object Home : Panel
    data object Files : Panel
    data object Tasks : Panel
    data object Settings : Panel
    data object Apps : Panel
    data object Recents : Panel
    data class Preview(val policyId: Long, val path: String, val name: String) : Panel
}

@Composable
fun HomeScreen(onLogout: () -> Unit) {
    val ctx = LocalContext.current
    val scope = rememberCoroutineScope()
    var panel by remember { mutableStateOf<Panel>(Panel.Home) }
    var installed by remember { mutableStateOf<List<InstalledPackage>>(emptyList()) }
    var catalog by remember { mutableStateOf<List<CatalogRow>>(emptyList()) }
    var canInstall by remember { mutableStateOf(false) }
    var catalogError by remember { mutableStateOf("") }
    var loadingApps by remember { mutableStateOf(false) }
    var drawer by remember { mutableStateOf(false) }
    var control by remember { mutableStateOf(false) }
    var search by remember { mutableStateOf("") }
    val systemDark = isSystemInDarkTheme()
    var darkMode by remember { mutableStateOf(systemDark) }
    var order by remember { mutableStateOf(loadOrder(ctx)) }
    var recent by remember { mutableStateOf(listOf<AppEntry>()) }

    val coreApps = remember {
        listOf(
            AppEntry("files", "文件", "folder", "core", "浏览、上传、下载和在线打开云盘文件"),
            AppEntry("tasks", "传输", "transfer", "core", "上传下载任务与最近使用"),
            AppEntry("appcenter", "应用中心", "store", "core", "安装适配手机云端的应用插件"),
            AppEntry("settings", "设置", "settings", "core", "账户、网络、外观与本地缓存")
        )
    }
    val pluginApps = installed.map { p ->
        AppEntry(p.appId, p.manifest.displayName, p.appId, "plugin", p.manifest.summary)
    }
    val allApps = (coreApps + pluginApps).distinctBy { it.id }
    val ordered = remember(allApps, order) {
        allApps.sortedBy { a -> order.indexOf(a.id).let { if (it < 0) 999 else it } }
    }
    val updates = remember(catalog) { catalog.filter { it.updateAvailable }.map { it.entry.id }.toSet() }

    suspend fun refreshApps(showSpinner: Boolean = true) {
        if (showSpinner) loadingApps = true
        try {
            val res = withContext(Dispatchers.IO) {
                val ins = ApiClient.installedPackages()
                val cat = runCatching { ApiClient.mobileCatalog(false) }.getOrNull()
                Triple(ins, cat, null as String?)
            }
            installed = res.first
            val cat = res.second
            if (cat != null) {
                catalog = cat.rows; canInstall = cat.canInstall; catalogError = ""
            } else if (ApiClient.user?.isAdmin == true) catalogError = "应用目录获取失败，请检查网络后重试"
        } catch (e: Exception) { catalogError = e.message ?: "应用列表加载失败" }
        finally { loadingApps = false }
    }

    LaunchedEffect(Unit) {
        refreshApps(false)
        runCatching { withContext(Dispatchers.IO) { ApiClient.loadMe() } }
    }
    LaunchedEffect(darkMode) { /* 主题由 MainActivity 根据返回值驱动，这里保留本地开关状态 */ }

    val launch: (AppEntry) -> Unit = { app ->
        drawer = false
        if (recent.none { it.id == app.id }) recent = listOf(app) + recent.take(5)
        when (app.id) {
            "files" -> panel = Panel.Files
            "tasks" -> panel = Panel.Tasks
            "settings" -> panel = Panel.Settings
            "appcenter" -> panel = Panel.Apps
            else -> {
                val intent = Intent(ctx, PluginActivity::class.java).putExtra("appId", app.id).putExtra("appName", app.name)
                ctx.startActivity(intent)
            }
        }
    }

    Box(
        Modifier.fillMaxSize().background(
            Brush.linearGradient(
                if (darkMode) listOf(Color(0xFF0A1026), Color(0xFF15173A), Color(0xFF1C1240))
                else listOf(Color(0xFF2748C8), Color(0xFF5A4ED8), Color(0xFF8B49C8))
            )
        )
    ) {
        when (val p = panel) {
            Panel.Home -> {
                Column(Modifier.fillMaxSize().statusBarsPadding().padding(horizontal = 18.dp)) {
                    Spacer(Modifier.height(10.dp))
                    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                        Column(Modifier.weight(1f)) {
                            Text(greeting(), color = Color.White, fontSize = 23.sp, fontWeight = FontWeight.Bold)
                            Text(
                                "${ApiClient.site.siteName} · ${ApiClient.user?.displayName.orEmpty()} · ${java.text.SimpleDateFormat("M月d日 EEE", java.util.Locale.CHINA).format(java.util.Date())}",
                                color = Color.White.copy(alpha = 0.72f), style = MaterialTheme.typography.bodySmall
                            )
                        }
                        IconButton(
                            onClick = { control = true },
                            modifier = Modifier.size(42.dp).clip(CircleShape).background(Color.White.copy(alpha = 0.18f))
                        ) { Text(ApiClient.user?.displayName?.take(1) ?: "C", color = Color.White, fontWeight = FontWeight.Bold) }
                    }
                    Spacer(Modifier.height(14.dp))
                    Surface(
                        onClick = { drawer = true }, shape = RoundedCornerShape(22.dp),
                        color = Color.White.copy(alpha = 0.17f), modifier = Modifier.fillMaxWidth().height(42.dp)
                    ) {
                        Row(Modifier.padding(horizontal = 15.dp), verticalAlignment = Alignment.CenterVertically) {
                            Icon(Icons.Default.Search, null, tint = Color.White.copy(alpha = 0.85f), modifier = Modifier.size(18.dp))
                            Spacer(Modifier.width(8.dp))
                            Text("搜索应用与云文件", color = Color.White.copy(alpha = 0.82f), style = MaterialTheme.typography.bodyMedium)
                        }
                    }
                    Spacer(Modifier.height(20.dp))
                    LazyVerticalGrid(
                        columns = GridCells.Fixed(4), modifier = Modifier.weight(1f),
                        verticalArrangement = Arrangement.spacedBy(18.dp), horizontalArrangement = Arrangement.spacedBy(8.dp),
                        contentPadding = PaddingValues(bottom = 110.dp)
                    ) {
                        items(ordered, key = { it.id }) { app ->
                            AppTile(app, updates.contains(app.id)) {
                                if (app.isCore && app.id != "appcenter") launch(app) else launch(app)
                            }
                        }
                    }
                }
                // 底部固定 Dock：文件、最近/传输、设置、更多（相册插件安装后才出现）
                Row(
                    Modifier.align(Alignment.BottomCenter).navigationBarsPadding().padding(horizontal = 14.dp, vertical = 10.dp)
                        .fillMaxWidth().height(72.dp).clip(RoundedCornerShape(28.dp)).background(Color(20, 28, 62).copy(alpha = 0.58f))
                        .padding(horizontal = 8.dp),
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    val gallery = pluginApps.firstOrNull { Regex("photo|gallery|album|picasa|相册", RegexOption.IGNORE_CASE).containsMatchIn(it.id + it.name) }
                    val dock = buildList {
                        add(coreApps.first { it.id == "files" })
                        add(coreApps.first { it.id == "tasks" })
                        if (gallery != null) add(gallery)
                        add(coreApps.first { it.id == "settings" })
                    }
                    dock.forEach { a -> DockItem(a, Modifier.weight(1f)) { launch(a) } }
                    DockItem(AppEntry("more", "更多", "more"), Modifier.weight(1f)) { drawer = true }
                }
            }
            Panel.Files -> FilesScreen(onBack = { panel = Panel.Home }, onOpen = { pid, path, name -> panel = Panel.Preview(pid, path, name) })
            Panel.Tasks -> RecentsAndTransfersPanel(onBack = { panel = Panel.Home }, recent = recent, onOpen = launch)
            Panel.Settings -> SettingsPanel(
                dark = darkMode, onToggleDark = { darkMode = !darkMode },
                onBack = { panel = Panel.Home },
                onLogout = { ApiClient.logout(); ApiClient.clearSession(ctx); onLogout() },
                onRefresh = { scope.launch { refreshApps() } }
            )
            Panel.Apps -> AppsScreen(
                installed = installed, catalog = catalog, canInstall = canInstall, loading = loadingApps, error = catalogError,
                onBack = { panel = Panel.Home }, onRefresh = { scope.launch { refreshApps() } },
                onOpen = { launch(AppEntry(it.appId, it.manifest.displayName, it.appId, "plugin")) },
                onReload = { scope.launch { refreshApps(false) } }
            )
            Panel.Recents -> RecentsPanel(
                recent = recent, onBack = { panel = Panel.Home },
                onOpen = launch
            )
            is Panel.Preview -> PreviewScreen(policyId = p.policyId, path = p.path, name = p.name, onBack = { panel = Panel.Files })
        }

        if (drawer) {
            DrawerOverlay(
                apps = ordered, updates = updates, search = search, onSearch = { search = it },
                recents = recent, loading = loadingApps,
                onDismiss = { drawer = false; search = "" },
                onOpen = launch,
                onRefresh = { scope.launch { refreshApps() } },
                onOpenCenter = { drawer = false; panel = Panel.Apps }
            )
        }

        if (control) {
            ControlCenter(
                dark = darkMode,
                onToggleDark = { darkMode = !darkMode; control = false },
                onRefresh = { control = false; scope.launch { refreshApps() } },
                onSettings = { control = false; panel = Panel.Settings },
                onLogout = { control = false; ApiClient.logout(); ApiClient.clearSession(ctx); onLogout() },
                onDismiss = { control = false }
            )
        }
    }
}

@Composable
private fun AppTile(app: AppEntry, hasUpdate: Boolean, onClick: () -> Unit) {
    Box {
        Column(
            Modifier.fillMaxWidth().combinedClickable(onClick = onClick, onLongClick = onClick).padding(vertical = 2.dp),
            horizontalAlignment = Alignment.CenterHorizontally
        ) {
            Box(
                Modifier.size(58.dp).clip(RoundedCornerShape(18.dp)).background(appGradient(app.id)),
                contentAlignment = Alignment.Center
            ) { AppGlyph(app, 26) }
            Spacer(Modifier.height(7.dp))
            Text(app.name, color = Color.White, fontSize = 12.sp, maxLines = 2, overflow = TextOverflow.Ellipsis,
                lineHeight = 15.sp, fontWeight = FontWeight.Medium)
        }
        if (hasUpdate) Box(
            Modifier.align(Alignment.TopEnd).offset(x = 7.dp, y = (-3).dp).size(18.dp).clip(CircleShape).background(Color(0xFFFF4D67)),
            contentAlignment = Alignment.Center
        ) { Text("新", color = Color.White, fontSize = 9.sp, fontWeight = FontWeight.Bold) }
    }
}

@Composable
private fun AppGlyph(app: AppEntry, size: Int) {
    if (app.isCore) {
        val icon = when (app.id) {
            "files" -> Icons.Default.Folder
            "tasks" -> Icons.Default.Refresh
            "appcenter" -> Icons.Default.ShoppingCart
            "settings" -> Icons.Default.Settings
            else -> Icons.Default.Apps
        }
        Icon(icon, null, tint = Color.White, modifier = Modifier.size(size.dp))
    } else {
        Text(when {
            app.id.contains("calc", true) -> "🧮"
            app.id.contains("note", true) -> "📝"
            app.id.contains("music", true) -> "🎵"
            app.id.contains("photo", true) || app.id.contains("gallery", true) -> "🖼"
            app.id.contains("pdf", true) -> "📄"
            else -> app.name.take(1)
        }, color = Color.White, fontSize = (size - 4).sp, fontWeight = FontWeight.Bold)
    }
}

private fun appGradient(id: String): Brush {
    val palettes = listOf(
        listOf(Color(0xFF5B8FFF), Color(0xFF3C5FE0)),
        listOf(Color(0xFF3BC58D), Color(0xFF168C68)),
        listOf(Color(0xFFFFA24D), Color(0xFFE27328)),
        listOf(Color(0xFFA875FF), Color(0xFF7246D8)),
        listOf(Color(0xFF3FB8D6), Color(0xFF1C86B4)),
        listOf(Color(0xFFF16B8E), Color(0xFFC23A72))
    )
    val n = id.fold(0) { s, c -> s + c.code } % palettes.size
    return Brush.linearGradient(palettes[n])
}

@Composable
private fun DockItem(app: AppEntry, modifier: Modifier = Modifier, onClick: () -> Unit) {
    Column(modifier.combinedClickable(onClick = onClick), horizontalAlignment = Alignment.CenterHorizontally) {
        Box(Modifier.size(36.dp).clip(RoundedCornerShape(12.dp)).background(Color.White.copy(alpha = 0.17f)), contentAlignment = Alignment.Center) {
            AppGlyph(app, 21)
        }
        Spacer(Modifier.height(3.dp))
        Text(app.name, color = Color.White.copy(alpha = 0.9f), fontSize = 10.sp, maxLines = 1)
    }
}

@Composable
private fun DrawerOverlay(
    apps: List<AppEntry>, updates: Set<String>, search: String, onSearch: (String) -> Unit,
    recents: List<AppEntry>, loading: Boolean, onDismiss: () -> Unit, onOpen: (AppEntry) -> Unit,
    onRefresh: () -> Unit, onOpenCenter: () -> Unit
) {
    val filtered = remember(apps, search) {
        if (search.isBlank()) apps else apps.filter { (it.name + it.id + it.summary).contains(search, true) }
    }
    Box(Modifier.fillMaxSize().background(Color(4, 8, 22).copy(alpha = 0.62f)).combinedClickable(onClick = onDismiss)) {
        Surface(
            shape = RoundedCornerShape(topStart = 30.dp, topEnd = 30.dp),
            color = Color(20, 27, 56),
            modifier = Modifier.align(Alignment.BottomCenter).fillMaxWidth().fillMaxHeight(0.86f).combinedClickable(onClick = {})
        ) {
            Column(Modifier.navigationBarsPadding().padding(18.dp)) {
                Box(Modifier.align(Alignment.CenterHorizontally).width(42.dp).height(4.dp).clip(CircleShape).background(Color.White.copy(alpha = 0.35f)))
                Spacer(Modifier.height(12.dp))
                OutlinedTextField(
                    value = search, onValueChange = onSearch, modifier = Modifier.fillMaxWidth(), singleLine = true,
                    placeholder = { Text("搜索应用", color = Color.White.copy(alpha = 0.55f)) },
                    leadingIcon = { Icon(Icons.Default.Search, null, tint = Color.White.copy(alpha = 0.7f)) },
                    shape = RoundedCornerShape(22.dp),
                    colors = OutlinedTextFieldDefaults.colors(focusedTextColor = Color.White, unfocusedTextColor = Color.White,
                        focusedBorderColor = Color.White.copy(alpha = 0.35f), unfocusedBorderColor = Color.White.copy(alpha = 0.2f),
                        cursorColor = Color.White, focusedContainerColor = Color.White.copy(alpha = 0.1f), unfocusedContainerColor = Color.White.copy(alpha = 0.1f))
                )
                Spacer(Modifier.height(10.dp))
                Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    DrawerTool("云应用中心", "📦", Modifier.weight(1f), onOpenCenter)
                    DrawerTool(if (loading) "同步中…" else "刷新应用", "🔄", Modifier.weight(1f), onRefresh)
                }
                if (search.isBlank() && recents.isNotEmpty()) {
                    Spacer(Modifier.height(12.dp))
                    Text("最近使用", color = Color.White.copy(alpha = 0.55f), fontSize = 12.sp)
                    Spacer(Modifier.height(6.dp))
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        recents.take(4).forEach { r ->
                            AssistChip(onClick = { onOpen(r) }, label = { Text(r.name, color = Color.White) })
                        }
                    }
                }
                Spacer(Modifier.height(14.dp))
                Text(if (search.isBlank()) "全部应用（仅显示已适配手机端的应用）" else "搜索结果", color = Color.White.copy(alpha = 0.55f), fontSize = 12.sp)
                Spacer(Modifier.height(8.dp))
                LazyVerticalGrid(columns = GridCells.Fixed(4), modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(16.dp)) {
                    items(filtered, key = { it.id }) { app ->
                        Box {
                            Column(Modifier.fillMaxWidth().combinedClickable(onClick = { onOpen(app) }), horizontalAlignment = Alignment.CenterHorizontally) {
                                Box(Modifier.size(56.dp).clip(RoundedCornerShape(17.dp)).background(appGradient(app.id)), contentAlignment = Alignment.Center) { AppGlyph(app, 26) }
                                Spacer(Modifier.height(6.dp))
                                Text(app.name, color = Color.White, fontSize = 12.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            }
                            if (updates.contains(app.id)) Box(Modifier.align(Alignment.TopEnd).size(17.dp).clip(CircleShape).background(Color(0xFFFF4D67)), contentAlignment = Alignment.Center) {
                                Text("新", color = Color.White, fontSize = 9.sp)
                            }
                        }
                    }
                }
                if (filtered.isEmpty()) Text("没有匹配的应用", color = Color.White.copy(alpha = 0.6f), modifier = Modifier.align(Alignment.CenterHorizontally).padding(24.dp))
                Text("桌面重应用（如云幕剪辑、终端、CAD 等）不会出现在手机端；后续声明 devices 包含 mobile 的插件会自动显示。",
                    color = Color.White.copy(alpha = 0.42f), fontSize = 11.sp, modifier = Modifier.align(Alignment.CenterHorizontally).padding(top = 8.dp))
            }
        }
    }
}

@Composable
private fun DrawerTool(label: String, glyph: String, modifier: Modifier = Modifier, onClick: () -> Unit) {
    Surface(onClick = onClick, shape = RoundedCornerShape(16.dp), color = Color.White.copy(alpha = 0.09f), modifier = modifier.height(48.dp)) {
        Row(Modifier.padding(horizontal = 10.dp), verticalAlignment = Alignment.CenterVertically) {
            Text(glyph, fontSize = 18.sp); Spacer(Modifier.width(7.dp)); Text(label, color = Color.White, fontSize = 13.sp)
        }
    }
}

@Composable
private fun ControlCenter(dark: Boolean, onToggleDark: () -> Unit, onRefresh: () -> Unit, onSettings: () -> Unit, onLogout: () -> Unit, onDismiss: () -> Unit) {
    Box(Modifier.fillMaxSize().background(Color(4, 8, 22).copy(alpha = 0.55f)).combinedClickable(onClick = onDismiss)) {
        Surface(
            shape = RoundedCornerShape(28.dp), color = Color(20, 28, 58),
            modifier = Modifier.align(Alignment.TopCenter).statusBarsPadding().padding(12.dp).fillMaxWidth().combinedClickable(onClick = {})
        ) {
            Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                Text("控制中心", color = Color.White.copy(alpha = 0.65f), fontSize = 12.sp)
                Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    CcTile(if (dark) "☀️" else "🌙", "深色模式", if (dark) "已开启，点击切换" else "已关闭，点击切换", Modifier.weight(1f), onToggleDark)
                    CcTile("🔄", "刷新应用与目录", "同步服务器状态", Modifier.weight(1f), onRefresh)
                    CcTile("⚙️", "设置", "账户 / 外观 / 缓存", Modifier.weight(1f), onSettings)
                }
                Row(
                    Modifier.fillMaxWidth().clip(RoundedCornerShape(18.dp)).background(Color(0, 0, 0, 40)).padding(12.dp),
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    Box(Modifier.size(38.dp).clip(CircleShape).background(Brush.linearGradient(listOf(Color(0xFF6B9CFF), Color(0xFF8A55E0)))), contentAlignment = Alignment.Center) {
                        Text(ApiClient.user?.displayName?.take(1) ?: "C", color = Color.White, fontWeight = FontWeight.Bold)
                    }
                    Spacer(Modifier.width(10.dp))
                    Column(Modifier.weight(1f)) {
                        Text(ApiClient.user?.displayName.orEmpty(), color = Color.White, fontWeight = FontWeight.SemiBold)
                        Text("${ApiClient.site.siteName} · ${ApiClient.baseUrl}", color = Color.White.copy(alpha = 0.55f), fontSize = 11.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                }
                Button(onClick = onLogout, colors = ButtonDefaults.buttonColors(containerColor = Color(255, 77, 103).copy(alpha = 0.2f), contentColor = Color(255, 176, 186)), modifier = Modifier.fillMaxWidth()) { Text("退出登录并清理设备会话") }
            }
        }
    }
}

@Composable
private fun CcTile(glyph: String, title: String, sub: String, modifier: Modifier = Modifier, onClick: () -> Unit) {
    Surface(onClick = onClick, shape = RoundedCornerShape(18.dp), color = Color.White.copy(alpha = 0.1f), modifier = modifier.height(98.dp)) {
        Column(Modifier.padding(11.dp), verticalArrangement = Arrangement.SpaceBetween) {
            Text(glyph, fontSize = 21.sp)
            Column { Text(title, color = Color.White, fontSize = 12.sp, fontWeight = FontWeight.SemiBold, maxLines = 1); Text(sub, color = Color.White.copy(alpha = 0.55f), fontSize = 10.sp, maxLines = 1) }
        }
    }
}

@Composable
private fun RecentsPanel(onBack: () -> Unit, recent: List<AppEntry>, onOpen: (AppEntry) -> Unit) {
    Column(Modifier.fillMaxSize().background(Color(0xFF0D1224)).statusBarsPadding().padding(16.dp)) {
        Text("最近任务", color = Color.White, style = MaterialTheme.typography.titleLarge)
        Text("点击卡片可重新打开应用；手机端只记录适配云手机的应用。", color = Color.White.copy(alpha = 0.55f), style = MaterialTheme.typography.bodySmall)
        Spacer(Modifier.height(14.dp))
        if (recent.isEmpty()) Text("暂无最近打开的应用", color = Color.White.copy(alpha = 0.55f), modifier = Modifier.fillMaxWidth().padding(top = 60.dp), textAlign = androidx.compose.ui.text.style.TextAlign.Center)
        LazyVerticalGrid(columns = GridCells.Fixed(2), modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(12.dp), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            items(recent, key = { it.id }) { app ->
                Surface(onClick = { onOpen(app) }, shape = RoundedCornerShape(22.dp), color = Color.White.copy(alpha = 0.1f), modifier = Modifier.height(150.dp)) {
                    Column(Modifier.padding(14.dp), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.Center) {
                        Box(Modifier.size(52.dp).clip(RoundedCornerShape(16.dp)).background(appGradient(app.id)), contentAlignment = Alignment.Center) { AppGlyph(app, 26) }
                        Spacer(Modifier.height(9.dp)); Text(app.name, color = Color.White, fontWeight = FontWeight.SemiBold)
                        Text(app.summary, color = Color.White.copy(alpha = 0.55f), fontSize = 11.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                }
            }
        }
        Button(onClick = onBack, modifier = Modifier.fillMaxWidth()) { Text("回到云桌面") }
    }
}

@Composable
private fun RecentsAndTransfersPanel(onBack: () -> Unit, recent: List<AppEntry>, onOpen: (AppEntry) -> Unit) {
    Column(Modifier.fillMaxSize().background(MaterialTheme.colorScheme.background).statusBarsPadding().padding(16.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            IconButton(onClick = onBack) { Icon(Icons.Default.ArrowBack, null) }
            Text("传输与最近", style = MaterialTheme.typography.titleLarge)
        }
        Spacer(Modifier.height(10.dp))
        Text("上传任务在后台串行执行，通知栏展示进度；下载文件保存到应用的「下载」目录并可通过系统分享打开。", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        Spacer(Modifier.height(16.dp))
        Text("最近使用", style = MaterialTheme.typography.titleMedium)
        Spacer(Modifier.height(8.dp))
        if (recent.isEmpty()) Text("还没有打开过应用", color = MaterialTheme.colorScheme.onSurfaceVariant)
        LazyVerticalGrid(columns = GridCells.Fixed(2), verticalArrangement = Arrangement.spacedBy(10.dp), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            items(recent, key = { it.id }) { app ->
                Card(onClick = { onOpen(app) }) {
                    Row(Modifier.padding(14.dp), verticalAlignment = Alignment.CenterVertically) {
                        Box(Modifier.size(42.dp).clip(RoundedCornerShape(13.dp)).background(appGradient(app.id)), contentAlignment = Alignment.Center) { AppGlyph(app, 21) }
                        Spacer(Modifier.width(10.dp)); Text(app.name, fontWeight = FontWeight.Medium, maxLines = 1)
                    }
                }
            }
        }
        Spacer(Modifier.height(16.dp))
        Surface(shape = RoundedCornerShape(18.dp), color = MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.6f)) {
            Column(Modifier.fillMaxWidth().padding(14.dp)) {
                Text("如何上传", fontWeight = FontWeight.SemiBold)
                Text("打开「文件」→ 进入目标文件夹 → 点击工具栏上传按钮 → 系统文件选择器支持多选照片/视频/文档。", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
    }
}

@Composable
private fun SettingsPanel(dark: Boolean, onToggleDark: () -> Unit, onBack: () -> Unit, onLogout: () -> Unit, onRefresh: () -> Unit) {
    Column(Modifier.fillMaxSize().background(MaterialTheme.colorScheme.background).statusBarsPadding().padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            IconButton(onClick = onBack) { Icon(Icons.Default.ArrowBack, null) }
            Text("设置", style = MaterialTheme.typography.titleLarge)
        }
        Card { Column(Modifier.fillMaxWidth().padding(16.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Text(ApiClient.user?.displayName.orEmpty(), style = MaterialTheme.typography.titleMedium)
            Text("${ApiClient.site.siteName} · ${if (ApiClient.user?.isAdmin == true) "管理员" else "成员"}", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            Text(ApiClient.baseUrl, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            Text("客户端版本 ${com.cloudpan.mobile.BuildConfig.CLIENT_VERSION} · 原生 ${if (Build.DEVICE.isNotBlank()) Build.DEVICE else "Android"}", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        } }
        Card { Row(Modifier.fillMaxWidth().padding(16.dp), verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.weight(1f)) { Text("深色模式"); Text("跟随云桌面外观，可随时切换", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant) }
            Switch(checked = dark, onCheckedChange = { onToggleDark() })
        } }
        Card { Row(Modifier.fillMaxWidth().padding(16.dp), verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.weight(1f)) { Text("刷新账号与权限"); Text("重新获取用户信息、策略与已安装移动应用", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant) }
            OutlinedButton(onClick = onRefresh) { Text("刷新") }
        } }
        Card { Column(Modifier.fillMaxWidth().padding(16.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Text("本机增强组件", fontWeight = FontWeight.SemiBold)
            Text("手机端可连接安装了 CloudPan 本机增强组件的 Windows 电脑，把重计算交给本机硬件；组件仅监听回环地址，配对码在电脑端查看。",
                style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            Text("当前版本：原生客户端不内嵌网页壳，仅应用中心安装的 HTML 移动插件在隔离容器中运行。", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        } }
        Card { Column(Modifier.fillMaxWidth().padding(16.dp)) {
            Text("退出与清理", fontWeight = FontWeight.SemiBold)
            Text("退出将吊销此设备的刷新令牌，并清除本地令牌与临时缓存；不会删除云端文件与已安装插件。", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            Spacer(Modifier.height(8.dp))
            OutlinedButton(onClick = onLogout, colors = ButtonDefaults.outlinedButtonColors(contentColor = MaterialTheme.colorScheme.error)) { Text("退出登录") }
        } }
    }
}

private fun greeting(): String {
    val h = java.util.Calendar.getInstance().get(java.util.Calendar.HOUR_OF_DAY)
    return when { h < 6 -> "夜深了"; h < 11 -> "早上好"; h < 14 -> "中午好"; h < 18 -> "下午好"; else -> "晚上好" }
}

private fun loadOrder(ctx: Context): List<String> {
    val s = ctx.getSharedPreferences("cp_local", Context.MODE_PRIVATE).getString("icon_order", "").orEmpty()
    return if (s.isBlank()) emptyList() else s.split("\n").filter { it.isNotBlank() }
}

fun saveOrder(ctx: Context, order: List<String>) {
    ctx.getSharedPreferences("cp_local", Context.MODE_PRIVATE).edit().putString("icon_order", order.joinToString("\n")).apply()
}
