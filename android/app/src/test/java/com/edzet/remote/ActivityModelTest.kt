package com.edzet.remote

import org.junit.Assert.*
import org.junit.Test

class ActivityModelTest {
    private val calls = List(15) {
        ChatActivity("2-$it", if (it % 2 == 0) "edzet_browser_status" else "Read file",
            if (it == 4 || it == 10) "failed" else "done", "")
    }
    private val thinking = ChatActivity("2-t", "", "running", "", thought = true)

    @Test fun groupedStatusTracksLastRunningToolAndCountsFailures() {
        val summary = ActivitySummary(calls)
        assertEquals("15 tool calls", summary.label)
        assertEquals("2 failed", summary.badge)
        assertEquals("edzet_browser_status, Read file", summary.detail)
        val active = ActivitySummary(calls + calls[1].copy(status = "running"))
        assertEquals("Running", active.badge)
        assertEquals("Read file", active.detail)
        assertEquals("Failed", ActivitySummary(calls.filter { it.status == "failed" }).badge)
        assertEquals("Stopped", ActivitySummary(listOf(calls.first().copy(status = "cancelled"))).badge)
    }

    @Test fun thoughtsAndDelegationSplitBursts() {
        val groups = activityGroups(calls + thinking + calls.take(1) +
            calls.first().copy(title = "edzet_delegate_task") + calls.take(2))
        assertEquals(listOf(15, 1, 1, 1, 2), groups.map { it.size })
    }

    @Test fun timingSurvivesPollsAndDefersToPersistedMeasurements() {
        val history = ChatHistory()
        history.timed(listOf(thinking), 100)
        history.timed(listOf(thinking), 2000)
        val done = thinking.copy(status = "done")
        assertEquals(4, history.timed(listOf(done), 4050).single().seconds)
        assertEquals(4, history.timed(listOf(done), 9300).single().seconds)
        assertEquals(5, history.timed(listOf(done.copy(seconds = 5)), 9300).single().seconds)
        assertNull(history.timed(listOf(done.copy(id = "4-t")), 9500).single().seconds)
    }
}
