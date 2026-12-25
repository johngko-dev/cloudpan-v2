package com.cloudpan.mobile.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Lock
import androidx.compose.material.icons.filled.Person
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import com.cloudpan.mobile.data.ApiClient
import com.cloudpan.mobile.data.ApiException
import com.cloudpan.mobile.data.SiteInfo
import com.cloudpan.mobile.data.User
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

@Composable
fun SetupScreen(onLoggedIn: (User) -> Unit) {
    val scope = rememberCoroutineScope()
    var server by remember { mutableStateOf("https://yun.johngko.com") }
    var username by remember { mutableStateOf("") }
    var password by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf("") }
    var site by remember { mutableStateOf<SiteInfo?>(null) }

    Box(
        Modifier.fillMaxSize().background(
            Brush.linearGradient(listOf(Color(0xFF0C1638), Color(0xFF1A2E72), Color(0xFF5A3BB5)))
        )
    ) {
        Column(
            Modifier.fillMaxSize().statusBarsPadding().imePadding().padding(horizontal = 24.dp, vertical = 20.dp),
            verticalArrangement = Arrangement.Center
        ) {
            Surface(shape = RoundedCornerShape(28.dp), color = Color(24, 32, 66).copy(alpha = 0.72f), tonalElevation = 0.dp) {
                Column(Modifier.padding(22.dp), verticalArrangement = Arrangement.spacedBy(14.dp)) {
                    Text("CloudPan", color = Color.White, style = MaterialTheme.typography.headlineMedium)
                    Text("云手机原生客户端 · 首次连接你的 CloudPan 服务器", color = Color(200, 214, 255), style = MaterialTheme.typography.bodySmall)
                    if (site != null) {
                        Surface(shape = RoundedCornerShape(14.dp), color = Color.White.copy(alpha = 0.1f)) {
                            Column(Modifier.fillMaxWidth().padding(12.dp)) {
                                Text(site!!.siteName, color = Color.White, style = MaterialTheme.typography.titleMedium)
                                if (site!!.announcement.isNotBlank()) Text(site!!.announcement, color = Color(200, 214, 255), style = MaterialTheme.typography.bodySmall)
                            }
                        }
                    }
                    OutlinedTextField(
                        value = server, onValueChange = { server = it; site = null }, modifier = Modifier.fillMaxWidth(),
                        label = { Text("服务器域名") }, placeholder = { Text("https://yun.johngko.com") }, singleLine = true,
                        colors = OutlinedTextFieldDefaults.colors(focusedTextColor = Color.White, unfocusedTextColor = Color.White,
                            focusedLabelColor = Color(176, 205, 255), unfocusedLabelColor = Color(176, 188, 225),
                            focusedBorderColor = Color(126, 168, 255), unfocusedBorderColor = Color.White.copy(alpha = 0.3f),
                            cursorColor = Color.White)
                    )
                    Button(
                        onClick = {
                            busy = true; error = ""
                            scope.launch {
                                try { site = withContext(Dispatchers.IO) { ApiClient.siteInfo(server) } }
                                catch (e: Exception) { error = e.message ?: "无法连接服务器" }
                                finally { busy = false }
                            }
                        },
                        enabled = !busy && server.isNotBlank(), modifier = Modifier.fillMaxWidth(), shape = RoundedCornerShape(14.dp)
                    ) { Text(if (site == null) "验证服务器" else "重新验证服务器") }

                    OutlinedTextField(
                        value = username, onValueChange = { username = it }, modifier = Modifier.fillMaxWidth(), singleLine = true,
                        label = { Text("账号") }, leadingIcon = { Icon(Icons.Default.Person, null) },
                        colors = authFieldColors()
                    )
                    OutlinedTextField(
                        value = password, onValueChange = { password = it }, modifier = Modifier.fillMaxWidth(), singleLine = true,
                        label = { Text("密码") }, leadingIcon = { Icon(Icons.Default.Lock, null) },
                        visualTransformation = PasswordVisualTransformation(),
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
                        colors = authFieldColors()
                    )
                    if (error.isNotBlank()) Text(error, color = Color(255, 154, 170), style = MaterialTheme.typography.bodySmall)
                    Button(
                        onClick = {
                            busy = true; error = ""
                            scope.launch {
                                try {
                                    val u = withContext(Dispatchers.IO) { ApiClient.login(server, username, password) }
                                    onLoggedIn(u)
                                } catch (e: Exception) {
                                    error = when (e) {
                                        is ApiException -> e.message ?: "登录失败"
                                        else -> e.message ?: "登录失败，请检查账号密码或网络"
                                    }
                                } finally { busy = false }
                            }
                        },
                        enabled = !busy && username.isNotBlank() && password.isNotBlank(), modifier = Modifier.fillMaxWidth(),
                        shape = RoundedCornerShape(14.dp)
                    ) { Text(if (busy) "连接中…" else "登录并进入云手机") }
                    Text("仅保存加密后的访问令牌与刷新令牌，不保存明文密码；退出登录会吊销本设备会话并清理本地缓存。",
                        color = Color(170, 186, 225), style = MaterialTheme.typography.bodySmall)
                }
            }
        }
    }
}

@Composable
private fun authFieldColors() = OutlinedTextFieldDefaults.colors(
    focusedTextColor = Color.White, unfocusedTextColor = Color.White,
    focusedLabelColor = Color(176, 205, 255), unfocusedLabelColor = Color(176, 188, 225),
    focusedBorderColor = Color(126, 168, 255), unfocusedBorderColor = Color.White.copy(alpha = 0.3f),
    cursorColor = Color.White, focusedLeadingIconColor = Color(176, 205, 255), unfocusedLeadingIconColor = Color(176, 188, 225)
)
