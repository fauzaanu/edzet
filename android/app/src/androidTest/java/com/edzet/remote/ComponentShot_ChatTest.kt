package com.edzet.remote

import android.view.View
import android.widget.EditText
import android.widget.ScrollView
import android.widget.TextView
import androidx.core.view.descendants
import androidx.core.view.doOnLayout
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.time.LocalDateTime
import java.time.ZoneId

class ComponentShot_ChatTest {
    private val codex = ChatChoice("codex", "Codex")
    private val claude = ChatChoice("claude", "Claude")
    private val review = AgentTask("review", "Check quarterly totals", "running", "", "review", "GPT-5", 14000)
    private val copy = AgentTask("copy", "Review the Dhivehi draft", "done", "", "research", "Sonnet 4", 9000)
    private val queued = listOf(Queued("a", "Add the source notes", ""), Queued("b", "Export a PDF", ""))
    private val first = CompactGroup(
        ChatActivity("t1", "Thought", "done", "", true, 8),
        listOf("Read file", "Search files", "Read file", "Edit files", "Command", "Read file")
            .mapIndexed { i, name -> ChatActivity("a$i", name, when (i) {
                4 -> "failed"
                5 -> "running"
                else -> "done"
            }, "") },
    )
    private val second = CompactGroup(
        ChatActivity("t2", "Thought", "done", "", true, 3),
        listOf(
            ChatActivity("b1", "Read file", "done", ""),
            ChatActivity("b2", "Edit files", "done", ""),
            ChatActivity("b3", "edzet_check_dhivehi", "failed", ""),
            ChatActivity("b4", "Read file", "done", ""),
            ChatActivity("b5", "edzet_update_document", "running", ""),
        ),
    )

    @Test fun stream() {
        ComponentShotHelper.captureBothThemes("chat-stream", 412, 960) { ctx, _ ->
            with(StudioUi(ctx)) {
                val due = LocalDateTime.of(2026, 12, 30, 9, 30).atZone(ZoneId.systemDefault()).toInstant()
                val schedule = FollowUp("check", "Check the final figures before publication.", due.toString(), false)
                val timeline = column().apply {
                    inset(16, 16, 8)
                    addView(transcriptBubble("ރިޕޯޓު ޗެކް ކޮށްދީބަލަ — Q4 Report"))
                    space(14)
                    addView(transcriptIdentity("codex", "GPT-5", codex), FULL, WRAP)
                    addView(CompactToolGroupView(ctx, first), FULL, WRAP)
                    addView(CompactToolGroupView(ctx, second, expanded = true), FULL, WRAP)
                    space(8)
                    addView(transcriptReply("I updated the summary and started two checks."), FULL, WRAP)
                    space(12)
                    addView(SubagentGroupView(ctx, { if (it.id == review.id) codex else claude }, {}).apply {
                        bind(listOf(review, copy))
                    }, FULL, WRAP)
                    space(14)
                    addView(ScheduledFollowupView(ctx, schedule) {}, FULL, WRAP)
                }
                val scroll = ScrollView(ctx).apply { addView(timeline, FULL, WRAP) }
                column().apply {
                    layoutDirection = View.LAYOUT_DIRECTION_LTR
                    setBackgroundColor(p.chrome)
                    addView(ChatTopHeaderView(ctx, "Chat", "Q4 Report", true, 2, "codex",
                        onSwitch = {}, onAgents = {}, onFollow = {}, onHistory = {}, onNewChat = {}), FULL, WRAP)
                    fill(scroll)
                    addView(FollowToastView(ctx, "Q4 Report", {}, {}))
                    space(10)
                    addView(column().apply {
                        inset(16)
                        addView(QueuedMessagesView(ctx, {}, {}).apply { bind(queued, true) }, FULL, WRAP)
                        space(8)
                        addView(ActiveRunActionsView(ctx, {}, {}).apply { bind(true, true) }, FULL, WRAP)
                    }, FULL, WRAP)
                    addView(composerPanel(
                        composerField().apply { setText("Keep the summary under 100 words.") },
                        View(ctx).apply { visibility = View.GONE }, View(ctx).apply { visibility = View.GONE },
                        ChatModelButton(ctx).apply { selection(codex, "GPT-5", "Low") },
                        ComposerAction(ctx).apply { update(true, false, false, true) },
                        ComposerTools(ctx, {}, {}, {}, {}),
                    ), FULL, WRAP)
                    doOnLayout {
                        assertTrue("Timeline should show the entire scheduled follow-up", timeline.height <= scroll.height)
                        assertFalse(descendants.any { v -> v.contentDescription == "Close chat" })
                        assertTrue(descendants.filterIsInstance<TextView>().any { v ->
                            v.text.toString() == "2 running" && v.width > 0
                        })
                    }
                }
            }
        }
    }

