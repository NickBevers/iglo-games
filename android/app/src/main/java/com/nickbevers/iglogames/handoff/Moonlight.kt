package com.nickbevers.iglogames.handoff

import android.content.Context
import android.content.Intent
import com.nickbevers.iglogames.setup.Setup

// Checked 2026-12-25 in moonlight-stream/moonlight-android v12.2, app/src/main:
// AndroidManifest.xml and java/com/limelight/{ShortcutTrampoline,AppView,Game}.java.
// Intent.setClassName and string extras checked in Android SDK sources 36.1.
internal class Moonlight(setup: Setup, app: String) {
    val packageName = "com.limelight"
    val activity = "com.limelight.ShortcutTrampoline"
    val extras = buildMap {
        put("UUID", setup.moonlightUuid)
        put("AppName", app)
        setup.moonlightAppId?.let { put("AppId", it) }
    }

    fun start(context: Context) {
        val intent = Intent().setClassName(packageName, activity)
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        extras.forEach { (name, value) -> intent.putExtra(name, value) }
        context.startActivity(intent)
    }
}
