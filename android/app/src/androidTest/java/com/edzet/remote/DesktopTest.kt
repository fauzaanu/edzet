package com.edzet.remote

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Canvas
import android.graphics.Rect
import android.view.MotionEvent
import android.view.View
import android.view.ViewGroup
import android.webkit.WebView
import android.widget.EditText
import android.widget.ListView
import android.view.inspector.WindowInspector
import android.widget.TextView
import androidx.test.core.app.ActivityScenario
import androidx.test.platform.app.InstrumentationRegistry
import com.google.zxing.BinaryBitmap
import com.google.zxing.RGBLuminanceSource
import com.google.zxing.common.HybridBinarizer
import com.google.zxing.qrcode.QRCodeReader
import java.io.File
import org.junit.Assume.assumeTrue
import org.junit.Test

// Optional end-to-end test. Supply a synthetic invitation PNG or fixture
// key in private app storage through stdin, never as a runner argument.
class DesktopTest {
    private val context = InstrumentationRegistry.getInstrumentation().targetContext
    private lateinit var scenario: ActivityScenario<MainActivity>

    @Test fun openFromAnotherView() {
        val keyFile = File(context.filesDir, "fixture.key")
        val code = File(context.filesDir, "fixture.png")
        assumeTrue(code.exists() || keyFile.exists())
        val integrated = code.exists()
        val payload = try {
            if (code.exists()) decode(code) else "edzet-remote-v1\nws://127.0.0.1:8787\n${keyFile.readText().trim()}"
        } finally {
            if (code.exists()) check(code.delete())
            if (keyFile.exists()) check(keyFile.delete())
        }
        ActivityScenario.launch(MainActivity::class.java).use {
            scenario = it
            waitFor("Scan QR code")
            capture("pairing")
            connect("invalid")
            waitFor("This code isn’t valid")
            capture("invalid")
            // The listener must still be live when rejecting the wrong key.
            val wrong = java.util.Base64.getUrlEncoder().withoutPadding().encodeToString(ByteArray(32) { 9 })
            connect(payload.substringBeforeLast('\n') + "\n" + wrong)
            waitFor("Couldn’t reach")
            capture("unverified")
            connect(payload)
            waitFor("Island journal")
            if (integrated) waitForActive("Island journal")
            capture("files")
            if (integrated) chat(false)
            tap("More · Field notes")
            choose("Refresh", "project-menu")
            waitFor("Island journal")
            if (integrated) {
                tap("Files view")
                choose("Compact rows", "view-menu")
                capture("compact")
                tap("Files view")
                choose("Compact rows", "compact-menu")
                query("Research trail")
                select("Research trail")
                waitFor("Live")
                browserGesture(false)
                waitFor("Live")
                capture("browser-saved")
                browserGesture(true)
                waitFor("Live")
                capture("browser-scroll")
                scenario.onActivity { activity ->
                    activity.views().firstOrNull {
                        it.isClickable && it.contentDescription?.startsWith("Browser controls") == true
                    }?.performClick()
                }
                tap("Browser Trail")
                waitFor("Lagoon study")
                capture("trail")
                tap("Chat")
                waitFor("OpenRouter · Gemini Survey · Medium")
                capture("browser-chat")
                back()
                waitFor("Lagoon study")
                capture("browser-back")
                back()
            }
            query("reef")
            waitFor("Reef briefing")
            if (integrated) waitFor("In text")
            capture("search")
            query("no matching title")
            waitFor("No matches for")
            capture("noresults")
            query("")
            select("Travel budget")
            waitFor("200")
            capture("sheet")
            if (integrated) {
                selectSheet(1)
                waitFor("ޖުމްލަ")
                capture("sheet-rtl")
                selectSheet(0)
                waitFor("Ferry")
                capture("sheet-return")
            }
            back()
            select("Reef briefing")
            waitFor("Document, 2 pages")
            capture("slides")
            if (integrated) {
                tap("Preview mode")
                choose("Slides", "slide-modes")
                waitFor("Slide 1 of 2")
                capture("slide-reader")
            }
            back()
            select("Island journal")
            waitFor("Document, 1 pages")
            if (File(context.filesDir, "extended").exists()) {
                capture("html-design")
                tap("Preview mode")
                choose("Pages", "design-menu")
                waitFor("Document, 1 pages")
            }
            capture("english")
            if (integrated) {
                tap("Preview mode")
                choose("HTML", "preview-menu")
                waitUntil("HTML loaded") { it is WebView && it.progress == 100 && it.contentHeight > 0 }
                Thread.sleep(250)
                captureWindow("html")
                tap("Preview mode")
                choose("Markdown", "preview-html")
                waitFor("The tide turned")
                capture("markdown")
                tap("Preview mode")
                choose("HTML", "preview-markdown")
                waitUntil("HTML reopened") { it is WebView && it.progress == 100 && it.contentHeight > 0 }
                Thread.sleep(250)
                captureWindow("html-reopened")
            }
            back()
            select("ދިވެހި ނޯޓު")
            waitFor("Document, 2 pages")
            tap("Refresh", "loading")
            waitFor("Document, 2 pages")
            capture("thaana")
            doubleTap()
            capture("zoom")
            doubleTap()
            Thread.sleep(300)
            scenario.onActivity { activity ->
                val reader = activity.views().filterIsInstance<PageReader>().single()
                val t = android.os.SystemClock.uptimeMillis()
                for ((i, y) in listOf(.9f, .5f, .1f, .1f).withIndex()) {
                    val event = MotionEvent.obtain(t, t + i * 300L, listOf(0, 2, 2, 1)[i],
                        reader.width / 2f, reader.height * y, 0)
                    reader.dispatchTouchEvent(event)
                    event.recycle()
                }
            }
            capture("second")
            tap("Open on desktop", "opening")
            waitFor("Opened on desktop")
            capture("opened")

            // A fresh activity must reauthenticate with the stored, rotated
            // key. It must never replay the last navigation on reconnect.
            scenario.recreate()
            if (integrated) {
                waitFor("Document, 2 pages")
                capture("restored-note")
                back()
            }
            waitFor("Island journal")
            if (integrated) waitForActive("ދިވެހި ނޯޓު")
            capture("resumed")
            if (integrated) {
                chat(true)
                val extended = File(context.filesDir, "extended").delete()
                if (extended) extendedTurns()
                projectActions(extended)
            }
            tap("Connection")
            waitFor("Forget desktop")
            capture("connection")
            tap("Forget desktop")
            waitFor("Forget this desktop?")
            capture("confirm")
            tap("Cancel")
            waitFor("Forget desktop")
            tap("Forget desktop")
            tap("Forget")
            waitFor("Scan QR code")
            scenario.recreate()
            waitFor("Scan QR code")
        }
    }

