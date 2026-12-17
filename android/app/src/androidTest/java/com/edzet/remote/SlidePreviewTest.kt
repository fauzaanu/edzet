package com.edzet.remote

import android.content.res.Configuration
import android.graphics.Bitmap
import android.graphics.Canvas
import android.view.ContextThemeWrapper
import android.view.KeyEvent
import android.view.View
import android.view.ViewGroup
import androidx.core.view.descendants
import androidx.test.platform.app.InstrumentationRegistry
import java.io.File
import kotlin.math.abs
import org.json.JSONArray
import org.json.JSONObject
import org.junit.Test

class SlidePreviewTest {
    @Test fun resolvedDeck() {
        val runner = InstrumentationRegistry.getInstrumentation()
        runner.runOnMainSync {
            for (night in listOf(false, true)) {
                val config = Configuration(runner.targetContext.resources.configuration)
                config.uiMode = (config.uiMode and Configuration.UI_MODE_NIGHT_MASK.inv()) or
                    if (night) Configuration.UI_MODE_NIGHT_YES else Configuration.UI_MODE_NIGHT_NO
                val ctx = ContextThemeWrapper(runner.targetContext.createConfigurationContext(config), R.style.AppTheme)
                val ui = StudioUi(ctx)
                check(ui.p.dark == night)
                val theme = if (night) "dark" else "light"
                val doc = Document("deck", "Reef briefing", "presentation")
                fun preview(slides: JSONArray, truncated: Boolean = false) = previewView(ctx, doc,
                    JSONObject().put("format", "slides").put("slides", slides).put("truncated", truncated)) as ViewGroup
                fun render(view: View, name: String, w: Int = 360, h: Int = 480) {
                    fun exact(n: Int) = View.MeasureSpec.makeMeasureSpec(ui.dp(n), View.MeasureSpec.EXACTLY)
                    view.measure(exact(w), exact(h))
                    view.layout(0, 0, view.measuredWidth, view.measuredHeight)
                    val bitmap = Bitmap.createBitmap(view.width, view.height, Bitmap.Config.ARGB_8888)
                    val canvas = Canvas(bitmap)
                    canvas.drawColor(ui.p.canvas)
                    view.draw(canvas)
                    File(ctx.filesDir, "slides-$theme-$name.png").outputStream().use {
                        check(bitmap.compress(Bitmap.CompressFormat.PNG, 100, it))
                    }
                    bitmap.recycle()
                }
                val slides = JSONArray("""[
                    {"width":1280,"background":"#153653","endColor":"#07877a","elements":[
                        {"x":72,"y":205,"w":1100,"h":180,"text":"Reef monitoring","size":86,"color":"#ffffff","bold":true},
                        {"x":72,"y":390,"w":1100,"h":120,"text":"Field notes","size":46,"color":"#f4c083","italic":true}]},
                    {"width":1280,"background":"#fffaf1","elements":[
                        {"x":68,"y":96,"w":1144,"h":530,"shape":"roundRect","fill":"#d4ebe6"},
                        {"x":130,"y":201,"w":310,"h":310,"shape":"ellipse","fill":"#13736e"},
                        {"x":460,"y":222,"w":672,"h":260,"text":"ދިވެހި ބަސް\nIsland survey","size":58,"color":"#123449"}]},
                    {"width":1280,"background":"#ffffff","elements":null}
                ]""")
                val view = preview(slides)
                fun selected(number: Int, units: Int = 1280) {
                    val only = view.descendants.single { it.isClickable && it.isSelected }
                    check(only.contentDescription == "Slide $number of 3")
                    val image = view.descendants.single { it.accessibilityLiveRegion == View.ACCESSIBILITY_LIVE_REGION_POLITE }
                    check(image.contentDescription.startsWith(only.contentDescription))
                    check(abs(image.height - image.width * 720f / units) <= 1)
                }
                fun key(code: Int) = check(view.dispatchKeyEvent(KeyEvent(KeyEvent.ACTION_DOWN, code)))
                render(view, "first")
                selected(1)
                view.descendants.first { it.contentDescription == "Slide 2 of 3" }.performClick()
                render(view, "second")
                selected(2)
                key(KeyEvent.KEYCODE_MOVE_END)
                key(KeyEvent.KEYCODE_PAGE_DOWN)
                render(view, "last")
                selected(3)
                key(KeyEvent.KEYCODE_DPAD_LEFT)
                selected(2)
                key(KeyEvent.KEYCODE_MOVE_HOME)
                key(KeyEvent.KEYCODE_PAGE_UP)
                selected(1)
                val longDeck = preview(JSONArray().apply { repeat(24) { put(slides.getJSONObject(it % 3)) } }, true)
                render(longDeck, "start", 320, 320)
                longDeck.dispatchKeyEvent(KeyEvent(KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_MOVE_END))
                render(longDeck, "end", 320, 320)
                val rail = longDeck.descendants.filterIsInstance<android.widget.ScrollView>().single()
                val active = longDeck.descendants.single { it.isClickable && it.isSelected }
                check(active.contentDescription == "Slide 24 of 24")
                check(active.bottom - rail.scrollY <= rail.height)
                val slide = slides.getJSONObject(0).put("width", 960)
                slide.getJSONArray("elements").getJSONObject(0).put("size", 68).put("w", 840)
                render(preview(JSONArray().put(slide), true), "standard", 640, 260)
                render(preview(JSONArray()), "empty")
            }
        }
    }
}
