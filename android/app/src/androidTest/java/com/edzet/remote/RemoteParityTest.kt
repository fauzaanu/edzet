package com.edzet.remote

import android.content.res.Configuration
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.pdf.PdfDocument
import android.view.ContextThemeWrapper
import android.view.View
import android.view.ViewGroup
import android.widget.EditText
import android.widget.ImageView
import android.widget.TextView
import androidx.core.view.descendants
import androidx.test.core.app.ActivityScenario
import androidx.test.platform.app.InstrumentationRegistry
import java.io.ByteArrayOutputStream
import java.io.File
import java.lang.reflect.Proxy
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import okhttp3.WebSocket
import org.json.JSONObject
import org.junit.Test

class RemoteParityTest {
    private val runner = InstrumentationRegistry.getInstrumentation()
    private val doc = Document("d", "ދިވެހި 2026 (Draft 2)", "presentation")
    private val project = Project("p", "Island project", listOf(doc))

    private fun sink(): Remote {
        val link = Remote(Invitation.resume("ws://127.0.0.1:8787", ByteArray(32))) { error("Lost session") }
        fun field(name: String) = Remote::class.java.getDeclaredField(name).apply { isAccessible = true }
        (field("channel").get(link) as Channel).handshake(ByteArray(32))
        field("caps").set(link, CLIENT_CAPS.toSet())
        field("socket").set(link, Proxy.newProxyInstance(WebSocket::class.java.classLoader,
            arrayOf(WebSocket::class.java)) { _, method, _ ->
            when (method.name) {
                "send" -> true
                "cancel" -> null
                else -> error(method.name)
            }
        })
        return link
    }

    private fun Remote.receive(rid: Long, data: String) {
        Remote::class.java.getDeclaredMethod("receive", Reply::class.java).apply { isAccessible = true }
            .invoke(this, Reply(JSONObject(data).put("rid", rid).put("ok", true)))
    }

    @Test fun timeoutAndPushLeaveOtherRequestsAlive() {
        val timeout = CountDownLatch(1)
        var replies = 0
        var pushes = 0
        lateinit var link: Remote
        var other = 0L
        runner.runOnMainSync {
            link = sink()
            link.listener = { if (it.topic == Topic.CHAT) pushes++ }
            link.sendRich("messages", project, timeoutMs = 50) {
                if (it.json.optString("error") == "timeout") timeout.countDown()
            }
            other = link.sendRich("sidebar", project) { replies++ }
            link.receive(0, """{"push":"chat","data":{"threadId":"t"},"seq":1}""")
        }
        check(timeout.await(3, TimeUnit.SECONDS))
        runner.runOnMainSync {
            link.receive(1, "{}")
            link.receive(other, "{}")
            check(pushes == 1 && replies == 1)
            link.close()
        }
    }

    private fun capture(root: View, name: String, width: Int = 360, height: Int = 760) {
        val ui = StudioUi(root.context)
        fun exact(n: Int) = View.MeasureSpec.makeMeasureSpec(ui.dp(n), View.MeasureSpec.EXACTLY)
        repeat(2) {
            root.measure(exact(width), exact(height))
            root.layout(0, 0, root.measuredWidth, root.measuredHeight)
        }
        val image = Bitmap.createBitmap(root.width, root.height, Bitmap.Config.ARGB_8888)
        image.eraseColor(ui.p.chrome)
        root.draw(Canvas(image))
        File(root.context.filesDir, "parity-$name.png").outputStream().use {
            check(image.compress(Bitmap.CompressFormat.PNG, 100, it))
        }
        image.recycle()
    }

    private fun Remote.latest(data: String) {
        val next = Remote::class.java.getDeclaredField("nextRid").apply { isAccessible = true }.getLong(this)
        receive(next - 1, data)
    }

