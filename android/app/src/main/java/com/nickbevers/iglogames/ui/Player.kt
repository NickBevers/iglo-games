package com.nickbevers.iglogames.ui

import com.nickbevers.iglogames.api.*
import com.nickbevers.iglogames.launch.ActiveLaunch
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

internal fun messageFor(error: Exception): String = when ((error as? GamesException)?.code) {
    ErrorCode.HOST_OFFLINE -> "Games is offline. Check Gaming in Iglo-OS, and Tailscale when you are away."
    ErrorCode.SESSION_BUSY -> "A game is running on another screen. Quit it there first."
    ErrorCode.GAME_MISSING -> "This game is no longer in the library. Refresh the list."
    ErrorCode.UNSUPPORTED_CONSOLE -> "This console can't start from the phone yet."
    ErrorCode.CORE_MISSING -> "The emulator for this console is missing on the server."
    ErrorCode.UNAUTHORIZED -> "This phone no longer has access. Set it up again."
    ErrorCode.PIN_MISMATCH -> "The server's certificate changed. Check the fingerprint in setup."
    else -> "Could not connect to Games. Try again."
}

internal data class Browse(val system: String = "", val search: String? = null) {
    fun back() = copy(search = null)
}

internal class Player(
    private val active: () -> ActiveLaunch?,
    private val launch: (Game) -> ActiveLaunch,
    private val release: () -> Unit,
    private val open: (String) -> Unit,
) {
    suspend fun restore() = withContext(Dispatchers.IO) { active() }

    suspend fun quit() = withContext(Dispatchers.IO) { release() }

    suspend fun play(game: Game?): String? {
        val current = restore()
        if (game != null && current != null) return null
        val session = current ?: game?.let { withContext(Dispatchers.IO) { launch(it) } } ?: return null
        return try {
            open(session.app)
            null
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            try {
                quit()
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                // Keep the saved launch so Quit can retry.
            }
            "Install Moonlight from F-Droid, then try again."
        }
    }
}
