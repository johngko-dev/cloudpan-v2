package com.cloudpan.mobile.ui

import android.app.Activity
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.SideEffect
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.sp
import androidx.core.view.WindowCompat

private val LightColors = lightColorScheme(
    primary = Color(0xFF4F7CFF), onPrimary = Color.White,
    primaryContainer = Color(0xFFDCE6FF), onPrimaryContainer = Color(0xFF102A6B),
    secondary = Color(0xFF6B55E8), background = Color(0xFFF3F5FB), onBackground = Color(0xFF172033),
    surface = Color(0xFFFFFFFF), onSurface = Color(0xFF172033), surfaceVariant = Color(0xFFE9EDF7),
    onSurfaceVariant = Color(0xFF5D6882), outline = Color(0xFFD5DCEB), error = Color(0xFFD7465F)
)
private val DarkColors = darkColorScheme(
    primary = Color(0xFF7FA8FF), onPrimary = Color(0xFF0B1740),
    primaryContainer = Color(0xFF263C78), onPrimaryContainer = Color(0xFFDCE6FF),
    secondary = Color(0xFFA996FF), background = Color(0xFF0D1224), onBackground = Color(0xFFE9EEFF),
    surface = Color(0xFF161D36), onSurface = Color(0xFFE9EEFF), surfaceVariant = Color(0xFF222B4A),
    onSurfaceVariant = Color(0xFFAAB5D3), outline = Color(0xFF334064), error = Color(0xFFFF8A9B)
)

val CpTypography = Typography(
    headlineMedium = TextStyle(fontSize = 26.sp, fontWeight = FontWeight.Bold, letterSpacing = (-0.3).sp),
    titleLarge = TextStyle(fontSize = 20.sp, fontWeight = FontWeight.Bold),
    titleMedium = TextStyle(fontSize = 16.sp, fontWeight = FontWeight.SemiBold),
    bodyMedium = TextStyle(fontSize = 14.sp, lineHeight = 21.sp),
    bodySmall = TextStyle(fontSize = 12.sp, lineHeight = 17.sp),
    labelMedium = TextStyle(fontSize = 12.sp, fontWeight = FontWeight.Medium)
)

@Composable
fun CloudPanTheme(dark: Boolean = isSystemInDarkTheme(), content: @Composable () -> Unit) {
    val colors = if (dark) DarkColors else LightColors
    val view = LocalView.current
    if (!view.isInEditMode) {
        SideEffect {
            val window = (view.context as Activity).window
            WindowCompat.setDecorFitsSystemWindows(window, false)
            window.statusBarColor = Color.Transparent.toArgb()
            window.navigationBarColor = Color.Transparent.toArgb()
            WindowCompat.getInsetsController(window, view).isAppearanceLightStatusBars = !dark
        }
    }
    MaterialTheme(colorScheme = colors, typography = CpTypography, content = content)
}
