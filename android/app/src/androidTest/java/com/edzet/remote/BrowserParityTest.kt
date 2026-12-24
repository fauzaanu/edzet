package com.edzet.remote

import android.content.res.Configuration
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Color
import android.os.SystemClock
import android.util.Base64
import android.view.ContextThemeWrapper
import android.view.MotionEvent
import android.view.View
import android.view.ViewGroup
import android.widget.EditText
import android.widget.TextView
import androidx.core.view.descendants
import androidx.test.platform.app.InstrumentationRegistry
import java.io.ByteArrayOutputStream
import java.io.File
import org.json.JSONArray
import org.json.JSONObject
import org.junit.Test

class BrowserParityTest {
    private val runner = InstrumentationRegistry.getInstrumentation()

    @Test fun reconnectOnlyRequestsFrames() {
        runner.runOnMainSync {
            val ctx = ContextThemeWrapper(runner.targetContext, R.style.AppTheme)
            val commands = mutableListOf<String>()
            val panel = BrowserPanel(ctx, false, { false }) { command, _ -> commands += command.kind }
            panel.onVisibilityAggregated(true)
            panel.connected(false)
            panel.connected(true)
            panel.onVisibilityAggregated(true)
            check(commands == listOf("open", "frame"))
            panel.onVisibilityAggregated(false)
        }
    }

    @Test fun savedAndLive() {
        for (night in listOf(false, true)) {
            val config = Configuration(runner.targetContext.resources.configuration).apply {
                uiMode = if (night) Configuration.UI_MODE_NIGHT_YES else Configuration.UI_MODE_NIGHT_NO
            }
            val context = ContextThemeWrapper(runner.targetContext.createConfigurationContext(config), R.style.AppTheme)
            val ui = StudioUi(context)
            fun capture(name: String, view: View) {
                fun size(n: Int) = View.MeasureSpec.makeMeasureSpec(ui.dp(n), View.MeasureSpec.EXACTLY)
                view.measure(size(if (night) 320 else 412), size(520))
                view.layout(0, 0, view.measuredWidth, view.measuredHeight)
                val frame = Bitmap.createBitmap(view.width, view.height, Bitmap.Config.ARGB_8888)
                val canvas = Canvas(frame)
                canvas.drawColor(ui.p.canvas)
                view.draw(canvas)
                File(context.filesDir, "browser-parity-$night-$name.png").outputStream().use {
                    check(frame.compress(Bitmap.CompressFormat.PNG, 100, it))
                }
                frame.recycle()
            }
            fun ViewGroup.control(name: String) = descendants.first { it.contentDescription == name }
            val image = Bitmap.createBitmap(640, 480, Bitmap.Config.ARGB_8888)
            image.eraseColor(Color.rgb(180, 206, 222))
            val data = ByteArrayOutputStream()
            image.compress(Bitmap.CompressFormat.PNG, 100, data)
            image.recycle()
            val reply = JSONObject().put("ok", true).put("format", "browser")
                .put("width", 640).put("height", 480).put("image", Base64.encodeToString(data.toByteArray(), Base64.NO_WRAP))
            lateinit var panel: BrowserPanel
            lateinit var respond: (JSONObject) -> Unit
            val commands = mutableListOf<String>()
            runner.runOnMainSync {
                capture("empty", browserTrail(context, JSONArray()))
                val trail = browserTrail(context, JSONArray("""[
                    {"title":"Coral atlas"},{"title":"Lagoon study","parent":1,"active":true},
                    {"title":"ދިވެހި ފޮތް","parent":2},{"title":"Survey"},
                    {"title":"Notes from a reef survey with an unusually long title that wraps across multiple lines on a narrow phone screen","parent":1}
                ]""")) as ViewGroup
                fun titleVisible() = trail.descendants.filterIsInstance<TextView>().any { it.text == "Lagoon study" }
                capture("tree", trail)
                trail.control("Collapse Coral atlas, 2 direct children").performClick()
                check(!titleVisible())
                capture("fold", trail)
                val search = trail.descendants.filterIsInstance<EditText>().single()
                search.requestFocus()
                search.setText("lagoon")
                check(titleVisible())
                capture("filtered", trail)
                search.setText("absent")
                capture("none", trail)
                trail.control("Clear search").performClick()
                check(!titleVisible())
                trail.control("Reveal active tab").performClick()
                check(titleVisible())
                capture("reveal", trail)
                panel = BrowserPanel(context, night, { false }) { command, callback ->
                    commands.add(command.kind)
                    respond = callback
                }
                panel.onVisibilityAggregated(true)
                check(!panel.control("Back").isEnabled)
                capture("opening", panel)
                for (code in listOf("no_page", "blocked", "invalid", "too_large", "denied", "unavailable", "stale")) {
                    respond(JSONObject().put("error", code))
                    capture(code, panel)
                    panel.descendants.filterIsInstance<TextView>().first { it.text == "Try again" }.performClick()
                    check(commands.last() == "open")
                }
                respond(reply)
            }
            fun awaitFrame() {
                val deadline = SystemClock.uptimeMillis() + 3000
                var ready = false
                while (!ready && SystemClock.uptimeMillis() < deadline) {
                    SystemClock.sleep(20)
                    runner.runOnMainSync { ready = panel.control("Back").isEnabled }
                }
                check(ready)
            }
            try {
                awaitFrame()
                runner.runOnMainSync {
                    capture("live", panel)
                    val page = panel.descendants.single { it.javaClass.simpleName == "BrowserPage" }
                    fun tap(y: Float) {
                        val time = SystemClock.uptimeMillis()
                        for (action in listOf(MotionEvent.ACTION_DOWN, MotionEvent.ACTION_UP)) {
                            val event = MotionEvent.obtain(time, time, action, page.width / 2f, y, 0)
                            check(page.dispatchTouchEvent(event))
                            event.recycle()
                        }
                    }
                    tap(1f)
                    check(commands.last() == "open")
                    tap(page.height / 2f)
                    check(commands.last() == "tap")
                    respond(reply)
                }
                awaitFrame()
                runner.runOnMainSync {
                    panel.control("Reload").performClick()
                    check(commands.last() == "reload" && !panel.control("Forward").isEnabled)
                    capture("updating", panel)
                    respond(JSONObject().put("error", "denied"))
                    capture("revoked", panel)
                }
            } finally {
                runner.runOnMainSync { panel.onVisibilityAggregated(false) }
            }
        }
    }

