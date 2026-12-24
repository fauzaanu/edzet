package com.edzet.remote

import android.content.res.Configuration
import android.graphics.Bitmap
import android.graphics.Canvas
import android.view.ContextThemeWrapper
import android.view.View
import android.view.ViewGroup
import androidx.test.platform.app.InstrumentationRegistry
import java.io.File
import org.json.JSONArray
import org.json.JSONObject
import org.junit.Test

class ActivityViewsTest {
    @Test fun disclosuresAndOutcomes() {
        val runner = InstrumentationRegistry.getInstrumentation()
        runner.runOnMainSync {
            val rows = JSONArray().put(JSONObject("""{"id":"2-0","name":"thinking","status":"done","seconds":4,"text":"private"}"""))
            for (i in 1..15) rows.put(JSONObject().put("id", "2-$i")
                .put("name", if (i % 2 == 1) "edzet_browser_status" else "edzet_get_document")
                .put("status", if (i == 5 || i == 11) "failed" else "done"))
            val events = parseActivity(rows)
            check(events.size == 16 && events.first().seconds == 4)
            val unsafe = parseActivity(JSONArray("""[{"name":"edzet_browser_private","title":"private","status":"done","summary":"private"}]"""))
            check(unsafe.single().title == "Tool call" && unsafe.single().summary.isEmpty())
            for ((theme, night) in listOf("light" to Configuration.UI_MODE_NIGHT_NO, "dark" to Configuration.UI_MODE_NIGHT_YES)) {
                val base = runner.targetContext
                val config = Configuration(base.resources.configuration).apply {
                    uiMode = (uiMode and Configuration.UI_MODE_NIGHT_MASK.inv()) or night
                }
                val ctx = ContextThemeWrapper(base.createConfigurationContext(config), R.style.AppTheme)
                val expanded = mutableSetOf<String>()
                val ui = ActivityViews(ctx, expanded)
                fun capture(view: View, state: String, width: Int = 328) {
                    view.measure(View.MeasureSpec.makeMeasureSpec(ui.dp(width), View.MeasureSpec.EXACTLY),
                        View.MeasureSpec.makeMeasureSpec(0, View.MeasureSpec.UNSPECIFIED))
                    view.layout(0, 0, view.measuredWidth, view.measuredHeight)
                    val bitmap = Bitmap.createBitmap(view.width, view.height, Bitmap.Config.ARGB_8888)
                    bitmap.eraseColor(ui.p.canvas)
                    view.draw(Canvas(bitmap))
                    File(ctx.filesDir, "activity-$theme-$state.png").outputStream().use {
                        check(bitmap.compress(Bitmap.CompressFormat.PNG, 100, it))
                    }
                    bitmap.recycle()
                }
                val root = ui.render(events)
                val group = root.getChildAt(0) as ViewGroup
                val button = group.getChildAt(0)
                check(button.contentDescription.contains("15 tool calls") && button.contentDescription.contains("2 failed"))
                capture(root, "collapsed")
                check(button.height >= ui.dp(48) && button.performClick() && group.childCount == 2)
                capture(root, "expanded")
                check((ui.render(events).getChildAt(0) as ViewGroup).childCount == 2)
                check(button.performClick() && group.childCount == 1)
                val states = ui.column()
                val call = events[1]
                states.addView(ui.render(listOf(events[0].copy(status = "running", seconds = null))))
                states.addView(ui.render(events.drop(1) + call.copy(status = "running")))
                states.addView(ui.render(listOf(call, call)))
                states.addView(ui.render(listOf(events[5], events[11])))
                states.addView(ui.render(listOf(events[0].copy(seconds = null))))
                states.addView(ui.render(listOf(call.copy(status = "cancelled"))))
                states.addView(ui.render(listOf(call.copy(title = "edzet_update_presentation_theme", status = "running"))))
                for (name in listOf("Read file", "Search files", "Web search", "Edit files", "Image", "Command", "Subagent", "Update plan"))
                    states.addView(ui.render(listOf(call.copy(title = name))))
                capture(states, "states", 264)
            }
        }
    }
}
