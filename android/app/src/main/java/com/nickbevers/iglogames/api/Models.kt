package com.nickbevers.iglogames.api

import java.io.IOException

data class Console(val id: String, val label: String, val count: Int)
data class Game(val id: String, val systemId: String, val title: String, val hasCover: Boolean)
data class Page(val games: List<Game>, val nextCursor: String)
data class Launch(val id: String, val app: String)

enum class ErrorCode(val wire: String?) {
    HOST_OFFLINE("host_offline"),
    SESSION_BUSY("session_busy"),
    GAME_MISSING("game_missing"),
    UNSUPPORTED_CONSOLE("unsupported_console"),
    CORE_MISSING("core_missing"),
    UNAUTHORIZED("unauthorized"),
    INVALID_CURSOR("invalid_cursor"),
    COVER_MISSING("cover_missing"),
    PIN_MISMATCH(null),
    UNKNOWN(null),
}

class GamesException(val code: ErrorCode) : IOException(code.name)

class GamePager(
    private val client: GamesClient,
    private val system: String = "",
    private val query: String = "",
) {
    var games: List<Game> = emptyList()
        private set
    private var cursor = ""
    var hasMore = true
        private set

    @Synchronized
    fun loadNext(): List<Game> {
        if (!hasMore) return games
        val page = try {
            client.games(system, query, cursor)
        } catch (e: GamesException) {
            if (e.code != ErrorCode.INVALID_CURSOR || cursor.isEmpty()) throw e
            cursor = ""
            client.games(system, query, cursor)
        }
        games = if (cursor.isEmpty()) page.games else games + page.games
        cursor = page.nextCursor
        hasMore = cursor.isNotEmpty()
        return games
    }
}