    @Test fun inspector() {
        ComponentShotHelper.captureBothThemes("chat-subagent-inspector", 412, 892) { ctx, _ ->
            val prompt = "Compare the totals in Q4 Report with the ledger. Flag any differences before publication."
            val calls = listOf(
                ChatActivity("c1", "edzet_get_document", "done", ""),
                ChatActivity("c2", "edzet_read_range", "done", ""),
                ChatActivity("c3", "Search files", "running", ""),
            )
            val reply = ChatMessage("assistant",
                "The report and the ledger both show **1,284 orders** for the quarter.\n\n" +
                    "### Monthly totals\n\nOctober — 418\nNovember — 392\nDecember — 474\n\n" +
                    "I’m checking whether the two December refunds appear in the final export.",
                "running", activity = listOf(first.thought!!) + calls)
            SubagentInspectorView(ctx, {}, {}).apply {
                bind(review, "Q4 Report", codex, prompt, listOf(ChatMessage("user", prompt, "done"), reply))
                descendants.filterIsInstance<CompactToolGroupView>().single().showSteps(true)
                doOnLayout {
                    assertFalse(descendants.any { v -> v is EditText })
                    assertTrue(descendants.any { v -> v.contentDescription == "Cancel sub-agent" })
                    assertEquals(1, descendants.filterIsInstance<TextView>().count { v -> v.text.toString() == prompt })
                }
            }
        }
    }

    @Test fun disclosureAndActions() {
        val runner = InstrumentationRegistry.getInstrumentation()
        runner.runOnMainSync {
            val ctx = runner.targetContext
            val group = CompactToolGroupView(ctx, second)
            assertFalse(group.isExpanded)
            group.descendants.single { it.contentDescription == "Inspect 1 failed call" }.performClick()
            assertTrue(group.isExpanded)
            assertTrue(group.descendants.filterIsInstance<TextView>().any {
                it.text.toString() == "edzet_check_dhivehi · Failed"
            })
            group.showSteps(false)
            assertFalse(group.descendants.any { it.isSelected })
            val changes = mutableListOf<String>()
            val queue = QueuedMessagesView(ctx, { changes += "steer ${it.id}" }, { changes += "remove ${it.id}" })
            queue.bind(queued, true)
            queue.descendants.single { it.contentDescription == "Queued · 2" }.performClick()
            assertTrue(queue.expanded)
            queue.descendants.filterIsInstance<TextView>().last { it.text == "Steer now" }.performClick()
            queue.descendants.filterIsInstance<TextView>().first { it.text == "Remove" }.performClick()
            assertEquals(listOf("steer b", "remove a"), changes)
            queue.bind(emptyList(), false)
            assertEquals(View.GONE, queue.visibility)
            val actions = ActiveRunActionsView(ctx, {}, {})
            actions.bind(true, true)
            assertEquals(View.VISIBLE, actions.visibility)
            actions.bind(false, true)
            assertEquals(View.GONE, actions.visibility)
            val follows = mutableListOf<Boolean>()
            val header = ChatTopHeaderView(ctx, "Chat", "Q4 Report", false, 0, "codex",
                onSwitch = {}, onAgents = {}, onFollow = { follows += it },
                onHistory = {}, onNewChat = {}, onClose = {})
            header.descendants.single { it.contentDescription == "Follow agent" }.performClick()
            header.descendants.single { it.contentDescription == "Stop following" }.performClick()
            assertEquals(listOf(true, false), follows)
            assertTrue(header.descendants.any { it.contentDescription == "Close chat" })
            val inspector = SubagentInspectorView(ctx, {}, { changes += "cancel ${it.id}" })
            inspector.bind(review, "Q4 Report", codex, "", emptyList())
            inspector.descendants.single { it.contentDescription == "Cancel sub-agent" }.performClick()
            assertEquals("cancel review", changes.last())
            inspector.bind(copy, "Q4 Report", claude, "", emptyList())
            assertFalse(inspector.descendants.any { it.contentDescription == "Cancel sub-agent" })
        }
    }
}
