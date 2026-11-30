package com.slouchcat.app.mobile.notifications

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.slouchcat.core.api.ApiResult
import com.slouchcat.core.api.generated.models.Channel
import com.slouchcat.core.api.generated.models.ChannelSetting
import com.slouchcat.core.api.generated.models.ChannelSettingUpdate
import com.slouchcat.core.api.generated.models.ChannelSettings
import com.slouchcat.core.api.generated.models.LiveNotifyTitles
import com.slouchcat.core.browse.notifications.ChannelMessage
import com.slouchcat.core.media.data.ChannelsRepository
import com.slouchcat.core.session.SessionManager
import kotlinx.coroutines.channels.Channel as MessageChannel
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.launch
import okhttp3.HttpUrl

/*
 * What «Einstellungen › Benachrichtigungen» of the phone app shows of live TV (concept 28 stage 2,
 * `14` LS-22, `12` SM-56, contract 1.49.0): the event `live_reminder` on the channels of the
 * account, and the switch `liveTitles` of the active profile («Titel und Sender in Meldungen nach
 * aussen nennen», off by default, never for a profile with a PIN). The server decides who may
 * change what (rule 12); a server before 1.49.0 sends no `liveTitles`, and the page shows neither.
 */

/**
 * The channels of the account as the core's page model reads them, keeping what that model leaves
 * out: `liveTitles` and the stored channels (for the switch, which goes with the stored state of
 * one channel). Every call goes to [inner] once; nothing is asked twice.
 */
class LiveTitlesChannels(private val inner: ChannelsRepository) : ChannelsRepository by inner {
    private val _titles = MutableStateFlow<LiveNotifyTitles?>(null)
    val titles: StateFlow<LiveNotifyTitles?> = _titles.asStateFlow()

    /** The channels as last read or saved. */
    @Volatile
    var stored: List<ChannelSetting> = emptyList()
        private set

    override suspend fun channels(server: HttpUrl): ApiResult<ChannelSettings> = inner.channels(server).also { answer ->
        if (answer is ApiResult.Ok) {
            _titles.value = answer.value.liveTitles
            stored = answer.value.channels
        }
    }

    override suspend fun update(server: HttpUrl, channel: Channel, update: ChannelSettingUpdate): ApiResult<ChannelSetting> = inner.update(server, channel, update).also { answer ->
        if (answer is ApiResult.Ok) stored = stored.map { if (it.channel == answer.value.channel) answer.value else it }
    }

    internal fun show(titles: LiveNotifyTitles?) {
        _titles.value = titles
    }
}

/**
 * The switch «Titel und Sender in Meldungen nach aussen nennen» of the active profile: it changes
 * at once and goes back when the server refuses. It travels with the stored `enabled` and `events`
 * of one channel (push first: e-mail would need its address), as the contract asks of a profile
 * that is not the primary one.
 */
class LiveTitlesModel(private val session: SessionManager, private val channels: LiveTitlesChannels) : ViewModel() {
    val titles: StateFlow<LiveNotifyTitles?> = channels.titles

    private val _busy = MutableStateFlow(false)
    val busy: StateFlow<Boolean> = _busy.asStateFlow()

    private val _messages = MessageChannel<ChannelMessage>(MessageChannel.BUFFERED)
    val messages: Flow<ChannelMessage> = _messages.receiveAsFlow()

    fun onTitles(on: Boolean) {
        val server = session.server ?: return
        val before = titles.value ?: return
        if (before.pinLocked || _busy.value || before.enabled == on) return
        val carrier = channels.stored.firstOrNull { it.channel == Channel.PUSH } ?: channels.stored.firstOrNull { it.channel == Channel.TELEGRAM } ?: channels.stored.firstOrNull() ?: return
        channels.show(before.copy(enabled = on))
        _busy.value = true
        viewModelScope.launch {
            val update = ChannelSettingUpdate(
                enabled = carrier.enabled,
                events = carrier.events,
                email = carrier.email.takeIf { carrier.channel == Channel.EMAIL },
                liveTitles = on,
            )
            val answer = channels.update(server, carrier.channel, update)
            _busy.value = false
            if (answer is ApiResult.Ok) {
                _messages.send(ChannelMessage.Saved)
            } else {
                channels.show(before)
                _messages.send(ChannelMessage.Failed((answer as? ApiResult.Failed)?.code ?: (answer as? ApiResult.NotAllowed)?.code))
            }
        }
    }
}
