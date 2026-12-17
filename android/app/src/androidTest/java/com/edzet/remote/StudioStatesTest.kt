package com.edzet.remote

import android.content.res.Configuration
import android.graphics.Bitmap
import android.graphics.Canvas
import android.view.ContextThemeWrapper
import android.view.View
import androidx.test.platform.app.InstrumentationRegistry
import java.io.File
import org.json.JSONObject
import org.junit.Test

// Only synthetic, detached views. Do not capture the camera or system permission prompts.
class StudioStatesTest {
    @Test fun disconnectedAndUnavailable() {
        val runner = InstrumentationRegistry.getInstrumentation()
        runner.runOnMainSync {
            val base = runner.targetContext
            for (night in listOf(false, true)) {
                val config = Configuration(base.resources.configuration).apply {
                    uiMode = (uiMode and Configuration.UI_MODE_NIGHT_MASK.inv()) or
                        if (night) Configuration.UI_MODE_NIGHT_YES else Configuration.UI_MODE_NIGHT_NO
                    screenWidthDp = 320
                    screenHeightDp = 620
                }
                val context = ContextThemeWrapper(base.createConfigurationContext(config), R.style.AppTheme)
                with(Screens(context)) {
                    check(p.dark == night)
                    captureStates(if (night) "dark" else "light")
                }
            }
        }
    }

    private fun Screens.captureStates(theme: String) {
        fun capture(name: String, view: View) {
            fun exact(size: Int) = View.MeasureSpec.makeMeasureSpec(dp(size), View.MeasureSpec.EXACTLY)
            view.measure(exact(320), exact(620))
            view.layout(0, 0, view.measuredWidth, view.measuredHeight)
            val bitmap = Bitmap.createBitmap(view.width, view.height, Bitmap.Config.ARGB_8888)
            val canvas = Canvas(bitmap)
            canvas.drawColor(p.canvas)
            view.draw(canvas)
            File(ctx.filesDir, "state-$theme-$name.png").outputStream().use {
                check(bitmap.compress(Bitmap.CompressFormat.PNG, 100, it))
            }
            bitmap.recycle()
        }
        val saved = Pairing("wss://example.invalid", "local", "ދިވެހި · Field notes", ByteArray(32))
        capture("offline", connection(saved, false, false, "Open wasn’t confirmed. Check your desktop.", null, {}, {}))
        capture("reconnecting", connection(saved, false, true, "", null, {}, {}))
        capture("camera-denied", welcome("Allow camera access to scan the code.") {})
        capture("scan", scanFrame(View(ctx)) {})
        val browser = Document("browser", "Research", "browser")
        val panel = Detail(ctx, browser, Project("local", "Survey", listOf(browser)), {}, {}, {}, mode = "browser")
        for (code in listOf("no_page", "stale", "blocked", "invalid", "too_large", "denied", "unavailable")) {
            val reader = BrowserPanel(ctx, false, { false }) { _, done ->
                done(JSONObject().put("ok", false).put("error", code))
            }
            panel.live(reader)
            if (code == "no_page") capture("browser-opening", panel.view)
            reader.onVisibilityAggregated(true)
            capture("browser-$code", panel.view)
            reader.onVisibilityAggregated(false)
        }
        val doc = Document("doc", "ދިވެހި · Field notes", "note")
        val detail = Detail(ctx, doc, Project("local", "Survey", listOf(doc)), {}, {}, {})
        detail.show(JSONObject("""{"ok":false,"error":"too_large"}"""))
        capture("unavailable", detail.view)
        detail.show(JSONObject("""{"ok":true,"format":"document","blocks":[{"kind":"paragraph","runs":[{"text":"Field report"}]}]}"""))
        detail.busy(false, "New version saved · Refresh")
        capture("stale", detail.view)
    }
}