    // Measure the first drawn UI state, independent of the test polling interval.
    private fun MainActivity.measureDraw(name: String, matches: (TextView) -> Boolean) {
        val start = android.os.SystemClock.elapsedRealtimeNanos()
        val observer = window.decorView.viewTreeObserver
        observer.addOnPreDrawListener(object : android.view.ViewTreeObserver.OnPreDrawListener {
            override fun onPreDraw(): Boolean {
                if (views().filterIsInstance<TextView>().any { it.isShown && matches(it) }) {
                    val ms = (android.os.SystemClock.elapsedRealtimeNanos() - start) / 1_000_000
                    observer.removeOnPreDrawListener(this)
                    window.decorView.post { File(filesDir, "timing.txt").appendText("$name $ms ms\n") }
                }
                return true
            }
        })
    }

    private fun browserGesture(scroll: Boolean) {
        if (!scroll) capture("browser")
        scenario.onActivity { activity ->
            val panel = activity.views().filterIsInstance<BrowserPanel>().single()
            val page = panel.descendants().single { it.javaClass.simpleName == "BrowserPage" }
            val t = android.os.SystemClock.uptimeMillis()
            activity.measureDraw(if (scroll) "scroll" else "tap") { it.text == "Live" }
            val points = if (scroll) listOf(.85f, .15f, .15f) else listOf(.5f, .5f)
            points.forEachIndexed { i, y ->
                val action = when (i) {
                    0 -> MotionEvent.ACTION_DOWN
                    points.lastIndex -> MotionEvent.ACTION_UP
                    else -> MotionEvent.ACTION_MOVE
                }
                val event = MotionEvent.obtain(t, t + i * 70L, action, page.width / 2f, page.height * y, 0)
                check(page.dispatchTouchEvent(event))
                event.recycle()
            }
        }
    }

    // Dialog roots are separate from the activity. Wait for the requested
    // catalog page to arrive, including rows beyond the second cursor.
    private fun models(description: String, action: (List<View>) -> Boolean) {
        repeat(100) {
            Thread.sleep(100)
            var done = false
            scenario.onActivity { activity ->
                val root = WindowInspector.getGlobalWindowViews().lastOrNull { it !== activity.window.decorView && it.isShown }
                if (root != null) done = action(root.descendants())
            }
            if (done) return
        }
        captureWindow("models-timeout")
        error("Timed out waiting for $description")
    }

