package com.slouchcat.app.tv.recordings

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.tv.material3.Text
import com.slouchcat.app.tv.ui.NoteTone
import com.slouchcat.app.tv.ui.TvDimens
import com.slouchcat.app.tv.ui.TvNote
import com.slouchcat.app.tv.ui.TvType
import com.slouchcat.core.api.generated.models.LiveRecordingFolderState
import com.slouchcat.core.api.generated.models.LiveRecordingLevel
import com.slouchcat.core.api.generated.models.LiveRecordingStorage
import com.slouchcat.core.design.SlouchcatTheme
import com.slouchcat.core.design.SlouchcatTokens
import com.slouchcat.core.strings.R

/** Test tags of the storage of the account. */
internal object RecordingStorageKeys {
    const val STORAGE = "recording-storage"
    const val BAR = "recording-storage-bar"
}

/**
 * The storage of the account (concept 32, 8.4, 14.2 and 14.9; the field of the quota of «Wünsche»):
 * «Speicher des Kontos», «belegt / zugewiesen», the bar, «frei» and «Alle Profile»; from 90 %
 * «Speicher fast voll» in the warning colour, at the quota the bar in the danger colour and the
 * sentence of the quota; an unavailable folder says so instead of the bar. Not focusable: it is
 * read, not used, and the screen reader reads it as one sentence.
 */
@Composable
internal fun RecordingStorage(storage: LiveRecordingStorage, modifier: Modifier = Modifier) {
    val c = SlouchcatTheme.colors
    Column(modifier.fillMaxWidth().testTag(RecordingStorageKeys.STORAGE), verticalArrangement = Arrangement.spacedBy(TvDimens.m)) {
        if (storage.state == LiveRecordingFolderState.LiveRecordingFolderStateUnavailable) {
            TvNote(
                stringResource(R.string.liveTv_recordings_storage_unavailable_title) + stringResource(R.string.format_separator) + stringResource(R.string.liveTv_recordings_storage_unavailable_body),
                tone = NoteTone.Warn,
                small = true,
            )
            return@Column
        }
        val used = sizeText(storage.usedBytes)
        val quota = sizeText(storage.quotaBytes)
        val free = sizeText(storage.availableBytes)
        val reached = storage.level == LiveRecordingLevel.LiveRecordingLevelReached
        val near = storage.level == LiveRecordingLevel.LiveRecordingLevelNear
        val share = if (storage.quotaBytes > 0) (storage.usedBytes.toFloat() / storage.quotaBytes).coerceIn(0f, 1f) else 0f
        val said = listOf(
            stringResource(R.string.liveTv_recordings_storage_title),
            stringResource(R.string.liveTv_recordings_storage_valueText, used, quota),
            stringResource(R.string.liveTv_recordings_storage_free, free),
            stringResource(R.string.liveTv_recordings_storage_allProfiles),
        ).joinToString(stringResource(R.string.format_listSeparator))
        val shape = RoundedCornerShape(TvDimens.radiusPanel)
        Column(
            Modifier
                .fillMaxWidth()
                .clip(shape)
                .background(c.s1)
                .border(BorderStroke(TvDimens.borderThin, c.line), shape)
                .padding(horizontal = TvDimens.l, vertical = TvDimens.m)
                .semantics(mergeDescendants = true) { contentDescription = said },
            verticalArrangement = Arrangement.spacedBy(TvDimens.s),
        ) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(stringResource(R.string.liveTv_recordings_storage_title), style = TvType.small, color = c.tx2, modifier = Modifier.weight(1f))
                Text(stringResource(R.string.liveTv_recordings_storage_amount, used, quota), style = TvType.bodyStrong, color = c.tx)
            }
            Box(Modifier.fillMaxWidth().height(TvDimens.Card.Progress).clip(CircleShape).background(SlouchcatTokens.Tv.Color.GlassStrong).testTag(RecordingStorageKeys.BAR)) {
                Box(
                    Modifier
                        .fillMaxWidth(share)
                        .height(TvDimens.Card.Progress)
                        .background(
                            when {
                                reached -> c.danger
                                near -> c.warn
                                else -> c.accent
                            },
                        ),
                )
            }
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(stringResource(R.string.liveTv_recordings_storage_free, free), style = TvType.small, color = if (reached) c.danger else c.tx2, modifier = Modifier.weight(1f))
                Text(stringResource(R.string.liveTv_recordings_storage_allProfiles), style = TvType.small, color = c.tx3)
            }
        }
        when {
            reached -> TvNote(stringResource(R.string.liveTv_recordings_storage_reached), tone = NoteTone.Bad, small = true)
            near -> TvNote(stringResource(R.string.liveTv_recordings_storage_near), tone = NoteTone.Warn, small = true)
            else -> Unit
        }
    }
}
