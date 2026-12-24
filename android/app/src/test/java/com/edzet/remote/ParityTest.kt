package com.edzet.remote

import java.util.Base64
import org.json.JSONObject
import org.junit.Assert.*
import org.junit.Test

class ParityTest {
    private val project = Project("p", "Project", emptyList())
    private val key = ByteArray(32) { 8 }
    private val hint = "ws://192.168.1.12:51234"

    @Test fun pushDecoderSeparatesTopicsFromRepliesAndDetectsMissingFrames() {
        assertTrue(CLIENT_CAPS.containsAll(listOf("push", "parity_v1")))
        val decoder = PushDecoder()
        val frame = JSONObject().put("data", JSONObject().put("projectId", "p")).put("ts", 52)
        Topic.entries.forEachIndexed { i, topic ->
            frame.put("rid", 0).put("push", topic.name.lowercase()).put("seq", i + 1)
            val event = decoder.decode(frame)!!
            assertEquals(topic, event.topic)
            assertEquals(52L, event.ts)
            assertFalse(event.resync)
            assertNull(decoder.decode(frame))
        }
        assertNull(decoder.decode(frame.put("rid", 2).put("seq", 9)))
        assertTrue(decoder.decode(frame.put("rid", 0))!!.resync)
        assertNull(decoder.decode(frame.put("push", "unsupported")))
    }

    @Test fun timeoutsCancelOnceAndOnlySettleTheMatchingRequest() {
        val calls = mutableMapOf(7L to "slow", 8L to "chat")
        val cancelled = mutableListOf<Long>()
        val completed = mutableListOf<String>()
        repeat(2) {
            expireRequest(calls, 7, { cancelled += it; calls.remove(it) }) {
                val reply = timeoutReply().json
                assertFalse(reply.getBoolean("ok"))
                assertEquals("timeout", reply.getString("error"))
                completed += it
            }
        }
        assertEquals(listOf(7L), cancelled)
        assertEquals(listOf("slow"), completed)
        assertEquals("chat", calls[8L])
    }

    @Test fun qrPrefersOnlyValidatedLocalHintsAndRetainsFallback() {
        val origin = "wss://a.trycloudflare.com"
        val prefix = "edzet-remote-v1\n$origin\n" + Base64.getUrlEncoder().withoutPadding().encodeToString(key)
        assertNull(Invitation.parse(prefix).local())
        val scanned = Invitation.parse("$prefix\n$hint")
        assertEquals(phoneUrl(origin), scanned.endpoint)
        assertEquals(phoneUrl(hint), scanned.local()!!.endpoint)
        assertArrayEquals(scanned.key, scanned.local()!!.key)
        listOf("ws://8.8.8.8:80", "ws://10.0.0.2:80/private", "wss://domain.invalid", "$hint\nextra")
            .forEach { bad -> assertTrue(runCatching { Invitation.parse("$prefix\n$bad") }.isFailure) }
        assertEquals(listOf(1000L, 2500L, 4000L, null), (0..3).map(::pairingDelay))
    }

    @Test fun quickLifetimeAndNegotiatedPairingMetadataSurviveResume() {
        val quick = Pairing("wss://a.trycloudflare.com", "", "", key)
        assertTrue(quick.ephemeral)
        val record = Pairing("wss://example.invalid", "", "", key)
        assertFalse(record.ephemeral)
        record.update(JSONObject().put("mode", "cloudflare_quick").put("ephemeral", true).put("lanHint", hint))
        assertTrue(record.ephemeral)
        assertEquals("cloudflare_quick", record.mode)
        assertEquals(phoneUrl(hint), record.invitation().local()!!.endpoint)
        record.update(JSONObject().put("mode", "cloudflare_named").put("ephemeral", false).put("lanHint", "invalid"))
        assertFalse(record.ephemeral)
        assertNull(record.invitation().local())
    }

    @Test fun deviceScopeAndParityFieldNames() {
        assertEquals(mapOf("op" to "usage", "refresh" to false),
            buildRemoteRequestFields("usage", project, null, mapOf("refresh" to false)))
        val subscribe = buildRemoteRequestFields("subscribe", project, null, mapOf("thread" to "t", "follow" to true))
        assertEquals(setOf("op", "projectId", "thread", "follow"), subscribe.keys)
        val steer = buildRemoteRequestFields("steer", project, Document("d", "", "note"),
            mapOf("message" to "Continue", "thread" to "t", "model" to "a", "harness" to "b"))
        assertEquals("d", steer["documentId"])
        assertEquals("p", steer["projectId"])
    }

