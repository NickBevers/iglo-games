package com.nickbevers.iglogames.ui.library

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.grid.*
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.unit.dp
import com.nickbevers.iglogames.ui.GamesModel
import com.nickbevers.iglogames.ui.cover.CoverTile
import com.nickbevers.iglogames.ui.running.RunningCard

@Composable
internal fun Library(model: GamesModel) {
    val browse = model.browse
    val enabled = !model.busy
    val search = browse.search
    val session = model.session
    val list = rememberLazyGridState()
    val results = rememberLazyGridState()
    val grid = if (search == null) list else results
    BackHandler(search != null) { if (enabled) model.filter(browse.back()) }
    LaunchedEffect(browse, session, model.error) { grid.scrollToItem(0) }
    Column(Modifier.fillMaxSize().padding(horizontal = 16.dp)) {
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
            TextButton(enabled = enabled, onClick = {
                if (search == null) model.filter(browse.copy(search = "")) else model.filter(browse.back())
            }) { Text(if (search == null) "Search" else "Back") }
            TextButton(enabled = enabled, onClick = model::refresh) { Text("Refresh") }
            TextButton(enabled = enabled, onClick = {
                model.editSetup()
            }) { Text("Setup") }
        }
        if (search != null) {
            val focus = remember { FocusRequester() }
            OutlinedTextField(search, {
                if (it.toByteArray().size <= 512) model.filter(browse.copy(search = it))
            }, Modifier.fillMaxWidth().focusRequester(focus), singleLine = true,
                label = { Text("Search games") }, enabled = enabled)
            LaunchedEffect(Unit) { focus.requestFocus() }
        }
        LazyVerticalGrid(GridCells.Adaptive(144.dp), state = grid,
            contentPadding = PaddingValues(vertical = 12.dp),
            horizontalArrangement = Arrangement.spacedBy(12.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp)) {
            item(span = { GridItemSpan(maxLineSpan) }) {
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    model.error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
                    if (session != null) {
                        RunningCard(session.title, enabled, { model.play() }, model::quit)
                    } else if (search == null) {
                        model.recent?.let { game ->
                            Card(onClick = { model.play(game) }, enabled = enabled,
                                modifier = Modifier.fillMaxWidth()) {
                                Column(Modifier.padding(18.dp)) {
                                    Text("Continue", color = MaterialTheme.colorScheme.primary)
                                    Text(game.title, style = MaterialTheme.typography.titleLarge)
                                }
                            }
                        }
                    }
                    Text("Games", style = MaterialTheme.typography.headlineMedium)
                    LazyRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        item {
                            FilterChip(browse.system.isEmpty(), { model.filter(browse.copy(system = "")) },
                                { Text("All") }, enabled = enabled)
                        }
                        items(model.consoles) { console ->
                            FilterChip(browse.system == console.id,
                                { model.filter(browse.copy(system = console.id)) },
                                { Text("${console.label} (${console.count})") }, enabled = enabled)
                        }
                    }
                    if (model.games.isEmpty() && !model.loading && model.error == null) Text("No games found")
                }
            }
            items(model.games, key = { it.id }) { game ->
                val consoleLabel = model.consoles.firstOrNull { it.id == game.systemId }?.label ?: game.systemId
                CoverTile(model.client, game, consoleLabel, enabled) {
                    if (session == null) model.play(game)
                    else grid.requestScrollToItem(0)
                }
            }
            item(span = { GridItemSpan(maxLineSpan) }) {
                if (model.loading) Text("Loading games…")
                else if (model.more) OutlinedButton({ model.page() }, enabled = enabled) { Text("Load more") }
            }
        }
    }
}
