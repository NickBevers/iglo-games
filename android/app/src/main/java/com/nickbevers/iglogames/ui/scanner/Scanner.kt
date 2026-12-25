package com.nickbevers.iglogames.ui.scanner

import android.os.Handler
import android.os.Looper
import androidx.camera.compose.CameraXViewfinder
import androidx.camera.core.*
import androidx.camera.lifecycle.ProcessCameraProvider
import androidx.camera.lifecycle.awaitInstance
import kotlinx.coroutines.*
import androidx.compose.foundation.layout.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.google.zxing.BinaryBitmap
import com.google.zxing.PlanarYUVLuminanceSource
import com.google.zxing.ReaderException
import com.google.zxing.common.HybridBinarizer
import com.google.zxing.qrcode.QRCodeReader
import java.util.concurrent.Executors

// Checked CameraX 1.7.0 and ZXing core 3.5.4 sources on 2026-12-25.
@Composable
internal fun Scanner(onScan: (String) -> Unit, onFailure: () -> Unit, cancel: () -> Unit) {
    val context = LocalContext.current
    val owner = LocalLifecycleOwner.current
    var request by remember { mutableStateOf<SurfaceRequest?>(null) }
    LaunchedEffect(owner, context) {
        val main = Handler(Looper.getMainLooper())
        val worker = Executors.newSingleThreadExecutor()
        val preview = Preview.Builder().build()
        val analysis = ImageAnalysis.Builder()
            .setBackpressureStrategy(ImageAnalysis.STRATEGY_KEEP_ONLY_LATEST).build()
        var provider: ProcessCameraProvider? = null
        var waiting = true
        try {
            provider = ProcessCameraProvider.awaitInstance(context)
            preview.setSurfaceProvider { request = it }
            analysis.setAnalyzer(worker) { frame ->
                try {
                    val plane = frame.planes.first()
                    val bytes = ByteArray(plane.buffer.remaining())
                    plane.buffer.get(bytes)
                    val source = PlanarYUVLuminanceSource(bytes, plane.rowStride, frame.height,
                        0, 0, frame.width, frame.height, false)
                    val result = QRCodeReader().decode(BinaryBitmap(HybridBinarizer(source)))
                    main.post {
                        if (waiting) {
                            waiting = false
                            onScan(result.text)
                        }
                    }
                } catch (_: ReaderException) {
                    // Try the next frame.
                } finally {
                    frame.close()
                }
            }
            provider.bindToLifecycle(owner, CameraSelector.DEFAULT_BACK_CAMERA, preview, analysis)
            awaitCancellation()
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            onFailure()
        } finally {
            waiting = false
            analysis.clearAnalyzer()
            provider?.unbind(preview, analysis)
            worker.shutdown()
        }
    }
    Column(Modifier.fillMaxSize()) {
        Text("Center the setup QR code in the camera")
        Box(Modifier.weight(1f).fillMaxWidth()) {
            request?.let { CameraXViewfinder(it, Modifier.fillMaxSize()) }
        }
        TextButton(onClick = cancel) { Text("Cancel") }
    }
}
