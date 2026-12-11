package com.slouchcat.core.player

import com.slouchcat.core.api.ApiCaller
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.SlouchcatApi
import com.slouchcat.core.api.generated.apis.LiveApi
import okhttp3.Call
import okhttp3.HttpUrl

/**
 * The star of a channel (concept 31, 11.5 and 21.6, K31-F-52; package 8), shared by the TV and the
 * phone app: `putLiveFavorite` and `deleteLiveFavorite` for the active profile. The server decides
 * which channels the profile may mark (404 like an unknown one); the app shows the change at once
 * and takes it back when the answer is not `Ok`.
 */
fun interface LiveFavorites {
    suspend fun set(channelId: Long, on: Boolean): ApiResult<Unit>
}

class ApiLiveFavorites(private val api: ApiCaller, private val http: Call.Factory, private val server: () -> HttpUrl?) : LiveFavorites {
    override suspend fun set(channelId: Long, on: Boolean): ApiResult<Unit> {
        val base = server() ?: return ApiResult.SignedOut
        return api.call("livetv-favorite") {
            val live = SlouchcatApi.create(::LiveApi, base, http)
            if (on) live.putLiveFavorite(channelId) else live.deleteLiveFavorite(channelId)
        }
    }
}
