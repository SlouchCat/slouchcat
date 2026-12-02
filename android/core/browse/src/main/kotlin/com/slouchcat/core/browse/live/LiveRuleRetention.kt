package com.slouchcat.core.browse.live

import com.slouchcat.core.api.generated.models.LiveRecordingBrief
import com.slouchcat.core.api.generated.models.LiveRecordingRetention
import com.slouchcat.core.api.generated.models.LiveRetentionSuggestion
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update

/*
 * LD-11 «Aufbewahrung ändern» with the part of stage 6 (concept 28, `14` 5.11, `11` 8.2, Z-12; web
 * `features/live/recordings/retention.tsx`): a recording of a rule with «Behalte die letzten N» has
 * the switch «Diese Folge immer behalten (zählt nicht zu den N)» (`keep`). While it is on, the days
 * do not apply (`kept` goes first, Z-12): the field of the days rests.
 */

/**
 * The open LD-11 of [row]: [days] the choice of «Aufbewahren», [always] the switch «Diese Folge
 * immer behalten». The switch shows only for a recording whose rule keeps the last N ([keepLast],
 * the server sends it); for every other recording it is never sent.
 */
data class LiveRetentionUi(
    val row: LiveRecordingBrief,
    val days: LiveRetentionSuggestion,
    val always: Boolean,
) {
    /** The N of the rule of the recording; `null` for every other recording. */
    val keepLast: Int? get() = row.retention.keepLast

    /** «Diese Folge immer behalten (zählt nicht zu den 10)». */
    val offersAlways: Boolean get() = keepLast != null

    /** The days rest while «immer behalten» is on. */
    val daysLocked: Boolean get() = offersAlways && always

    /**
     * The `keep` of `updateLiveRecording`: the switch of a recording of a rule with N; otherwise
     * `false` only when a kept recording gets a period now («behalten» gives way to it), else
     * absent (nothing changes).
     */
    val keep: Boolean?
        get() = when {
            offersAlways -> always
            row.retention.mode == LiveRecordingRetention.Mode.KEPT && days != LiveRetentionSuggestion._0 -> false
            else -> null
        }

    companion object {
        fun of(row: LiveRecordingBrief) = LiveRetentionUi(
            row = row,
            days = row.retention.choice(),
            always = row.retention.keepLast != null && row.retention.mode == LiveRecordingRetention.Mode.KEPT,
        )
    }
}

/**
 * LD-11 for a page: [open] a row, [setDays] and [setAlways] (only where it is offered, the days only
 * while they do not rest), [save] through [writes] (`rev`, `retentionDays`, `keep`), which says
 * «Aufbewahrung gespeichert.» and reads the page again.
 */
class LiveRetentionDialog(private val writes: LiveRecordingWrites) {
    private val _ui = MutableStateFlow<LiveRetentionUi?>(null)
    val ui: StateFlow<LiveRetentionUi?> = _ui.asStateFlow()

    fun open(row: LiveRecordingBrief) {
        _ui.value = LiveRetentionUi.of(row)
    }

    fun close() {
        _ui.value = null
    }

    fun setDays(choice: LiveRetentionSuggestion) = _ui.update { if (it == null || it.daysLocked) it else it.copy(days = choice) }

    fun setAlways(on: Boolean) = _ui.update { if (it == null || !it.offersAlways) it else it.copy(always = on) }

    /** «Speichern». */
    fun save() {
        val ui = _ui.value ?: return
        writes.retention(ui.row, ui.days, ui.keep)
        _ui.value = null
    }
}
