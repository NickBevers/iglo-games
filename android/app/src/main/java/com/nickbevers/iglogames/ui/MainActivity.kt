package com.nickbevers.iglogames.ui

import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.foundation.layout.*
import androidx.compose.material3.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.lifecycle.viewmodel.compose.viewModel
import com.nickbevers.iglogames.ui.library.Library
import com.nickbevers.iglogames.ui.setup.SetupScreen

// Checked AndroidX sources 2026-12-25. Activity Compose 1.13.0, Lifecycle Compose
// 2.10.0, Foundation 1.11.4 and Material 3 1.4.0.
class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContent {
            val model = viewModel<GamesModel>()
            MaterialTheme(colorScheme = darkColorScheme(
                primary = Color(0xFF85F4CD),
                onPrimary = Color(0xFF002C23),
                surface = Color(0xFF10181F),
                onSurface = Color(0xFFF2F7FC),
                surfaceVariant = Color(0xFF253544),
                onSurfaceVariant = Color(0xFFDCE7F1),
            )) {
                Surface(Modifier.fillMaxSize()) {
                    Box(Modifier.safeDrawingPadding().imePadding()) {
                        when {
                            model.starting -> Text("Connecting…")
                            model.setup -> SetupScreen(model)
                            else -> Library(model)
                        }
                    }
                }
            }
        }
    }
}
