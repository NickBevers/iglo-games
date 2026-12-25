package com.nickbevers.iglogames.ui.running

import androidx.compose.foundation.layout.*
import androidx.compose.material3.*
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp

@Composable
internal fun RunningCard(title: String, enabled: Boolean, resume: () -> Unit, quit: () -> Unit) {
    Card(Modifier.fillMaxWidth()) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Text("Playing $title", style = MaterialTheme.typography.titleLarge)
            Button(resume, enabled = enabled) { Text("Resume") }
            OutlinedButton(quit, enabled = enabled) { Text("Quit and save") }
        }
    }
}