    private fun filter(title: String, state: String) {
        models(title) { views ->
            val chip = views.firstOrNull {
                it.isClickable && (it.contentDescription == title || it.contentDescription == "$title models")
            }
                ?: return@models false
            chip.requestRectangleOnScreen(Rect(0, 0, chip.width, chip.height), true)
            chip.performClick()
        }
        Thread.sleep(320)
        captureWindow(state)
    }

    private fun chat(reconnected: Boolean) {
        val state = if (reconnected) "reconnect" else "chat"
        tap("Chat", "$state-loading")
        waitFor("OpenRouter · Gemini Survey · Medium")
        capture(state)
        scenario.onActivity { activity ->
            val picker = activity.views().filterIsInstance<ChatModelButton>().single()
            check(picker.isEnabled && picker.performClick())
        }
        // Providers start shortened. The exact ID search below reaches the last catalog page.
        models("desktop picks on first open") { views ->
            views.filterIsInstance<ListView>().any { it.firstVisiblePosition == 0 } &&
                views.filterIsInstance<TextView>().any { it.text.toString() == "Best Dhivehi" } &&
                views.filterIsInstance<TextView>().any { it.text.contains("OpenRouter · Gemini Survey") }
        }
        Thread.sleep(250)
        captureWindow("$state-models")
        if (!reconnected) {
            filter("Picks", "picks")
            models("desktop pick") { views ->
                views.filterIsInstance<TextView>().any { it.text.contains("OpenRouter · Gemini Survey") }
            }
            filter("Pinned", "desktop-pinned")
            models("desktop pin") { views -> views.filterIsInstance<TextView>().any { it.text.startsWith("Reef Report") } }
            filter("Dhivehi", "dhivehi")
            filter("Coast", "setup")
        }
        filter("OpenRouter", "$state-openrouter")
        val id = if (reconnected) "reef/report-xhigh" else "google/gemini-survey-299:free"
        models("Search models") { views ->
            val search = views.filterIsInstance<EditText>().single { it.hint == "Search models and providers…" }
            search.setText(id)
            true
        }
        val label = if (reconnected) "Reef Report" else "Gemini Survey"
        models(id) { views ->
            views.filterIsInstance<ListView>().single().descendants().filterIsInstance<TextView>()
                .any { it.text.toString() == label }
        }
        Thread.sleep(200)
        captureWindow("$state-search")
        if (!reconnected) {
            models("pin") { views ->
                views.any { it.contentDescription == "Unpin Gemini Survey" } ||
                    views.firstOrNull { it.contentDescription == "Pin Gemini Survey" }?.performClick() == true
            }
            filter("Pinned", "pinned")
        }
        val level = if (reconnected) "Extra" else "High"
        captureWindow("$state-thinking")
        models("inline thinking level") { views ->
            views.firstOrNull { it.contentDescription == "$label, thinking $level" }?.performClick() == true
        }
        models("exact model") { views ->
            val list = views.filterIsInstance<ListView>().single()
            val row = (0 until list.childCount).map { list.getChildAt(it) }.singleOrNull { child ->
                child.descendants().filterIsInstance<TextView>().any { it.text.toString() == label }
            } ?: return@models false
            val index = list.getPositionForView(row)
            list.performItemClick(row, index, list.getItemIdAtPosition(index))
        }
        waitFor(if (reconnected) "Reef Report Extra" else "Gemini Survey · High")
        capture("$state-selected")
        query(if (reconnected) "Verify the reef" else "Summarize the survey")
        if (reconnected) {
            verifyComposer()
            scenario.recreate()
            waitFor("Reef Report Extra")
            waitUntil("restored draft") { it is EditText && it.text.toString() == "Verify the reef" }
            waitUntil("ready to send") { it is TextView && it.text == "Send" && it.isEnabled }
            capture("restored-draft")
        }
        tap("Send")
        waitFor(if (reconnected) "Reef report verified" else "Clear water")
        capture("$state-reply")
        if (reconnected) historyActions()
        back()
        waitFor("Island journal")
        capture("$state-back")
    }

