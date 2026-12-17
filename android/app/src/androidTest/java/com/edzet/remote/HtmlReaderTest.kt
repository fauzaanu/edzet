package com.edzet.remote

import android.os.SystemClock
import android.view.View
import android.view.ViewGroup
import android.webkit.WebView
import androidx.test.core.app.ActivityScenario
import androidx.test.platform.app.InstrumentationRegistry
import org.json.JSONObject
import org.junit.Test

class HtmlReaderTest {
    private fun View.descendants(): Sequence<View> = sequence {
        yield(this@descendants)
        if (this@descendants is ViewGroup) {
            for (i in 0 until childCount) yieldAll(getChildAt(i).descendants())
        }
    }

    @Test fun detailLoadsAndReleasesReaderOnEachOpen() {
        val doc = Document("note", "Island journal", "note")
        val project = Project("project", "Field notes", listOf(doc))
        ActivityScenario.launch(MainActivity::class.java).use { scenario ->
            repeat(2) { index ->
                val title = "Journal $index"
                lateinit var reader: WebView
                scenario.onActivity { activity ->
                    val detail = Detail(activity, doc, project, {}, {}, {}, mode = "html")
                    activity.setContentView(detail.view)
                    detail.show(JSONObject().put("ok", true).put("html",
                        "<meta charset=utf-8><title>$title</title><p>The tide turned. ދިވެހި</p>"))
                    reader = detail.view.descendants().filterIsInstance<WebView>().single()
                }
                val deadline = SystemClock.uptimeMillis() + 15_000
                var loaded = false
                while (!loaded && SystemClock.uptimeMillis() < deadline) {
                    scenario.onActivity {
                        check(reader.isAttachedToWindow) { "Reader detached during load" }
                        loaded = reader.progress == 100 && reader.contentHeight > 0 && reader.title == title
                    }
                    if (!loaded) SystemClock.sleep(50)
                }
                check(loaded) { "HTML did not render on open ${index + 1}" }
                scenario.onActivity { it.setContentView(View(it)) }
                InstrumentationRegistry.getInstrumentation().waitForIdleSync()
                scenario.onActivity { check(!reader.isAttachedToWindow && reader.parent == null) }
            }
        }
    }

    @Suppress("DEPRECATION")
    @Test fun readerIsOfflineAndRejectsNavigation() {
        val instrumentation = InstrumentationRegistry.getInstrumentation()
        instrumentation.runOnMainSync {
            val reader = htmlView(instrumentation.targetContext, "<p>ދިވެހި</p>") as WebView
            try {
                with(reader.settings) {
                    check(blockNetworkLoads && !javaScriptEnabled && !domStorageEnabled)
                    check(!allowFileAccess && !allowContentAccess)
                    check(!allowFileAccessFromFileURLs && !allowUniversalAccessFromFileURLs)
                }
                for (url in listOf("https://example.invalid", "file:///missing", "intent:example", "data:text/html,test")) {
                    check(reader.webViewClient.shouldOverrideUrlLoading(reader, url))
                }
            } finally {
                reader.destroy()
            }
        }
    }
}
