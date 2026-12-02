package com.slouchcat.app.mobile.live

import androidx.compose.ui.graphics.vector.ImageVector
import com.slouchcat.core.api.generated.models.LiveRuleKind
import com.slouchcat.core.design.slouchcatIcon
import kotlinx.serialization.Serializable
import kotlin.reflect.KClass

/*
 * The routes of the series and recurring recordings in the phone app (concept 28 stage 6, `14` 2:
 * `live/scheduled?tab=series|recurring`, `live/recordings?series=`). Only `LiveTvFeature` registers
 * them; an entry leads there only while the server answers the rules (contract 1.53.0 and the
 * right «Aufnahmen»).
 */

/** LS-11 «Geplant», tab «Serien» or «Wiederkehrend» ([kind] a [LiveRuleKind] value); the tab «Termine» is [LiveScheduledRoute]. */
@Serializable
data class LiveRulesRoute(val kind: String = SERIES) {
    val ruleKind: LiveRuleKind get() = if (kind == RECURRING) LiveRuleKind.RECURRING else LiveRuleKind.SERIES

    companion object {
        const val SERIES = "series"
        const val RECURRING = "recurring"

        /** The tab of [kind]. */
        fun of(kind: LiveRuleKind): LiveRulesRoute = LiveRulesRoute(if (kind == LiveRuleKind.RECURRING) RECURRING else SERIES)
    }
}

/** LS-08 of one stack («‹Testserie› · 6 Folgen», `?series=`): the recordings of the rule [ruleId]; [title] names it until the list is there. */
@Serializable
data class LiveRecordingSeriesRoute(val ruleId: String, val title: String = "")

/** The pages of LS-11: a tab of LS-11 replaces them, so Back leaves LS-11 at once. */
val LIVE_SCHEDULED_TABS: Set<KClass<*>> = setOf(LiveScheduledRoute::class, LiveRulesRoute::class)

/** The pages of the rules: the media entry «Live-TV» is marked on each. */
val LIVE_RULE_ROUTES: Set<KClass<*>> = setOf(LiveRulesRoute::class, LiveRecordingSeriesRoute::class)

/** The symbols of the rules (`14` 6.11): «Serie aufnehmen», two record dots, the first filled. */
object RuleIcons {
    val Series: ImageVector by lazy {
        slouchcatIcon("record-series", """<circle cx="8.5" cy="12" r="5" fill="currentColor" stroke="none"/><circle cx="16.5" cy="12" r="5"/>""")
    }
}
