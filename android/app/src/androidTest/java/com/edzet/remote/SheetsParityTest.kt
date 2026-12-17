package com.edzet.remote

import android.content.res.Configuration
import android.graphics.Bitmap
import android.graphics.Canvas
import android.view.ContextThemeWrapper
import android.view.MotionEvent
import android.view.View
import android.view.ViewGroup
import android.widget.TextView
import androidx.test.platform.app.InstrumentationRegistry
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

class SheetsParityTest {
    private fun View.tree(): Sequence<View> = sequence {
        yield(this@tree)
        if (this@tree is ViewGroup) for (i in 0 until childCount) yieldAll(getChildAt(i).tree())
    }

    private fun pinch(grid: View) {
        val start = android.os.SystemClock.uptimeMillis()
        val pointers = Array(2) { MotionEvent.PointerProperties().apply { id = it; toolType = MotionEvent.TOOL_TYPE_FINGER } }
        fun send(step: Int, action: Int, count: Int, span: Float) {
            val points = Array(2) {
                MotionEvent.PointerCoords().apply {
                    x = grid.width * (.5f + if (it == 0) -span else span)
                    y = grid.height * .4f
                }
            }
            val event = MotionEvent.obtain(start, start + step * 16L, action, count, pointers, points,
                0, 0, 1f, 1f, 0, 0, android.view.InputDevice.SOURCE_TOUCHSCREEN, 0)
            grid.dispatchTouchEvent(event)
            event.recycle()
        }
        send(0, MotionEvent.ACTION_DOWN, 1, .12f)
        send(1, MotionEvent.ACTION_POINTER_DOWN or (1 shl MotionEvent.ACTION_POINTER_INDEX_SHIFT), 2, .12f)
        send(2, MotionEvent.ACTION_MOVE, 2, .21f)
        send(3, MotionEvent.ACTION_MOVE, 2, .32f)
        send(4, MotionEvent.ACTION_MOVE, 2, .38f)
        send(5, MotionEvent.ACTION_MOVE, 2, .45f)
        send(6, MotionEvent.ACTION_POINTER_UP or (1 shl MotionEvent.ACTION_POINTER_INDEX_SHIFT), 2, .45f)
        send(7, MotionEvent.ACTION_UP, 1, .45f)
    }

    @Test fun readerStates() {
        val runner = InstrumentationRegistry.getInstrumentation()
        runner.runOnMainSync {
            for (dark in listOf(false, true)) {
                val config = Configuration(runner.targetContext.resources.configuration)
                config.uiMode = (config.uiMode and Configuration.UI_MODE_NIGHT_MASK.inv()) or
                    if (dark) Configuration.UI_MODE_NIGHT_YES else Configuration.UI_MODE_NIGHT_NO
                val ctx = ContextThemeWrapper(runner.targetContext.createConfigurationContext(config), R.style.AppTheme)
                val theme = if (dark) "dark" else "light"
                val view = workbookView(ctx, JSONObject("""
                    {"active":1,"styles":[{},{"align":"right"},{"bold":true,"italic":true,"underline":true,
                    "fill":"#ffddaa","wrap":true,"border":"1231","align":"center"}],"sheets":[
                    {"name":"Overview","rtl":true,"cells":[[0,0,"ޖުމްލަ",0],[0,1,"200",1]]},
                    {"name":"Counts","cells":[[0,0,"Site",0],[0,1,"Count",0],[1,0,"North reef",0],[1,1,"12",1]]},
                    {"name":"Details","heights":{"1":58},"widths":{"0":132},"cells":[[0,0,"#DIV/0!",0],
                    [1,0,"Sample with wrapped text",2]]}]}
                """))
                fun exact(dp: Int) = View.MeasureSpec.makeMeasureSpec(
                    (dp * ctx.resources.displayMetrics.density).toInt(), View.MeasureSpec.EXACTLY)
                fun capture(name: String, root: View = view, width: Int = 360) {
                    repeat(2) {
                        root.measure(exact(width), exact(420))
                        root.layout(0, 0, root.measuredWidth, root.measuredHeight)
                    }
                    val bitmap = Bitmap.createBitmap(root.width, root.height, Bitmap.Config.ARGB_8888)
                    root.draw(Canvas(bitmap))
                    File(ctx.filesDir, "sheets-$theme-$name.png").outputStream().use {
                        check(bitmap.compress(Bitmap.CompressFormat.PNG, 100, it))
                    }
                    bitmap.recycle()
                }
                fun click(description: String) = assertTrue(view.tree().first { it.contentDescription == description }.performClick())
                capture("initial")
                click("B2, 12")
                capture("selected")
                assertTrue(view.tree().filterIsInstance<TextView>().any { it.text.toString() == "B2" })
                click("C3")
                capture("blank")
                click("Row 3")
                capture("row")
                click("Column A")
                capture("column")
                click("Select all")
                capture("all")
                val tabs = view.tree().filterIsInstance<SheetTabs>().first()
                tabs.select(0)
                capture("rtl", width = 320)
                tabs.select(2)
                capture("format")
                assertEquals(Palette(ctx).danger, (view.tree().first { it.contentDescription == "A1, #DIV/0!" } as TextView).currentTextColor)
                val grid = view.tree().filterIsInstance<android.widget.ListView>().first().parent.parent as ViewGroup
                val originalWidth = grid.getChildAt(0).width
                pinch(grid)
                capture("zoom")
                assertTrue(grid.getChildAt(0).width > originalWidth)
                capture("legacy", workbookPreviewView(ctx, JSONObject("""
                    {"sheets":[{"name":"Travel","rows":[[{"text":"Ferry"},{"text":"120"}]]}],"truncated":true}
                """)))
                capture("empty", workbookView(ctx, JSONObject("""{"sheets":[]}""")))
            }
        }
    }
}