    private fun verifyComposer() {
        tap("Chat options")
        models("sub-agents") { views ->
            val toggle = views.filterIsInstance<android.widget.CompoundButton>().firstOrNull { it.text == "Sub-agents" }
                ?: return@models false
            if (toggle.isChecked) toggle.performClick()
            !toggle.isChecked
        }
        models("auto skills") { views -> views.filterIsInstance<TextView>().first { it.text == "Auto" }.performClick() }
        InstrumentationRegistry.getInstrumentation().waitForIdleSync()
        captureWindow("chat-options")
        models("apply options") { views -> views.filterIsInstance<TextView>().first { it.text == "Apply" }.performClick() }
        // Intercept only the external DocumentsUI activity. The picker contract,
        // resolver, draft restoration and encrypted transfer are production code.
        val resolver = context.contentResolver
        val name = "edzet-survey-${System.nanoTime()}.html"
        val uri = checkNotNull(resolver.insert(android.provider.MediaStore.Downloads.EXTERNAL_CONTENT_URI,
            android.content.ContentValues().apply {
                put("_display_name", name)
                put("mime_type", "text/html")
                put("is_pending", 1)
            }))
        val runner = InstrumentationRegistry.getInstrumentation()
        val result = android.app.Instrumentation.ActivityResult(android.app.Activity.RESULT_OK, android.content.Intent().setData(uri))
        val monitor = runner.addMonitor(android.content.IntentFilter(android.content.Intent.ACTION_OPEN_DOCUMENT).apply {
            addCategory(android.content.Intent.CATEGORY_OPENABLE)
            addDataType("*/*")
        }, result, true)
        try {
            resolver.openOutputStream(uri)!!.use { it.write(("<p>Coral sample</p>" + " ".repeat(48000)).toByteArray()) }
            tap("Attach files")
            waitUntil("attachment") { it.contentDescription == "Remove $name" }
            capture("chat-attachment")
            tap("Remove $name")
            tap("Attach files")
            waitUntil("reattachment") { it.contentDescription == "Remove $name" }
        } finally {
            runner.removeMonitor(monitor)
            resolver.delete(uri, null, null)
        }
    }

    private fun historyActions() {
        fun action(label: String) = models(label) { views ->
            views.firstOrNull { it.isEnabled && it.contentDescription == label }?.performClick() == true
        }
        tap("Chat history")
        models("chat search") { views ->
            val search = views.filterIsInstance<EditText>().singleOrNull() ?: return@models false
            search.setText("Verify")
            true
        }
        Thread.sleep(350)
        captureWindow("history-search")
        action("Rename Verify the reef")
        models("chat title") { views ->
            val input = views.filterIsInstance<EditText>().firstOrNull { it.hint == "Chat title" } ?: return@models false
            input.setText("Reef check")
            true
        }
        captureWindow("chat-rename")
        action("Save title")
        models("clear search") { views ->
            val search = views.filterIsInstance<EditText>().singleOrNull() ?: return@models false
            search.text.clear()
            true
        }
        action("Archive Reef check")
        waitFor("Ask about this project")
        tap("Chat history")
        choose("Show archived", "chat-active")
        action("Unarchive Reef check")
        choose("Reef check", "chat-restored-list")
        waitFor("Reef report verified")
        capture("chat-restored")
    }

    private fun projectActions(extended: Boolean) {
        tap("New")
        choose("Folder", "new-menu")
        models("folder title") { views ->
            val input = views.filterIsInstance<EditText>().singleOrNull() ?: return@models false
            input.setText("Survey notes")
            true
        }
        choose("Create", "new-folder")
        tap("More · Field notes")
        choose("Manage folders", "manage-menu")
        waitFor("Survey notes")
        capture("folders")
        tap("More · Survey notes")
        choose("Rename", "folder-menu")
        choose("Cancel", "rename-folder")
        tap("Close folders")
        tap("More · Island journal")
        choose("Move to…", "file-menu")
        if (extended) {
            fun journalFolder(): String {
                var folder: String? = null
                scenario.onActivity { activity ->
                    val list = activity.views().filterIsInstance<ListView>().single()
                    folder = (0 until list.count).mapNotNull { list.getItemAtPosition(it) as? ProjectRow.File }
                        .single { it.doc.title == "Island journal" }.doc.folderId
                }
                return checkNotNull(folder)
            }
            val original = journalFolder()
            models("Move starts disabled") { views ->
                views.filterIsInstance<TextView>().any { it.text.toString() == "Move" && !it.isEnabled }
            }
            choose("Survey notes", "move")
            models("Move enabled after destination selection") { views ->
                views.filterIsInstance<TextView>().any { it.text.toString() == "Move" && it.isEnabled }
            }
            check(journalFolder() == original)
            choose("Move", "move-confirm")
            waitFor("Survey notes")
            check(journalFolder() != original)
            capture("moved")
        } else choose("Cancel", "move")
        tap("More · Island journal")
        choose("Pin file", "pin-file")
        waitFor("Pinned")
        capture("pinned-file")
    }