    @Test fun mountedChatAndReader() {
        ActivityScenario.launch(MainActivity::class.java).use { scenario ->
            scenario.onActivity { activity ->
                for (night in listOf(false, true)) {
                    val config = Configuration(runner.targetContext.resources.configuration).apply {
                        uiMode = if (night) Configuration.UI_MODE_NIGHT_YES else Configuration.UI_MODE_NIGHT_NO
                        screenWidthDp = 360
                    }
                    val ctx = ContextThemeWrapper(runner.targetContext.createConfigurationContext(config), R.style.AppTheme)
                    val remote = sink()
                    val chat = ChatScreen(ctx, remote, project, null, {}, {})
                    val shell = WorkspaceShell(ctx, {}, {}, {})
                    val library = Library(ctx, project, Filter(), {}, {}, {}, canSwitchProjects = true)
                    library.watchSidebar(remote)
                    shell.mount(Tab.FILES, library.view())
                    val canvas = CanvasReader(ctx, CanvasBoard(), true, {})
                    shell.mount(Tab.WORKSPACE, canvas)
                    val base = Remote::class.java.getDeclaredField("nextRid").apply { isAccessible = true }.getLong(remote)
                    val content = chat.view(ChatSnapshot("p", null, ChatThread("t", "Review", ChatSettings("codex")),
                        mapOf("t" to "ދިވެހި 2026 (Draft 2)"), emptyMap(), emptyMap()))
                    shell.mount(Tab.CHAT, content)
                    remote.listener = chat::push
                    remote.receive(base, """{"providers":[{"id":"codex","label":"Codex"}],"skills":["review"]}""")
                    remote.receive(base + 1, "{}")
                    remote.receive(base + 2, """{"items":[{"taskId":"a","title":"Check citations","status":"running","role":"Reviewer"}]}""")
                    remote.receive(base + 3, """{"items":[{"id":"s","threadId":"t","title":"Check again tomorrow","dueAt":"2026-12-25"}]}""")
                    remote.receive(base + 4, """{"running":true,"origin":"desktop","runId":"r","items":[{"role":"user","text":"Review ރިޕޯޓް — A1"}],"queued":[{"id":"q","text":"Summarize"}]}""")
                    remote.receive(0, """{"push":"follow","seq":1,"data":{"projectId":"p","documentId":"d","label":"Field notes"}}""")
                    val edit = (content as ViewGroup).descendants.filterIsInstance<EditText>().single()
                    edit.setSelection(3)
                    shell.select(Tab.FILES)
                    activity.setContentView(shell.view)
                    capture(shell.view, "files-$night")
                    val quota = shell.view.descendants.filterIsInstance<TextView>().single { it.text == "Usage" }.parent as View
                    check(quota.performClick())
                    remote.receive(1, """{"entries":[{"label":"Codex","available":true,"quota":[{"group":"Daily","leftPercent":68}]}]}""")
                    capture(shell.view, "usage-$night")
                    check(shell.view.descendants.filterIsInstance<TextView>().any { "68% left" in it.text })
                    shell.select(Tab.CHAT)
                    capture(shell.view, "chat-$night")
                    check(content.descendants.filterIsInstance<TextView>().any { it.text == "Steer now" && it.isEnabled })
                    shell.select(Tab.WORKSPACE)
                    capture(shell.view, "canvas-$night", 320)
                    val addNote = canvas.descendants.single { it.contentDescription == "Add sticky note" }
                    val bounds = android.graphics.Rect(0, 0, addNote.width, addNote.height)
                    canvas.offsetDescendantRectToMyCoords(addNote, bounds)
                    check(bounds.right <= canvas.width && bounds.width() >= StudioUi(ctx).dp(48))
                    shell.resize(640)
                    capture(shell.view, "rail-$night", 640)
                    shell.resize(920)
                    capture(shell.view, "split-$night", 920)
                    shell.resize(360)
                    shell.select(Tab.CHAT)
                    val queue = content.descendants.filterIsInstance<TextView>().single { it.text == "Queue" }
                    check(queue.isEnabled && queue.performClick())
                    check(edit.text.isNotEmpty())
                    remote.latest("""{"queued":[{"id":"q","text":"Summarize"},{"id":"q2","text":"Next"}]}""")
                    check(edit.text.isEmpty())
                    edit.setText("ދިވެހި 2026 (Draft 2)")
                    edit.setSelection(3)
                    check(content.descendants.filterIsInstance<TextView>().single { it.text == "Steer now" }.performClick())
                    chat.disconnected()
                    shell.connected(false, true)
                    capture(shell.view, "offline-$night")
                    check(edit.selectionStart == 3 && edit.text.toString().startsWith("ދިވެހި"))
                    val quick = Pairing("wss://test.trycloudflare.com", "p", "Island project", ByteArray(32))
                    capture(Screens(ctx).connection(quick, true, false, "", {}, {}, {}), "quick-$night")
                    capture(Screens(ctx).connection(quick, false, false, "", null, {}, {}, failures = 3,
                        rescan = {}), "rescan-$night")
                    chat.close()
                    remote.close()
                }
            }
        }
    }

    @Test fun deckAndSwitcher() {
        val bytes = ByteArrayOutputStream()
        val pdf = PdfDocument()
        try {
            repeat(3) { i ->
                val page = pdf.startPage(PdfDocument.PageInfo.Builder(640, 360, i + 1).create())
                page.canvas.drawColor(android.graphics.Color.rgb(220, 235 - i * 12, 254))
                page.canvas.drawText("Island survey · ${i + 1}", 40f, 100f, android.graphics.Paint().apply { textSize = 32f })
                pdf.finishPage(page)
            }
            pdf.writeTo(bytes)
        } finally { pdf.close() }
        ActivityScenario.launch(MainActivity::class.java).use { scenario ->
            lateinit var view: ViewGroup
            scenario.onActivity { activity ->
                view = DeckPager(activity, descriptor = memoryPdf(activity, bytes.toByteArray()),
                    ready = {}, failed = { error("Invalid test deck") }).view
                activity.setContentView(view)
            }
            val deadline = android.os.SystemClock.uptimeMillis() + 5000L
            var ready = false
            while (!ready && android.os.SystemClock.uptimeMillis() < deadline) {
                Thread.sleep(50)
                scenario.onActivity { ready = view.descendants.filterIsInstance<ImageView>().count { it.drawable != null } >= 6 }
            }
            check(ready)
            scenario.onActivity { activity ->
                capture(view, "deck")
                check(view.descendants.first { it.contentDescription == "Next slide" }.performClick())
                check(view.descendants.filterIsInstance<TextView>().any { it.text == "Slide 2 of 3" })
                val link = sink()
                val dialog = QuickSwitcher(activity).open(project, link, listOf("d"), {}, {}, {})
                capture(dialog.window!!.decorView, "switcher", 360, 600)
                dialog.dismiss()
                val task = AgentTask("a", "Check sources", "running", "", "Reviewer", "Codex", 2400)
                val inspector = SubagentInspector(activity, link, project, "t", task).open()
                link.receive(3, """{"readOnly":true,"items":[{"role":"assistant","text":"Reviewed the citations."},
                    {"role":"user","text":"Check references."}],"running":true,"stream":"Checking the final page…"}""")
                val inspectorView = inspector.window!!.decorView as ViewGroup
                capture(inspectorView, "inspector", 360, 380)
                check(inspectorView.descendants.none { it is EditText })
                check(inspectorView.descendants.filterIsInstance<TextView>().any { "Reviewed the citations." in it.text })
                inspector.dismiss()
                link.close()
            }
        }
    }
}
