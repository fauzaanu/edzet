package com.edzet.remote

import org.junit.Assert.*
import org.junit.Test

class ChatHistoryTest {
    private val question = ChatMessage("user", "ސުވާލު", "")
    private val answer = ChatMessage("assistant", "Answer", "done")

    @Test fun latestAndEarlierPagesReadOldestFirstWithoutDroppingRepeatedTurns() {
        val history = ChatHistory()
        assertTrue(history.update(listOf(answer, question), "older", false))
        assertEquals(listOf(question, answer), history.messages)
        assertEquals("older", history.cursor)
        assertTrue(history.update(listOf(answer, question), "", true))
        assertEquals(listOf(question, answer, question, answer), history.messages)
        assertEquals("", history.cursor)
    }

    @Test fun streamingPollPreservesEarlierPagesAndTheirCursor() {
        val history = ChatHistory()
        history.update(listOf(question), "p2", false)
        history.update(listOf(answer, question), "p3", true)
        assertFalse(history.update(listOf(question), "p2", false))
        assertEquals("p3", history.cursor)
        assertEquals(listOf(question, answer, question), history.messages)
    }

    @Test fun movedBoundaryInvalidatesEarlierPagesEvenWhenLatestTextRepeats() {
        val history = ChatHistory()
        history.update(listOf(question), "p2", false)
        history.update(listOf(answer), "", true)
        assertTrue(history.update(listOf(question), "new", false))
        assertEquals(listOf(question), history.messages)
        assertEquals("new", history.cursor)
    }

    @Test fun emptyMessageStillHasTerminalStatus() {
        assertEquals("Stopped", ChatMessage("assistant", "", "cancelled").outcome)
        assertEquals("Failed", ChatMessage("assistant", "", "failed").outcome)
        assertEquals("Tool result", ChatMessage("tool", "Result", "done").speaker)
        assertEquals("", answer.outcome)
    }

    @Test fun defaultResetAndExplicitModelAreDistinctFromOmittedSettings() {
        assertEquals(mapOf("harness" to "local"), ChatSettings("local").fields())
        assertEquals(mapOf("harness" to "local", "model" to "", "effort" to ""),
            ChatSettings("local", explicit = true).fields())
        assertEquals(mapOf("harness" to "local", "model" to "model-a", "effort" to "high"),
            ChatSettings("local", "model-a", "high").fields())
    }

    @Test fun thinkingLevelOnlyCarriesWithinTheSameProviderAndModel() {
        val settings = ChatSettings("local", "a", "high")
        val model = ChatModel("a", "A", listOf("low", "high"))
        assertEquals("high", model.preferredEffort(settings, "local"))
        assertEquals("low", model.preferredEffort(settings, "other"))
        assertEquals("low", model.copy(id = "b").preferredEffort(settings, "local"))
        assertEquals("medium", model.copy(efforts = listOf("medium")).preferredEffort(settings, "local"))
        assertEquals("", model.copy(efforts = emptyList()).preferredEffort(settings, "local"))
    }

    @Test fun activityChangesIndependentlyOfMessageTextAndSurvivesPagination() {
        val history = ChatHistory()
        val call = ChatActivity("opaque", "Read document", "running", "In progress")
        assertTrue(history.updateActivity(listOf(call), false))
        assertFalse(history.updateActivity(listOf(call), false))
        assertFalse(history.updateActivity(emptyList(), true))
        assertEquals("Read document · Running", history.activity.single().heading)
        assertTrue(history.updateActivity(listOf(call.copy(status = "done")), false))
        assertEquals("Read document · Done", history.activity.single().heading)
        assertTrue(history.updateActivity(emptyList(), false))
        assertTrue(history.activity.isEmpty())
    }

    @Test fun activityNeverUsesAnOpaqueIdOrUnknownStatusAsDisplayText() {
        val activity = ChatActivity("private-id", "", "unknown-status", "")
        assertEquals("Activity", activity.heading)
        assertEquals("Activity · Failed", activity.copy(status = "failed").heading)
    }

    @Test fun chatTitlesCountUnicodeCodePointsAndRejectBlankOrControlText() {
        assertTrue(validChatTitle("ސުވާލު"))
        assertTrue(validChatTitle("🌊".repeat(200)))
        assertFalse(validChatTitle("🌊".repeat(201)))
        assertFalse(validChatTitle("   "))
        assertFalse(validChatTitle("A\nB"))
    }
}
