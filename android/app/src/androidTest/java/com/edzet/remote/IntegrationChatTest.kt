package com.edzet.remote

import android.content.res.Configuration
import android.graphics.Bitmap
import android.graphics.Canvas
import android.view.ContextThemeWrapper
import android.view.View
import android.view.ViewGroup
import android.widget.TextView
import androidx.test.platform.app.InstrumentationRegistry
import java.io.File
import java.lang.reflect.Proxy
import okhttp3.WebSocket
import org.json.JSONArray
import org.json.JSONObject
import org.junit.Test

// Detached full ChatScreen. Replace only the wire with a sink and deliver
// synthetic replies through Remote.receive. Never start a socket or an activity.
class IntegrationChatTest {
    @Test fun groupedTurn() {
        val runner = InstrumentationRegistry.getInstrumentation()
        runner.runOnMainSync {
            for ((theme, night) in listOf("light" to Configuration.UI_MODE_NIGHT_NO, "dark" to Configuration.UI_MODE_NIGHT_YES)) {
                val base = runner.targetContext
                val config = Configuration(base.resources.configuration).apply {
                    uiMode = (uiMode and Configuration.UI_MODE_NIGHT_MASK.inv()) or night
                    screenWidthDp = 360
                    screenHeightDp = 759
                }
                val ctx = ContextThemeWrapper(base.createConfigurationContext(config), R.style.AppTheme)
                val remote = Remote(Invitation.resume("ws://127.0.0.1:8787", ByteArray(32))) { error("Unexpected disconnect") }
                fun field(name: String) = Remote::class.java.getDeclaredField(name).apply { isAccessible = true }
                (field("channel").get(remote) as Channel).handshake(ByteArray(32))
                field("socket").set(remote, Proxy.newProxyInstance(WebSocket::class.java.classLoader,
                    arrayOf(WebSocket::class.java)) { _, method, _ ->
                    when (method.name) {
                        "send" -> true
                        "cancel" -> null
                        else -> error(method.name)
                    }
                })
                fun reply(payload: JSONObject) {
                    check(remote.busy)
                    Remote::class.java.getDeclaredMethod("receive", Reply::class.java).apply {
                        isAccessible = true
                    }.invoke(remote, Reply(payload.put("ok", true)))
                }
                val prompt = "Create a document about business types in Maldives law"
                val model = "GPT-6.3-Astra"
                val settings = ChatSettings("codex", "gpt-6.3-astra", "low")
                val chat = ChatScreen(ctx, remote, Project("project", "story", emptyList()), null, {}, {})
                try {
                    val root = chat.view(ChatSnapshot("project", null, ChatThread("thread", prompt, settings),
                        emptyMap(), emptyMap(), mapOf((settings.harness to settings.model) to model)))
                    reply(JSONObject("""{"attachmentLimit":8388608,"skills":["proofread"],"providers":[{"id":"codex","label":"Codex","available":true}]}"""))
                    val activity = JSONArray().put(JSONObject("""{"id":"1-0","name":"thinking","title":"Thought","seconds":4,"status":"done"}"""))
                    for (i in 1..15) {
                        val failed = i == 5 || i == 11
                        activity.put(JSONObject().put("id", "1-$i").put("name", if (i % 2 == 1) "edzet_browser_status" else "edzet_get_document")
                            .put("title", if (i % 2 == 1) "Browser status" else "Read document")
                            .put("status", if (failed) "failed" else "done"))
                    }
                    reply(JSONObject().put("running", true).put("activity", activity)
                        .put("items", JSONArray().put(JSONObject().put("role", "user").put("text", prompt))))
                    fun capture(state: String) {
                        fun exact(dp: Int) = View.MeasureSpec.makeMeasureSpec(
                            (dp * ctx.resources.displayMetrics.density + .5f).toInt(), View.MeasureSpec.EXACTLY)
                        root.measure(exact(360), exact(759))
                        root.layout(0, 0, root.measuredWidth, root.measuredHeight)
                        val bitmap = Bitmap.createBitmap(root.width, root.height, Bitmap.Config.ARGB_8888)
                        root.draw(Canvas(bitmap))
                        File(ctx.filesDir, "integration-$theme-$state.png").outputStream().use {
                            check(bitmap.compress(Bitmap.CompressFormat.PNG, 100, it))
                        }
                        bitmap.recycle()
                    }
                    capture("collapsed")
                    val many = JSONArray()
                    repeat(55) { many.put(JSONObject().put("name", "private").put("status", "done")) }
                    check(parseActivity(many).size == 55 && parseActivity(many).all { it.title == "Tool call" })
                    fun View.walk(): Sequence<View> = sequence {
                        if (visibility != View.VISIBLE) return@sequence
                        yield(this@walk)
                        if (this@walk is ViewGroup) for (i in 0 until childCount) yieldAll(getChildAt(i).walk())
                    }
                    val group = root.walk().firstOrNull {
                        it.contentDescription?.contains("15 tool calls") == true || (it as? TextView)?.text?.toString() == "15 tool calls"
                    }
                    val button = generateSequence(checkNotNull(group)) { it.parent as? View }.first { it.isClickable }
                    fun count(label: String) = root.walk().filterIsInstance<TextView>().count { it.text.toString() == label }
                    check(count(prompt) == 1 && count("Thought for 4s") == 1)
                    check(count("2 failed") == 1 && count("edzet_browser_status") == 0)
                    check(button.performClick())
                    capture("expanded")
                    check(count("edzet_browser_status") == 8 && count("edzet_get_document") == 7)
                    check(count("Failed") == 2 && count("Done") == 13)
                    check(button.performClick() && count("Failed") == 0)
                    val draft = chat.snapshot().extras.getValue("thread")
                    draft.files.add(DraftFile("survey.html", byteArrayOf(65)))
                    draft.changed?.invoke()
                    capture("attachment")
                    check(root.walk().single { it.contentDescription == "Remove survey.html" }.performClick())
                    check(draft.files.isEmpty())
                    draft.reading = true
                    draft.changed?.invoke()
                    capture("reading")
                    draft.reading = false
                    draft.problem = "Choose up to 8 readable files, 8 MiB total."
                    draft.changed?.invoke()
                    capture("fileerror")
                    draft.problem = ""
                    draft.changed?.invoke()
                    val tools = ChatScreen::class.java.getDeclaredField("tools").apply { isAccessible = true }.get(chat) as ComposerTools
                    for (state in listOf("Listening…", "Transcribing…")) {
                        tools.voice(state)
                        capture(if (state.startsWith("L")) "listening" else "transcribing")
                    }
                    tools.voice("")
                    val result = ChatScreen::class.java.getDeclaredMethod("voiceResult", String::class.java, String::class.java)
                    result.isAccessible = true
                    result.invoke(chat, null, "Allow microphone access to dictate.")
                    capture("denied")
                    result.invoke(chat, "Coral", null)
                    result.invoke(chat, "reef", null)
                    check(chat.snapshot().drafts["thread"] == "Coral reef")
                    capture("dictated")
                    val panel = chat.optionsPanel(listOf("proofread", "summarize"), null) {}
                    (root as ViewGroup).removeAllViews()
                    root.addView(chat.transcriptReply("Survey results\n\nSite | **Count**\n--- | ---:\nދިވެހި | 3\nNorth | 5"))
                    capture("table")
                    root.removeAllViews()
                    root.addView(chat.transcriptFiles(ChatMessage("user", "Check this draft", "", files = listOf("survey.html", "coral.jpg"))))
                    capture("sent")
                    root.removeAllViews()
                    root.addView(panel)
                    capture("manual")
                    check(root.walk().filterIsInstance<TextView>().first { it.text == "Auto" }.performClick())
                    capture("auto")
                } finally {
                    chat.close()
                    remote.close()
                }
            }
        }
    }
}
