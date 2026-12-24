package com.edzet.remote

import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Rect
import android.view.ContextThemeWrapper
import android.view.View
import android.view.ViewGroup
import android.widget.HorizontalScrollView
import android.widget.ListView
import android.widget.TextView
import androidx.test.platform.app.InstrumentationRegistry
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

class WorkbookViewTest {
    private fun View.tree(): Sequence<View> = sequence {
        yield(this@tree)
        if (this@tree is ViewGroup) {
            for (i in 0 until childCount) yieldAll(getChildAt(i).tree())
        }
    }

    @Test fun switchSheetsAndReachSparseCell() {
        val runner = InstrumentationRegistry.getInstrumentation()
        runner.runOnMainSync {
            val ctx = ContextThemeWrapper(runner.targetContext, R.style.AppTheme)
            val view = workbookView(ctx, JSONObject("""
                {"active":1,"styles":[{"bold":true}],"sheets":[
                  {"name":"Costs","cells":[[0,0,"Total",0],[1048575,16383,"Last",0]]},
                  {"name":"Summary","rtl":true,"cells":[[0,0,"200",0]]}
                ]}
            """))
            fun exact(dp: Int) = View.MeasureSpec.makeMeasureSpec(
                (dp * ctx.resources.displayMetrics.density).toInt(), View.MeasureSpec.EXACTLY)
            fun layout() {
                repeat(2) {
                    view.measure(exact(360), exact(520))
                    view.layout(0, 0, view.measuredWidth, view.measuredHeight)
                }
            }
            fun capture(state: String) {
                val bitmap = Bitmap.createBitmap(view.width, view.height, Bitmap.Config.ARGB_8888)
                view.draw(Canvas(bitmap))
                File(ctx.filesDir, "workbook-$state.png").outputStream().use {
                    check(bitmap.compress(Bitmap.CompressFormat.PNG, 100, it))
                }
                bitmap.recycle()
            }
            fun find(value: String): TextView {
                // The formula bar and status readout repeat the active value.
                val table = view.tree().filterIsInstance<ListView>().first().parent as View
                return table.tree().filterIsInstance<TextView>().first { it.text.toString() == value }
            }
            fun assertVisible(value: String) {
                val cell = find(value)
                assertTrue("$value has no width", cell.width > 0)
                assertTrue("$value is outside the viewport", cell.getGlobalVisibleRect(Rect()))
            }
            layout()
            val tabs = view.tree().filterIsInstance<WorkbookSheetTabsView>().first()
            assertEquals(1, tabs.selectedTabPosition)
            assertVisible("200")
            assertTrue(find("200").typeface.isBold)
            tabs.select(0)
            layout()
            assertEquals(0, tabs.selectedTabPosition)
            assertVisible("Total")
            capture("costs")
            val list = view.tree().filterIsInstance<ListView>().first()
            // Workbook rows are disabled for selection. Scroll the viewport directly.
            for (step in 0 until list.count) {
                if (!list.canScrollVertically(1)) break
                list.scrollListBy(list.height / 2)
            }
            val scroll = list.parent.parent as HorizontalScrollView
            scroll.scrollTo(scroll.getChildAt(0).width, 0)
            layout()
            capture("sparse")
            assertEquals(list.count - 1, list.lastVisiblePosition)
            assertVisible("Last")
            assertVisible("XFD")
            assertVisible("1048576")
            tabs.select(1)
            layout()
            capture("summary")
            assertEquals(1, tabs.selectedTabPosition)
            assertVisible("200")
            assertTrue(view.tree().filterIsInstance<TextView>().none { it.text.toString() == "Last" })
        }
    }
}