    @Test fun fullscreenFloatingChrome() {
        for (night in listOf(false, true)) {
            val config = Configuration(runner.targetContext.resources.configuration).apply {
                uiMode = if (night) Configuration.UI_MODE_NIGHT_YES else Configuration.UI_MODE_NIGHT_NO
            }
            val context = ContextThemeWrapper(runner.targetContext.createConfigurationContext(config), R.style.AppTheme)
            val ui = StudioUi(context)
            fun capture(name: String, view: View, widthDp: Int = 412, heightDp: Int = 860) {
                fun size(n: Int) = View.MeasureSpec.makeMeasureSpec(ui.dp(n), View.MeasureSpec.EXACTLY)
                view.measure(size(widthDp), size(heightDp))
                view.layout(0, 0, view.measuredWidth, view.measuredHeight)
                val frame = Bitmap.createBitmap(view.width, view.height, Bitmap.Config.ARGB_8888)
                val canvas = Canvas(frame)
                canvas.drawColor(Color.BLACK)
                view.draw(canvas)
                File(context.filesDir, "browser-v2-$night-$name.png").outputStream().use {
                    check(frame.compress(Bitmap.CompressFormat.PNG, 100, it))
                }
                frame.recycle()
            }
            fun ViewGroup.control(name: String) = descendants.first {
                it.contentDescription?.toString() == name ||
                    (name == "Browser controls" && it.contentDescription?.toString()?.startsWith("Browser controls") == true)
            }

            // Build a rich realistic mock webpage bitmap (header bar + content cards)
            val pageImg = Bitmap.createBitmap(780, 1280, Bitmap.Config.ARGB_8888)
            val pageCanvas = Canvas(pageImg)
            pageCanvas.drawColor(if (night) Color.rgb(18, 22, 30) else Color.rgb(248, 250, 252))
            val p = android.graphics.Paint(android.graphics.Paint.ANTI_ALIAS_FLAG)
            p.color = if (night) Color.rgb(30, 41, 59) else Color.rgb(226, 232, 240)
            pageCanvas.drawRect(0f, 0f, 780f, 96f, p)
            p.color = if (night) Color.rgb(56, 189, 248) else Color.rgb(14, 116, 144)
            pageCanvas.drawRoundRect(40f, 132f, 740f, 360f, 24f, 24f, p)
            p.color = if (night) Color.rgb(30, 41, 59) else Color.WHITE
            pageCanvas.drawRoundRect(40f, 400f, 740f, 680f, 20f, 20f, p)
            pageCanvas.drawRoundRect(40f, 720f, 740f, 1020f, 20f, 20f, p)
            val pngBytes = ByteArrayOutputStream().also {
                pageImg.compress(Bitmap.CompressFormat.PNG, 100, it)
            }.toByteArray()
            pageImg.recycle()

            val binaryReply = Reply(
                JSONObject()
                    .put("ok", true)
                    .put("format", "browser")
                    .put("width", 780)
                    .put("height", 1280)
                    .put("cssWidth", 390)
                    .put("cssHeight", 640)
                    .put("epoch", 1)
                    .put("hash", "abc123")
                    .put("canBack", true)
                    .put("canForward", false),
                pngBytes,
            )

            val receivedCommands = mutableListOf<BrowserCommand>()
            lateinit var panel: BrowserPanel
            lateinit var respond: (Reply) -> Unit

            runner.runOnMainSync {
                panel = BrowserPanel(
                    context = context,
                    relay = false,
                    browserV2 = true,
                    fullscreen = true,
                    busy = { false },
                    onExit = {},
                    onTrail = {},
                    onChat = {},
                    onToggleSystemBars = {},
                ) { cmd, _, callback ->
                    receivedCommands.add(cmd)
                    respond = callback
                }
                panel.applyInsets(0, ui.dp(32), 0, ui.dp(24), 0)
                panel.onVisibilityAggregated(true)
                respond(binaryReply)
            }

            fun awaitLive() {
                val deadline = SystemClock.uptimeMillis() + 3000
                var ready = false
                while (!ready && SystemClock.uptimeMillis() < deadline) {
                    SystemClock.sleep(20)
                    runner.runOnMainSync { ready = panel.control("Reload").isEnabled }
                }
                check(ready)
            }

            try {
                awaitLive()
                runner.runOnMainSync {
                    check(panel.control("Back").isEnabled)
                    check(!panel.control("Forward").isEnabled)
                    // 1. Collapsed floating pill (portrait)
                    capture("portrait-collapsed", panel, 412, 860)

                    // 2. Expanded floating pill (portrait)
                    panel.control("Browser controls").performClick()
                    capture("portrait-expanded", panel, 412, 860)

                    // 3. Mobile Fit active state
                    panel.control("Mobile Fit").performClick()
                    val vpCmd = receivedCommands.last()
                    check(vpCmd.kind == "viewport" && vpCmd.extra["mobile"] == true)
                    respond(binaryReply)
                }
                awaitLive()
                runner.runOnMainSync {
                    capture("portrait-mobilefit", panel, 412, 860)

                    // 4. IME keyboard input bar open above simulated keyboard inset
                    panel.control("Keyboard").performClick()
                    panel.applyInsets(0, ui.dp(32), 0, ui.dp(24), ui.dp(280))
                    val edit = panel.descendants.filterIsInstance<EditText>().single()
                    edit.setText("edzet.com")
                    capture("portrait-ime", panel, 412, 860)

                    // Send typed text + verify input command dispatched
                    panel.control("Send text").performClick()
                    val inCmd = receivedCommands.last()
                    check(inCmd.kind == "input" && inCmd.extra["text"] == "edzet.com")
                    check(edit.text.toString() == "edzet.com")
                    respond(Reply(JSONObject().put("ok", true).put("unchanged", true)
                        .put("canBack", false).put("canForward", true)))
                    check(edit.text.isEmpty())
                    check(!panel.control("Back").isEnabled && panel.control("Forward").isEnabled)
                }
                awaitLive()
                runner.runOnMainSync {
                    // 5. Landscape mode with cutout inset + expanded pill + IME bar
                    panel.applyInsets(ui.dp(36), ui.dp(12), ui.dp(16), ui.dp(16), 0)
                    capture("landscape-expanded", panel, 844, 390)
                }
            } finally {
                runner.runOnMainSync { panel.onVisibilityAggregated(false) }
            }
        }
    }
}