    @Test fun retainedDestinationSurvivesWidthAndConnectivityChanges() {
        val phone = WorkspaceState(Tab.CHAT, 599)
        assertFalse(phone.rail)
        val tablet = phone.copy(width = 600, online = false)
        assertTrue(tablet.rail)
        assertFalse(tablet.visible(Tab.WORKSPACE))
        val wide = tablet.copy(width = 840, online = true)
        assertTrue(wide.split)
        assertTrue(wide.visible(Tab.WORKSPACE))
        assertTrue(wide.visible(Tab.CHAT))
        assertFalse(wide.visible(Tab.FILES))
        assertFalse(wide.copy(tab = Tab.FILES).visible(Tab.CHAT))
    }

    @Test fun streamChecksUtf8BoundaryAndRunIdentity() {
        val store = ChatStore()
        val event = JSONObject().put("runId", "r").put("origin", "desktop")
            .put("streamDelta", "ދ").put("streamOffset", 2)
        assertTrue(store.append(event) { it })
        assertFalse(store.append(event) { it })
        assertFalse(store.append(event.put("streamOffset", 4).put("runId", "other")) { it })
        assertEquals("ދ", store.delta.streamText)
        assertEquals("desktop", store.origin)
        store.clearThread()
        assertEquals("", store.delta.streamText)
    }

    @Test fun queueAndSteerPreserveUnacknowledgedEdits() {
        val state = ChatStore()
        state.queue(JSONObject("""{"queued":[{"id":"q","text":"Review","createdAt":"today"}]}"""))
        assertEquals("q", state.queued.single().id)
        state.queue(JSONObject())
        assertEquals(1, state.queued.size)
        state.queue(JSONObject("""{"queued":[]}"""))
        assertTrue(state.queued.isEmpty())
        val draft = ComposerController()
        assertTrue(draft.canQueue("Review", 0, false))
        assertFalse(draft.canQueue("Review", 1, false))
        assertFalse(draft.canQueue("Review", 0, true))
        assertFalse(draft.acknowledged("Review", "Review again"))
        draft.remember("t", 2, 5)
        assertEquals(2 to 3, draft.cursor("t", 3))
    }

    @Test fun subagentsAreUpsertedAndSchedulesAreThreadScoped() {
        val store = ChatStore()
        val task = JSONObject().put("taskId", "a").put("title", "Review").put("status", "running")
        store.task(task)
        assertTrue(store.tasks.values.single().running)
        store.task(task.put("status", "done"))
        assertFalse(store.tasks.values.single().running)
        store.schedules(JSONObject("""{"items":[{"id":"here","threadId":"t","paused":true},
            {"id":"gone","threadId":"t","status":"fired"},{"id":"other","threadId":"b"}]}"""), "t")
        assertEquals("here", store.schedules.single().id)
        assertTrue(store.schedules.single().paused)
        store.clearThread()
        assertTrue(store.tasks.isEmpty() && store.schedules.isEmpty())
    }

    @Test fun compactGroupKeepsThoughtProgressAndFailuresTogether() {
        val thought = ChatActivity("a", "", "done", "", true, 3)
        val call = ChatActivity("b", "Read file", "running", "")
        val group = compactGroups(listOf(thought, call, call.copy(id = "c", status = "failed"))).single()
        assertEquals(3, group.thought?.seconds)
        assertTrue(group.active)
        assertEquals(1, group.failures)
        assertEquals(2, group.calls.size)
    }

    @Test fun historyOnUnchangedFrameAndExplicitInputRejection() {
        val history = BrowserHistory()
        history.applyFrame(JSONObject("""{"canBack":false,"canForward":true}"""))
        assertFalse(history.permits("Back"))
        history.applyFrame(JSONObject("""{"unchanged":true,"canBack":true,"canForward":false}"""))
        assertTrue(history.permits("Back"))
        assertFalse(history.permits("Forward"))
        val input = BrowserInput()
        val command = BrowserCommand("input", extra = mapOf("text" to "ދިވެހި"))
        assertTrue(input.offer(command))
        assertFalse(input.offer(BrowserCommand("tap")))
        assertFalse(input.offer(BrowserCommand("back")))
        assertEquals(command, input.take())
        assertNull(input.take())
    }
}
