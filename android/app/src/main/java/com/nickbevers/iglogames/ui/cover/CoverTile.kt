package com.nickbevers.iglogames.ui.cover

import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.nickbevers.iglogames.api.Game
import com.nickbevers.iglogames.api.GamesClient
import kotlinx.coroutines.*

private val downloads = Dispatchers.IO.limitedParallelism(3)

@Composable
internal fun CoverTile(client: GamesClient, game: Game, enabled: Boolean, play: () -> Unit) {
    val cover by produceState<android.graphics.Bitmap?>(null, client, game) {
        value = null
        if (game.hasCover) value = withContext(downloads) {
            try {
                client.cover(game.id)
            } catch (_: Exception) {
                null
            }
        }
    }
    Card(onClick = play, enabled = enabled, modifier = Modifier.semantics {
        contentDescription = "Play ${game.title}, ${game.systemId}"
    }) {
        Box(Modifier.fillMaxWidth().aspectRatio(1f).background(MaterialTheme.colorScheme.surfaceVariant),
            contentAlignment = Alignment.Center) {
            val bitmap = cover
            if (bitmap == null) {
                Text(game.systemId.uppercase(), color = MaterialTheme.colorScheme.onSurfaceVariant,
                    style = MaterialTheme.typography.headlineSmall)
            } else {
                Image(bitmap.asImageBitmap(), null, Modifier.fillMaxSize(), contentScale = ContentScale.Fit)
            }
        }
        Text(game.title, Modifier.padding(12.dp), style = MaterialTheme.typography.titleSmall)
    }
}
