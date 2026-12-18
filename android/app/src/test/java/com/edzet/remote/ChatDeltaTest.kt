package com.edzet.remote

import org.junit.Assert.*
import org.junit.Test

class ChatDeltaTest {
    @Test fun mergesStreamDeltaWithUtf8ByteOffsetsIncludingThaana() {
        val state = ChatDeltaState()
        // Initial non-delta snapshot with Dhivehi (Thaana = 3 UTF-8 bytes per char)
        val first = state.merge(isDelta = false, fullStream = "ސަލާމް")
        assertTrue(first.streamChanged)
        assertEquals("ސަލާމް", first.stream)
        assertEquals("ސަލާމް".toByteArray(Charsets.UTF_8).size, state.streamOffset)

        // Incremental delta append
        val second = state.merge(isDelta = true, streamDelta = " ދުނިޔެ!")
        assertTrue(second.streamChanged)
        assertEquals("ސަލާމް ދުނިޔެ!", second.stream)
        assertEquals("ސަލާމް ދުނިޔެ!".toByteArray(Charsets.UTF_8).size, state.streamOffset)

        // Empty delta poll -> unchanged
        val third = state.merge(isDelta = true, streamDelta = "")
        assertFalse(third.streamChanged)
        assertEquals("ސަލާމް ދުނިޔެ!", third.stream)
    }

    @Test fun mergesActivityDeltaByIdAndSupportsReset() {
        val state = ChatDeltaState()
        val a1 = ChatActivity("1-0", "Read file", "running", "In progress")
        val a2 = ChatActivity("1-1", "Edit file", "running", "In progress")

        val r1 = state.merge(isDelta = false, fullStream = "", fullActivity = listOf(a1))
        assertTrue(r1.activityChanged)
        assertEquals(1, state.activityCount)

        // Update existing activity id in-place + append a new one
        val r2 = state.merge(
            isDelta = true,
            activityDelta = listOf(a1.copy(status = "done", summary = "Tool completed"), a2),
        )
        assertTrue(r2.activityChanged)
        assertEquals(2, r2.activity.size)
        assertEquals("done", r2.activity[0].status)
        assertEquals("Edit file", r2.activity[1].title)

        // Stream reset replaces buffer cleanly
        val r3 = state.merge(isDelta = true, streamDelta = "Fresh start", streamReset = true)
        assertTrue(r3.streamChanged)
        assertEquals("Fresh start", r3.stream)

        state.reset()
        assertEquals(0, state.streamOffset)
        assertEquals(0, state.activityCount)
        assertEquals("", state.streamText)
    }
}
