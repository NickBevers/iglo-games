package com.nickbevers.iglogames.ui

import android.app.Application
import androidx.compose.runtime.*
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import com.nickbevers.iglogames.api.*
import com.nickbevers.iglogames.handoff.Moonlight
import com.nickbevers.iglogames.launch.ActiveLaunch
import com.nickbevers.iglogames.launch.LaunchRepository
import com.nickbevers.iglogames.setup.SettingsStore
import com.nickbevers.iglogames.setup.Setup
import kotlinx.coroutines.*

internal class GamesModel(private val app: Application) : AndroidViewModel(app) {
    private val settings = SettingsStore(app)
    private lateinit var player: Player
    lateinit var client: GamesClient
        private set
    var setup by mutableStateOf(true)
    var starting by mutableStateOf(true)
    var ready by mutableStateOf(false)
    var busy by mutableStateOf(false)
    var error by mutableStateOf<String?>(null)
    var session by mutableStateOf<ActiveLaunch?>(null)
    var recent by mutableStateOf<Game?>(null)
    var consoles by mutableStateOf(emptyList<Console>())
    var browse by mutableStateOf(Browse())
        private set
    var games by mutableStateOf(emptyList<Game>())
    var more by mutableStateOf(false)
    var loading by mutableStateOf(false)
    private var metadataLoaded = false
    private var paging: Job? = null
    private lateinit var pager: GamePager

    init {
        action {
            val saved = withContext(Dispatchers.IO) { settings.read() }
            if (saved != null) connect(saved)
        }
    }

    private fun action(block: suspend () -> Unit) {
        if (busy) return
        busy = true
        error = null
        viewModelScope.launch {
            try {
                block()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                error = messageFor(e)
            } finally {
                busy = false
                starting = false
            }
        }
    }

    fun editSetup() {
        paging?.cancel()
        loading = false
        error = null
        setup = true
    }

    fun save(value: Setup) = action {
        withContext(Dispatchers.IO) { settings.testAndSave(value) }
        connect(value)
    }

    private suspend fun connect(value: Setup) {
        client = GamesClient(value)
        val repo = LaunchRepository(app, client)
        player = Player(repo::active, repo::launch, repo::release) { Moonlight(value, it).start(app) }
        session = player.restore()
        ready = true
        setup = false
        browse = Browse()
        consoles = emptyList()
        recent = null
        refresh()
    }

    fun refresh() {
        metadataLoaded = false
        page(reset = true)
    }

    fun filter(value: Browse) {
        browse = value
        page(reset = true)
    }

    fun page(reset: Boolean = false) {
        paging?.cancel()
        error = null
        loading = true
        val api = client
        val filter = browse
        if (reset) {
            games = emptyList()
            more = false
            pager = GamePager(api, filter.system, filter.search.orEmpty())
        }
        val current = pager
        paging = viewModelScope.launch {
            try {
                if (filter.search != null && reset) delay(300)
                if (!metadataLoaded) {
                    consoles = withContext(Dispatchers.IO) { api.systems() }
                    recent = withContext(Dispatchers.IO) { api.recent().firstOrNull() }
                    metadataLoaded = true
                }
                games = withContext(Dispatchers.IO) { current.loadNext() }
                more = current.hasMore
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                if (isActive) error = messageFor(e)
            } finally {
                if (isActive) loading = false
            }
        }
    }

    fun play(game: Game? = null) = action {
        paging?.cancel()
        loading = false
        error = player.play(game)
        session = player.restore()
    }

    fun quit() = action {
        player.quit()
        session = null
        refresh()
    }
}
