package com.slouchcat.app.tv.player

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import com.slouchcat.app.tv.testing.TV
import com.slouchcat.core.browse.testing.liveRecording
import com.slouchcat.core.media.Loadable
import com.slouchcat.core.player.PlayerError
import com.slouchcat.core.player.PlayerState
import com.slouchcat.core.player.RecordingSessionEnd
import com.slouchcat.core.strings.R
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * The order of the picture over a recording's playback (H-8 of the review of C4 to C6; core review
 * of 7a): with an error of the player first the server's refusal, then why the server ended the
 * session (also in the pause, without an error), only then the player's own error.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [34], qualifiers = TV)
class RecordingProblemTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private fun s(id: Int) = compose.activity.getString(id)

    private fun problem(state: PlayerState, refusal: String?, ended: RecordingSessionEnd?): PlayerProblem? {
        var result: PlayerProblem? = null
        compose.setContent { result = recordingProblem(Loadable.Ready(liveRecording(4)), state, refusal, ended) }
        compose.waitForIdle()
        return result
    }

    @Test
    fun theRefusalComesBeforeTheEndedSession() {
        val shown = problem(PlayerState(error = PlayerError.StoppedElsewhere), "recording_not_playable", RecordingSessionEnd.Gone)
        assertEquals(s(R.string.errors_code_recording_not_playable), shown?.body)
    }

    @Test
    fun theEndedSessionShowsInThePauseWithoutAnError() {
        val shown = problem(PlayerState(), refusal = null, ended = RecordingSessionEnd.Gone)
        assertEquals(s(R.string.player_ended_title), shown?.title)
    }

    @Test
    fun aRefusalWithoutAnErrorWaits() {
        assertNull(problem(PlayerState(), "recording_not_playable", ended = null))
    }

    @Test
    fun thePlayersOwnErrorIsLeftToThePlayer() {
        assertNull(problem(PlayerState(error = PlayerError.StoppedElsewhere), refusal = null, ended = null))
    }
}
