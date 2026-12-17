package com.edzet.remote

import android.content.res.Configuration
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.pdf.PdfDocument
import android.os.ParcelFileDescriptor
import android.view.ContextThemeWrapper
import android.view.View
import android.view.ViewGroup
import android.view.inspector.WindowInspector
import android.view.accessibility.AccessibilityNodeInfo
import android.widget.TextView
import androidx.test.core.app.ActivityScenario
import androidx.test.platform.app.InstrumentationRegistry
import java.io.File
import org.json.JSONObject
import org.junit.Test

class WorkspaceTest {
    private fun View.tree(): Sequence<View> = sequence {
        yield(this@tree)
        if (this@tree is ViewGroup) for (i in 0 until childCount) yieldAll(getChildAt(i).tree())
    }

    private fun capture(view: View, name: String) {
        val image = Bitmap.createBitmap(view.width, view.height, Bitmap.Config.ARGB_8888)
        view.draw(Canvas(image))
        File(view.context.filesDir, "workspace-$name.png").outputStream().use {
            check(image.compress(Bitmap.CompressFormat.PNG, 100, it))
        }
        image.recycle()
    }

    @Test fun previewStates() {
        val runner = InstrumentationRegistry.getInstrumentation()
        val context = runner.targetContext
        val pdf = File(context.filesDir, "workspace.pdf")
        if (!pdf.exists()) {
            val document = PdfDocument()
            for (n in 1..2) {
                val page = document.startPage(PdfDocument.PageInfo.Builder(595, 842, n).create())
                page.canvas.drawText("Field notes", 40f, 60f, android.graphics.Paint())
                document.finishPage(page)
            }
            try { pdf.outputStream().use { document.writeTo(it) } } finally { document.close() }
        }
        try {
            ActivityScenario.launch(MainActivity::class.java).use { scenario ->
                for (night in listOf(false, true)) {
                    val theme = if (night) "dark" else "light"
                    lateinit var detail: Detail
                    var selected = ""
                    var refreshes = 0
                    scenario.onActivity { activity ->
                        val config = Configuration(activity.resources.configuration)
                        config.uiMode = (config.uiMode and Configuration.UI_MODE_NIGHT_MASK.inv()) or
                            if (night) Configuration.UI_MODE_NIGHT_YES else Configuration.UI_MODE_NIGHT_NO
                        val ctx = ContextThemeWrapper(activity.createConfigurationContext(config), R.style.AppTheme)
                        val ui = StudioUi(ctx)
                        fun mount(kind: String, mode: String): Detail {
                            val doc = Document("id", if (night) "ދިވެހި ނޯޓު · Field journal and observations" else "Field journal",
                                kind, metric = "23 words", design = kind == "note")
                            return Detail(ctx, doc, Project("p", "Project", listOf(doc)), {}, { refreshes++ }, {},
                                mode = mode, switch = { selected = it }).also {
                                activity.setContentView(it.view, ViewGroup.LayoutParams(ui.dp(if (night) 320 else 400), ui.dp(620)))
                            }
                        }
                        for ((kind, mode) in listOf("browser" to "preview", "browser" to "browser",
                            "spreadsheet" to "workbook", "presentation" to "preview", "note" to "source",
                            "note" to "html", "note" to "design", "note" to "pages")) {
                            detail = mount(kind, mode)
                            detail.loading()
                            fun exact(n: Int) = View.MeasureSpec.makeMeasureSpec(ui.dp(n), View.MeasureSpec.EXACTLY)
                            detail.view.measure(exact(if (night) 320 else 400), exact(620))
                            detail.view.layout(0, 0, detail.view.measuredWidth, detail.view.measuredHeight)
                            capture(detail.view, "$theme-$kind-$mode")
                        }
                        detail.read(ParcelFileDescriptor.open(pdf, ParcelFileDescriptor.MODE_READ_ONLY))
                    }
                    val deadline = android.os.SystemClock.uptimeMillis() + 8000
                    var ready = false
                    while (!ready && android.os.SystemClock.uptimeMillis() < deadline) {
                        Thread.sleep(50)
                        scenario.onActivity { ready = detail.view.tree().any { it.contentDescription == "Document, 2 pages" } }
                    }
                    check(ready)
                    Thread.sleep(250)
                    scenario.onActivity {
                        capture(detail.view, "$theme-fit")
                        check(detail.view.tree().single { it.contentDescription == "Preview mode" }.performClick())
                    }
                    runner.waitForIdleSync()
                    if (android.os.Build.VERSION.SDK_INT >= 29) {
                        scenario.onActivity {
                            val menu = WindowInspector.getGlobalWindowViews().single { root ->
                                root.tree().any { it is TextView && it.text.toString() == "Markdown" }
                            }
                            capture(menu, "$theme-menu")
                            check(menu.tree().single { it is TextView && it.text.toString() == "Pages" }.isSelected)
                            menu.tree().single { it is TextView && it.text.toString() == "Markdown" }.performClick()
                            check(selected == "source")
                        }
                    }
                    for ((step, action) in listOf("second" to AccessibilityNodeInfo.ACTION_SCROLL_FORWARD,
                        "top" to AccessibilityNodeInfo.ACTION_SCROLL_BACKWARD, "zoom" to AccessibilityNodeInfo.ACTION_CLICK,
                        "reset" to AccessibilityNodeInfo.ACTION_CLICK)) {
                        scenario.onActivity {
                            check(detail.view.tree().filterIsInstance<PageReader>().single().performAccessibilityAction(action, null))
                        }
                        Thread.sleep(150)
                        scenario.onActivity { capture(detail.view, "$theme-$step") }
                    }
                    for ((name, state) in listOf("stale" to "New version saved · Refresh", "opening" to "Opening on desktop…",
                        "opened" to "Opened on desktop", "failed" to "Open wasn’t confirmed. Check your desktop.",
                        "large" to "too_large", "unavailable" to "unavailable")) {
                        scenario.onActivity {
                            if (name == "large" || name == "unavailable") {
                                detail.loading()
                                detail.show(JSONObject().put("error", state))
                            } else detail.busy(name == "opening", state, name == "failed")
                        }
                        runner.waitForIdleSync()
                        scenario.onActivity {
                            capture(detail.view, "$theme-$name")
                            if (name == "stale") {
                                check(detail.view.tree().any { it is PageReader })
                                detail.view.tree().single { it is TextView && it.text.toString() == state }.performClick()
                                check(refreshes == 1)
                            }
                        }
                    }
                }
            }
        } finally {
            pdf.delete()
        }
    }
}
