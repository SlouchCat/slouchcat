package com.slouchcat.core.media

import com.slouchcat.core.api.ApiResult
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** The pager of lists with a cursor (the recordings, concept 32 13.1). */
class CursorPageLoaderTest {
    @Test
    fun theCursorPagerFollowsTheNextCursorAndEndsWithoutOne() = runTest {
        val asked = mutableListOf<String?>()
        val pager = CursorPageLoader<Int, Int>(backgroundScope, map = { it }) { cursor ->
            asked += cursor
            when (cursor) {
                null -> ApiResult.Ok(CursorPage(listOf(1, 2), total = 4, next = "b"))
                "b" -> ApiResult.Ok(CursorPage(listOf(2, 3, 4), total = 4, next = null))
                else -> ApiResult.Offline
            }
        }
        pager.refresh()
        testScheduler.runCurrent()
        assertEquals(listOf(1, 2), pager.state.value.loaded)
        assertTrue(pager.state.value.hasMore)
        pager.loadMore()
        testScheduler.runCurrent()
        assertEquals(listOf(1, 2, 3, 4), pager.state.value.loaded)
        assertFalse(pager.state.value.hasMore)
        pager.loadMore()
        testScheduler.runCurrent()
        assertEquals(listOf(null, "b"), asked)
    }

    @Test
    fun aFailedNextPageCanBeAskedAgain() = runTest {
        var fail = true
        val pager = CursorPageLoader<Int, Int>(backgroundScope, map = { it }) { cursor ->
            if (cursor == null) ApiResult.Ok(CursorPage(listOf(1), total = 2, next = "b")) else if (fail) ApiResult.Offline else ApiResult.Ok(CursorPage(listOf(2), total = 2, next = null))
        }
        pager.refresh()
        testScheduler.runCurrent()
        pager.loadMore()
        testScheduler.runCurrent()
        assertEquals(MoreState.Failed, pager.state.value.more)
        fail = false
        pager.loadMore()
        testScheduler.runCurrent()
        assertEquals(listOf(1, 2), pager.state.value.loaded)
        assertEquals(Loadable.Empty::class, CursorPageLoader<Int, Int>(backgroundScope, map = { it }) { ApiResult.Ok(CursorPage(emptyList(), 0, null)) }.also { it.refresh(); testScheduler.runCurrent() }.state.value.items::class)
    }
}
