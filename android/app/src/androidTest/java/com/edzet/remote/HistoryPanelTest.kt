package com.edzet.remote

import android.content.res.Configuration
import android.graphics.Bitmap
import android.graphics.Canvas
import android.view.ContextThemeWrapper
import android.view.View
import android.view.ViewGroup
import android.widget.EditText
import android.widget.TextView
import androidx.test.platform.app.InstrumentationRegistry
import java.io.File
import org.json.JSONObject
import org.junit.Test

class HistoryPanelTest {
    private fun View.all(): List<View> = listOf(this) +
        if (this is ViewGroup) (0 until childCount).flatMap { getChildAt(it).all() } else emptyList()

    @Test fun headerAndHistory() {
        val runner = InstrumentationRegistry.getInstrumentation()
        runner.runOnMainSync {
            for ((theme, width) in listOf("light" to 360, "dark" to 320)) {
                val config = Configuration(runner.targetContext.resources.configuration)
                config.uiMode = if (theme == "light") Configuration.UI_MODE_NIGHT_NO else Configuration.UI_MODE_NIGHT_YES
                with(StudioUi(ContextThemeWrapper(runner.targetContext.createConfigurationContext(config), R.style.AppTheme))) {
                    fun capture(name: String, view: View, w: Int = width - 32) {
                        view.measure(View.MeasureSpec.makeMeasureSpec(dp(w), View.MeasureSpec.EXACTLY),
                            View.MeasureSpec.makeMeasureSpec(dp(592), View.MeasureSpec.AT_MOST))
                        view.layout(0, 0, view.measuredWidth, view.measuredHeight)
                        val bitmap = Bitmap.createBitmap(view.width, view.height, Bitmap.Config.ARGB_8888)
                        val canvas = Canvas(bitmap)
                        canvas.drawColor(p.canvas)
                        view.draw(canvas)
                        File(ctx.filesDir, "history-$theme-$name.png").outputStream().use {
                            check(bitmap.compress(Bitmap.CompressFormat.PNG, 100, it))
                        }
                        bitmap.recycle()
                    }
                    var clicked = ""
                    val header = HistoryHeader(ctx, "story", { clicked = "list" }, { clicked = "new" }, { clicked = "close" })
                    header.actions(true, true)
                    capture("header", header.view, width)
                    check(header.view.height == dp(48) + dp(36) + dp(1))
                    for ((label, action) in mapOf("Chat history" to "list", "New chat" to "new", "Close chat" to "close")) {
                        header.view.all().single { it.contentDescription == label }.performClick()
                        check(clicked == action)
                    }
                    val long = HistoryHeader(ctx, "ދިވެހި · An especially long project name for a narrow screen", {}, {}, {})
                    long.actions(true, false)
                    capture("long", long.view, width)
                    check(!long.view.all().single { it.contentDescription == "New chat" }.isEnabled)

                    val operations = mutableListOf<String>()
                    lateinit var respond: (JSONObject) -> Unit
                    val panel = HistoryPanel(ctx, "a", false, { it.settings.model }, {}, { clicked = it?.id ?: "new" },
                        { op, _, done -> operations.add(op); respond = done },
                        { op, _, _, done -> operations.add(op); done() })
                    val root = panel.view
                    fun click(label: String) {
                        val child = root.all().single { it.contentDescription == label || it is TextView && it.text.toString() == label }
                        check(child.isEnabled && child.performClick())
                    }
                    fun reply(vararg titles: String) {
                        val page = JSONObject().put("items", org.json.JSONArray())
                        for ((index, title) in titles.withIndex()) {
                            page.getJSONArray("items").put(JSONObject().put("title", title)
                                .put("id", if (titles.size == 1) "c" else ('a' + index).toString())
                                .put("model", "GPT-6.3-Astra").put("harness", "codex"))
                        }
                        respond(page)
                    }
                    panel.load()
                    capture("loading", root)
                    reply("Verify the reef", "ދިވެހި · Field notes")
                    capture("active", root)
                    click("Show archived")
                    reply("Survey notes")
                    capture("archived", root)
                    click("Rename Verify the reef")
                    capture("rename", root)
                    click("Cancel rename")
                    click("Unarchive Survey notes")
                    click("Rename Survey notes")
                    val input = root.all().filterIsInstance<EditText>().single { it.hint == "Chat title" }
                    input.setText(" ")
                    check(!root.all().single { it.contentDescription == "Save title" }.isEnabled)
                    capture("invalid", root)
                    input.setText("  Survey  ")
                    click("Save title")
                    click("Archive Survey")
                    check(operations == listOf("threads", "chatArchived", "chatRestore", "chatRename", "chatArchive"))
                    val search = root.all().filterIsInstance<EditText>().single()
                    search.setText("Verify")
                    click("Show archived")
                    capture("search", root)
                    search.setText("missing")
                    click("Show archived")
                    capture("empty", root)
                    click("Clear search")
                    check(search.text.isEmpty())
                    click("New chat")
                    check(clicked == "new")

                    val pages = HistoryPanel(ctx, "a", true, { it.settings.model }, {}, {},
                        { _, cursor, done -> operations.add(cursor); respond = done },
                        { _, _, _, _ -> error("Running chat should be protected") })
                    pages.load()
                    respond(JSONObject("""{"items":[{"id":"a","title":"Working title","model":"Astra","harness":"codex"}],"cursor":"next"}"""))
                    capture("working", pages.view)
                    check(!pages.view.all().single { it.contentDescription == "Archive Working title" }.isEnabled)
                    pages.view.all().filterIsInstance<EditText>().single().setText("reef")
                    pages.view.all().filterIsInstance<TextView>().single { it.text == "Load more" }.performClick()
                    check(operations.last() == "next")
                    reply("Reef survey")
                    check(pages.view.all().filterIsInstance<TextView>().any { it.text == "Reef survey" })
                    val empty = HistoryPanel(ctx, "", false, { "" }, {}, {}, { _, _, done -> respond = done },
                        { _, _, _, _ -> error("Unexpected mutation") })
                    empty.load()
                    reply()
                    capture("none", empty.view)
                    empty.view.all().filterIsInstance<TextView>().single { it.text == "Show archived" }.performClick()
                    reply()
                    capture("none-archived", empty.view)
                }
            }
        }
    }
}
