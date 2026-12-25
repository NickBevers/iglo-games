package com.nickbevers.iglogames.ui.setup

import android.Manifest
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.*
import androidx.compose.ui.unit.dp
import com.nickbevers.iglogames.setup.Setup
import com.nickbevers.iglogames.ui.GamesModel
import com.nickbevers.iglogames.ui.scanner.Scanner
import org.json.JSONObject

@Composable
internal fun SetupScreen(model: GamesModel) {
    var scanning by remember { mutableStateOf(false) }
    var url by rememberSaveable { mutableStateOf("") }
    var pin by rememberSaveable { mutableStateOf("") }
    // Compose runtime 1.11.4, checked 2026-12-25. Use remember to keep the token out of the saved state Bundle.
    var token by remember { mutableStateOf("") }
    var uuid by rememberSaveable { mutableStateOf("") }
    var appId by rememberSaveable { mutableStateOf("") }
    var problem by remember { mutableStateOf<String?>(null) }
    val permission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) {
        scanning = it
        if (!it) problem = "Allow camera access or enter the fields below."
    }
    fun submit(json: String) {
        problem = null
        try {
            model.save(Setup.parse(json))
        } catch (_: IllegalArgumentException) {
            problem = "Check the HTTPS address, 64 digit fingerprint, token, host UUID and optional numeric app ID."
        }
    }
    fun cancelSetup() {
        model.setup = false
        model.refresh()
    }
    BackHandler(scanning || model.ready || model.busy) {
        if (scanning) scanning = false
        else if (!model.busy) cancelSetup()
    }
    if (scanning) {
        Scanner(onScan = {
            scanning = false
            submit(it)
        }, onFailure = {
            scanning = false
            problem = "Camera unavailable. Enter the fields below."
        }, cancel = { scanning = false })
        return
    }

    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(20.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Text("Iglo Games", style = MaterialTheme.typography.headlineLarge)
        Text("Connect this phone", style = MaterialTheme.typography.titleLarge)
        OutlinedButton(enabled = !model.busy, onClick = {
            permission.launch(Manifest.permission.CAMERA)
        }) { Text("Scan setup QR code") }
        Text("Or enter your setup details")
        @Composable
        fun field(label: String, value: String, type: KeyboardType, change: (String) -> Unit) {
            OutlinedTextField(value, change, Modifier.fillMaxWidth(), enabled = !model.busy,
                label = { Text(label) }, singleLine = true,
                keyboardOptions = KeyboardOptions(keyboardType = type, autoCorrectEnabled = false),
                visualTransformation = if (type == KeyboardType.Password) PasswordVisualTransformation()
                    else VisualTransformation.None)
        }
        field("Catalog URL", url, KeyboardType.Uri) { url = it }
        field("Certificate fingerprint", pin, KeyboardType.Ascii) { pin = it }
        field("Phone token", token, KeyboardType.Password) { token = it }
        field("Moonlight host UUID", uuid, KeyboardType.Ascii) { uuid = it }
        field("Moonlight app ID (optional)", appId, KeyboardType.Number) { appId = it }
        (problem ?: model.error)?.let { Text(it, color = MaterialTheme.colorScheme.error) }
        Button(enabled = !model.busy, onClick = {
            submit(JSONObject().put("v", 1).put("url", url.trim()).put("fingerprint", pin.trim())
                .put("token", token).put("moonlight_uuid", uuid.trim())
                .put("moonlight_app_id", appId.trim().ifEmpty { null }).toString())
        }) { Text(if (model.busy) "Testing connection…" else "Test and save") }
        if (model.ready) TextButton(enabled = !model.busy, onClick = { cancelSetup() }) {
            Text("Cancel")
        }
    }
}