    // Optional delayed synthetic provider fixture. The ordinary integration
    // test always exercises the two catalog selections and project actions.
    private fun extendedTurns() {
        select("Island journal")
        waitFor("Document, 1 pages")
        tap("Preview mode")
        choose("Markdown", "before-edit-mode")
        waitFor("The tide turned")
        tap("Chat")
        waitFor("OpenRouter · Gemini Survey · Medium")
        query("Update and open")
        scenario.onActivity { activity ->
            activity.measureDraw("first-stream") { it.text.contains("Saved the survey") }
        }
        tap("Send")
        waitFor("Stop")
        capture("working")
        waitFor("edzet_update_document")
        capture("tool-edit")
        waitFor("edzet_get_document")
        capture("tool-open")
        waitFor("Saved the survey")
        capture("streaming")
        waitFor("opened the next item")
        capture("completed")
        query("Cancel this turn")
        tap("Send")
        waitFor("Stop")
        tap("Stop", "stopping")
        waitFor("Stopped")
        capture("cancelled")
        query("Fail this turn")
        tap("Send")
        waitFor("Failed")
        capture("failed")
        tap("Chat history")
        choose("Update and open", "history")
        waitFor("Failed")
        back()
        waitFor("The reef survey is complete.")
        capture("saved-edit")
        back()
        waitFor("Island journal")
    }

    private fun MainActivity.views() = window.decorView.descendants()

    private fun View.descendants(): List<View> =
        listOf(this) + if (this is ViewGroup) (0 until childCount).flatMap { getChildAt(it).descendants() } else emptyList()

    private fun decode(code: File): String {
        val bitmap = BitmapFactory.decodeFile(code.path)
        val w = bitmap.width
        val h = bitmap.height
        val pixels = IntArray(w * h)
        bitmap.getPixels(pixels, 0, w, 0, 0, w, h)
        bitmap.recycle()
        val source = RGBLuminanceSource(w, h, pixels)
        return QRCodeReader().decode(BinaryBitmap(HybridBinarizer(source))).text
    }

    private fun connect(payload: String) {
        scenario.onActivity { activity ->
            activity.scanned(payload)
            if (payload != "invalid") activity.captureFrame("connecting")
        }
    }

    private fun doubleTap() {
        scenario.onActivity { activity ->
            val reader = activity.views().filterIsInstance<PageReader>().single()
            val t = android.os.SystemClock.uptimeMillis()
            for (i in 0..3) {
                val event = MotionEvent.obtain(t + i / 2 * 100, t + i * 50, i % 2,
                    reader.width / 2f, reader.height / 3f, 0)
                reader.dispatchTouchEvent(event)
                event.recycle()
            }
        }
    }

    private fun back() {
        scenario.onActivity { it.onBackPressedDispatcher.onBackPressed() }
        Thread.sleep(180)
    }

    private fun query(value: String) {
        scenario.onActivity { activity -> activity.views().filterIsInstance<EditText>().single().setText(value) }
        Thread.sleep(160)
    }

    private fun tap(title: String, state: String? = null) {
        scenario.onActivity { activity ->
            val target = activity.views().firstOrNull {
                it.isClickable && (it.contentDescription == title || it is TextView && it.text.toString() == title)
            } ?: error("Missing action $title")
            if (title == "Send") {
                activity.measureDraw("feedback") { it.text == "Sending…" || it.text == "Stop" || it.text == "Assistant" }
                val prompt = activity.views().filterIsInstance<EditText>().single().text.toString()
                if (prompt == "Update and open") {
                    val instant = System.currentTimeMillis()
                    target.post { File(context.filesDir, "timing.txt").appendText("send-epoch $instant ms\n") }
                }
                if (prompt == "Verify the reef" || prompt == "Summarize the survey") {
                    activity.measureDraw("reply") { it.text.contains("Clear water") || it.text.contains("Reef report verified") }
                }
            }
            check(target.performClick())
            if (state != null) activity.captureFrame(state)
        }
    }

    private fun selectSheet(index: Int) {
        scenario.onActivity { activity ->
            val tabs = activity.views().filterIsInstance<SheetTabs>().single()
            tabs.select(index)
            check(tabs.selectedTabPosition == index)
        }
    }

