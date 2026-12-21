package com.slouchcat.app.mobile.shell

import androidx.compose.material3.Text
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.navigation.NavDestination.Companion.hasRoute
import androidx.navigation.NavGraph
import androidx.navigation.NavGraphBuilder
import androidx.navigation.NavHostController
import androidx.navigation.compose.NavHost
import androidx.navigation.compose.composable
import androidx.navigation.compose.rememberNavController
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.strings.R
import kotlinx.serialization.Serializable
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import kotlin.reflect.KClass

@Serializable
internal data object SwapHome

@Serializable
internal data object SwapInbox

@Serializable
internal data object SwapChannels

@Serializable
internal data object SwapGuide

@Serializable
internal data class SwapRecordings(val tab: String? = null)

@Serializable
internal data class SwapDetails(val id: String)

/**
 * [Navigator.swap] (concept 32, 14.8; part 2 of the review of step B): a target of an area replaces
 * only the pages of the area on top; a page of another area below them stays, so Back returns to it.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36], qualifiers = "w412dp-h915dp")
class SwapTest {
    @get:Rule
    val compose = createComposeRule()

    private val area: Set<KClass<*>> = setOf(SwapChannels::class, SwapGuide::class, SwapRecordings::class)
    private val pages: Set<KClass<*>> = setOf(SwapDetails::class)

    private val home = object : Feature {
        override val destinations = listOf(TopDestination("start", 10, SwapHome, R.string.nav_home, SlouchcatIcon.Home))
        override fun NavGraphBuilder.register(app: AppScope) = Unit
    }

    private lateinit var nav: NavHostController
    private lateinit var navigator: Navigator

    private fun start() {
        val registry = ShellRegistry(listOf(home))
        compose.setContent {
            nav = rememberNavController()
            navigator = remember(nav) { Navigator(nav, registry, mutableStateOf(null)) }
            NavHost(nav, startDestination = SwapHome) {
                composable<SwapHome> { Text("home") }
                composable<SwapInbox> { Text("inbox") }
                composable<SwapChannels> { Text("channels") }
                composable<SwapGuide> { Text("guide") }
                composable<SwapRecordings> { Text("recordings") }
                composable<SwapDetails> { Text("details") }
            }
        }
        compose.waitForIdle()
    }

    private fun step(action: Navigator.() -> Unit) {
        compose.runOnIdle { navigator.action() }
        compose.waitForIdle()
    }

    private val names = mapOf(SwapHome::class to "home", SwapInbox::class to "inbox", SwapChannels::class to "channels", SwapGuide::class to "guide", SwapRecordings::class to "recordings", SwapDetails::class to "details")

    @Suppress("UNCHECKED_CAST")
    private fun stack(): List<String> = compose.runOnIdle {
        nav.currentBackStack.value.filterNot { it.destination is NavGraph }.map { entry -> names.entries.first { entry.destination.hasRoute(it.key as KClass<Any>) }.value }
    }

    /** The targets replace each other: one page of the area at a time. */
    @Test
    fun theTargetsReplaceEachOther() {
        start()
        step { navigate(SwapChannels) }
        step { swap(SwapRecordings(), area, pages) }
        step { swap(SwapGuide, area, pages) }
        assertEquals(listOf("home", "guide"), stack())
    }

    /** From the details a target replaces them and the target below; «Aufnahmen» below shows again. */
    @Test
    fun theDetailsGoWithTheTargetBelow() {
        start()
        step { navigate(SwapRecordings("running")) }
        step { navigate(SwapDetails("a")) }
        step { navigate(SwapDetails("b")) }
        step { swap(SwapRecordings(), area, pages) }
        assertEquals(listOf("home", "recordings"), stack())
        step { navigate(SwapDetails("a")) }
        step { swap(SwapChannels, area, pages) }
        assertEquals(listOf("home", "channels"), stack())
    }

    /** A page of another area below stays: inbox, details, then «Aufnahmen» keeps the inbox below. */
    @Test
    fun aPageOfAnotherAreaStays() {
        start()
        step { navigate(SwapChannels) }
        step { navigate(SwapInbox) }
        step { navigate(SwapDetails("a")) }
        step { swap(SwapRecordings(), area, pages) }
        assertEquals(listOf("home", "channels", "inbox", "recordings"), stack())
        step { back() }
        assertEquals(listOf("home", "channels", "inbox"), stack())
    }

    /** Without a page of the area on top the target opens above the current page. */
    @Test
    fun withoutTheAreaOnTopTheTargetOpensAbove() {
        start()
        step { navigate(SwapInbox) }
        step { swap(SwapRecordings(), area, pages) }
        assertEquals(listOf("home", "inbox", "recordings"), stack())
    }

    /** Page › page (H-18 of the review of 7b): details over details go together with the target below them. */
    @Test
    fun pageOverPageGoesTogether() {
        start()
        step { navigate(SwapGuide) }
        step { navigate(SwapDetails("a")) }
        step { navigate(SwapDetails("b")) }
        step { swap(SwapChannels, area, pages) }
        assertEquals(listOf("home", "channels"), stack())
        step { back() }
        assertEquals(listOf("home"), stack())
    }

    /** «Alle Folgen der Serie» (H-8): the page below is shown again instead of stacked a second time. */
    @Test
    fun navigateOrReturnGoesBackToThePageBelow() {
        start()
        step { navigate(SwapRecordings()) }
        step { navigate(SwapDetails("a")) }
        step { navigateOrReturn(SwapRecordings()) }
        assertEquals(listOf("home", "recordings"), stack())
        step { navigateOrReturn(SwapDetails("b")) }
        assertEquals(listOf("home", "recordings", "details"), stack())
    }
}
