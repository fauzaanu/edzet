package com.edzet.remote

import android.content.res.Configuration
import android.graphics.Bitmap
import android.graphics.Canvas
import android.view.ContextThemeWrapper
import android.view.View
import android.widget.LinearLayout
import android.widget.TextView
import androidx.test.platform.app.InstrumentationRegistry
import java.io.File
import java.time.Instant
import org.junit.Assert.assertTrue
import org.junit.Test

class TranscriptViewTest {
    @Test fun renderTimeline() {
        val instrumentation = InstrumentationRegistry.getInstrumentation()
        instrumentation.runOnMainSync {
            for (night in listOf(false, true)) {
                val config = Configuration().apply {
                    uiMode = if (night) Configuration.UI_MODE_NIGHT_YES else Configuration.UI_MODE_NIGHT_NO
                    fontScale = 1f
                }
                val context = instrumentation.targetContext.createConfigurationContext(config)
                val ui = StudioUi(ContextThemeWrapper(context, R.style.AppTheme))
                with(ui) {
                    val remote = Remote(Invitation.resume("ws://localhost:8080", ByteArray(32) { 1 })) {}
                    val screen = ChatScreen(ctx, remote, Project("test", "story", emptyList()), null, {}, {})
                    fun field(name: String) = ChatScreen::class.java.getDeclaredField(name).apply { isAccessible = true }
                    val scroll = field("scroll").get(screen) as TranscriptScroll
                    val body = field("body").get(screen) as LinearLayout
                    val history = field("history").get(screen) as ChatHistory
                    val live = field("live").get(screen) as TextView
                    val user = ChatMessage("user", "Create a document about business types in Maldives law", "")
                    val reply = ChatMessage("assistant", "## Business types\n\n- **Company** or *partnership*\n- Sole proprietor\n\n> Check the register\n\nދިވެހި ޖުމްލަ\n\n`inline` ~~removed~~\n```\nval code = 1\n```",
                        "done", harness = "codex", model = "GPT-6.3-Astra", createdAt = Instant.now().toString())
                    field("settings").set(screen, ChatSettings("codex", "GPT-6.3-Astra"))
                    field("providers").set(screen, listOf(ChatChoice("codex", "Codex")))
                    fun draw(name: String, width: Int = 342, height: Int = 520) {
                        ChatScreen::class.java.getDeclaredMethod("render").apply { isAccessible = true }.invoke(screen)
                        scroll.measure(View.MeasureSpec.makeMeasureSpec(dp(width), View.MeasureSpec.EXACTLY),
                            View.MeasureSpec.makeMeasureSpec(dp(height), View.MeasureSpec.EXACTLY))
                        scroll.layout(0, 0, dp(width), dp(height))
                        if (InstrumentationRegistry.getArguments().getString("transcript") == "capture") {
                            val bitmap = Bitmap.createBitmap(scroll.width, scroll.height, Bitmap.Config.ARGB_8888)
                            bitmap.eraseColor(p.canvas)
                            scroll.draw(Canvas(bitmap).apply { translate(0f, -scroll.scrollY.toFloat()) })
                            File(ctx.cacheDir, "transcript-$night-$name.png").outputStream().use {
                                bitmap.compress(Bitmap.CompressFormat.PNG, 100, it)
                            }
                            bitmap.recycle()
                        }
                    }
                    draw("empty")
                    history.update(listOf(user), "", false)
                    field("running").setBoolean(screen, true)
                    val activity = field("activity").get(screen) as LinearLayout
                    val events = listOf(ChatActivity("0", "Thought", "done", "", true, 4)) + List(15) {
                        ChatActivity("call-$it", if (it % 2 == 0) "edzet_browser_status" else "edzet_get_document",
                            if (it == 4 || it == 10) "failed" else "done", "")
                    }
                    activity.addView(ActivityViews(ctx, mutableSetOf()).render(events), FULL, WRAP)
                    draw("activity")
                    activity.removeAllViews()
                    live.visibility = View.VISIBLE
                    live.text = transcriptMarkdown("Here is the **first** section…")
                    draw("stream")
                    assertTrue(body.getChildAt(0).width <= body.width * .8f)
                    field("running").setBoolean(screen, false)
                    live.visibility = View.GONE
                    history.update(listOf(reply, user), "", false)
                    draw("settled")
                    history.update(listOf(reply.copy(status = "failed", model = "Long model ".repeat(12),
                        harness = "claude", text = "x".repeat(60)), user.copy(text = "ދިވެހި ޖުމްލަ"),
                        reply.copy(status = "cancelled", text = "", harness = "", model = "", activity = events)), "page", false)
                    draw("earlier", 286)
                    history.update(List(12) { user }, "", false)
                    draw("long", 900, 300)
                    assertTrue(body.width <= dp(720) + 1)
                    assertTrue(scroll.nearBottom())
                    scroll.scrollTo(0, 0)
                    assertTrue(!scroll.nearBottom())
                    scroll.scrollTo(0, body.height - scroll.height - dp(47))
                    assertTrue(scroll.nearBottom())
                    scroll.scrollTo(0, body.height - scroll.height - dp(49))
                    assertTrue(!scroll.nearBottom())
                }
            }
        }
    }
}