    private fun waitForActive(title: String) = waitUntil("desktop selection $title") { view ->
        view is TextView && view.text.toString() == title &&
            generateSequence<View>(view) { it.parent as? View }.any { it.isSelected }
    }

    private fun select(title: String) {
        waitFor(title)
        scenario.onActivity { activity ->
            val label = activity.views().filterIsInstance<TextView>().first { it !is EditText && it.text.toString() == title }
            val row = generateSequence<View>(label) { it.parent as? View }.first { it.isClickable }
            check(row.performClick())
        }
    }

    // Menus and dialogs live in a separate window from the activity.
    private fun choose(title: String, state: String) {
        if (title in setOf("Slides", "Pages", "HTML", "Markdown")) {
            // The bottom-anchored popup can move as the navigation insets settle.
            models(title) { views ->
                views.filterIsInstance<TextView>().any { it.isShown && it.isClickable && it.text.toString() == title }
            }
            captureWindow(state)
            models(title) { views ->
                views.filterIsInstance<TextView>().singleOrNull {
                    it.isShown && it.isClickable && it.text.toString() == title
                }?.performClick() == true
            }
            return
        }
        val automation = InstrumentationRegistry.getInstrumentation().uiAutomation
        // Read screen coordinates only after the popup entrance animation.
        Thread.sleep(400)
        repeat(50) {
            Thread.sleep(100)
            val item = automation.rootInActiveWindow?.findAccessibilityNodeInfosByText(title)
                ?.firstOrNull { it.packageName == context.packageName && it.text?.toString() == title }
            if (item != null) {
                captureWindow(state)
                val bounds = Rect().also(item::getBoundsInScreen)
                val now = android.os.SystemClock.uptimeMillis()
                for (action in listOf(MotionEvent.ACTION_DOWN, MotionEvent.ACTION_UP)) {
                    val event = MotionEvent.obtain(now, android.os.SystemClock.uptimeMillis(), action,
                        bounds.exactCenterX(), bounds.exactCenterY(), 0)
                    event.source = android.view.InputDevice.SOURCE_TOUCHSCREEN
                    check(automation.injectInputEvent(event, true))
                    event.recycle()
                }
                Thread.sleep(400)
                return
            }
        }
        error("Timed out waiting for $title")
    }

    private fun captureWindow(name: String) {
        val automation = InstrumentationRegistry.getInstrumentation().uiAutomation
        for (i in 1..30) {
            if (automation.rootInActiveWindow?.packageName == context.packageName) break
            Thread.sleep(100)
        }
        check(automation.rootInActiveWindow?.packageName == context.packageName)
        val screenshot = checkNotNull(automation.takeScreenshot())
        File(context.filesDir, "$name.png").outputStream().use {
            screenshot.compress(Bitmap.CompressFormat.PNG, 100, it)
        }
        screenshot.recycle()
    }

    private fun waitFor(text: String) = waitUntil(text) {
        it.contentDescription?.contains(text) == true || it is TextView && it !is EditText && it.text.contains(text)
    }

    private fun waitUntil(text: String, matches: (View) -> Boolean) {
        repeat(250) {
            Thread.sleep(100)
            var found = false
            scenario.onActivity { activity -> found = activity.views().any(matches) }
            if (found) return
        }
        capture("timeout")
        error("Timed out waiting for $text")
    }

    private fun capture(name: String) {
        Thread.sleep(220)
        scenario.onActivity { it.captureFrame(name) }
    }

    // Capture only the synthetic workspace, keeping camera frames out of test artifacts.
    private fun MainActivity.captureFrame(name: String) {
        check(window.attributes.flags and android.view.WindowManager.LayoutParams.FLAG_SECURE == 0)
        val decor = window.decorView
        check(views().none { it is com.journeyapps.barcodescanner.BarcodeView })
        fun exact(size: Int) = View.MeasureSpec.makeMeasureSpec(size, View.MeasureSpec.EXACTLY)
        decor.measure(exact(decor.width), exact(decor.height))
        decor.layout(0, 0, decor.width, decor.height)
        val bitmap = Bitmap.createBitmap(decor.width, decor.height, Bitmap.Config.ARGB_8888)
        decor.draw(Canvas(bitmap))
        File(filesDir, "$name.png").outputStream().use { bitmap.compress(Bitmap.CompressFormat.PNG, 100, it) }
        bitmap.recycle()
    }
}
