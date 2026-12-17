package com.edzet.remote

import android.content.Context
import android.content.ContextWrapper
import android.content.res.Configuration
import android.graphics.Bitmap
import android.graphics.Canvas
import android.view.KeyEvent
import android.view.View
import android.view.ViewGroup
import android.widget.EditText
import android.widget.TextView
import androidx.test.platform.app.InstrumentationRegistry
import java.io.File
import java.time.Instant
import org.junit.Test

class SidebarParityTest {
    private val docs = listOf(
        Document("journal", "Island journal", "note", metric = "3 words", language = "en"),
        Document("deck", "Island visit", "presentation", metric = "2 slides", language = "en"),
        Document("grid", "Survey data", "spreadsheet", metric = "1 sheet", language = "en"),
        Document("trail", "Research trail", "browser", metric = "0 pages", language = "en"),
        Document("notes", "Field notes", "note", metric = "150 words", language = "en"),
    )
    private val project = Project("/demo/Island journal", "Island journal", docs, activeId = "journal")

    private fun View.all(): List<View> = listOf(this) + if (this is ViewGroup)
        (0 until childCount).flatMap { getChildAt(it).all() } else emptyList()

    @Test fun selectionAndSearch() {
        val runner = InstrumentationRegistry.getInstrumentation()
        runner.runOnMainSync {
            val filter = Filter()
            var opened: Document? = null
            val library = Library(runner.targetContext, project, filter, { opened = it }, {}, {})
            val view = library.view()
            val search = view.all().filterIsInstance<EditText>().single()
            val projectName = view.all().filterIsInstance<TextView>().first { it.text.toString() == project.name }
            generateSequence<View>(projectName) { it.parent as? View }.first { it.isClickable }.performClick()
            check(filter.collapsed)
            search.setText("Island")
            library.searchResults("Island", mapOf("notes" to "island notes"))
            search.onEditorAction(android.view.inputmethod.EditorInfo.IME_ACTION_SEARCH)
            check(opened == docs.first() && !filter.collapsed)
            search.setText("No such file")
            library.searchResults("Island", mapOf("notes" to "island notes"))
            opened = null
            search.onEditorAction(android.view.inputmethod.EditorInfo.IME_ACTION_SEARCH)
            check(opened == null)
            check(search.dispatchKeyEvent(KeyEvent(KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_ESCAPE)))
            check(filter.query.isEmpty())
        }
    }

    @Test fun states() {
        val runner = InstrumentationRegistry.getInstrumentation()
        runner.runOnMainSync {
            for (width in listOf(320, 420)) for (night in listOf(false, true)) {
                val base = runner.targetContext.createConfigurationContext(Configuration().apply {
                    screenWidthDp = width
                    uiMode = if (night) Configuration.UI_MODE_NIGHT_YES else Configuration.UI_MODE_NIGHT_NO
                })
                val prefs = base.getSharedPreferences("sidebar.test", Context.MODE_PRIVATE)
                val context = object : ContextWrapper(base) {
                    override fun getSharedPreferences(name: String?, mode: Int) =
                        if (name == "edzet.files-view") prefs else super.getSharedPreferences(name, mode)
                }
                val ui = StudioUi(context)
                val theme = if (night) "dark" else "light"
                val now = System.currentTimeMillis()
                val live = docs.mapIndexed { i, doc ->
                    doc.id to SidebarFile(i == 1, "", listOf("Unsaved", "Saving…", "Conflict", "", "Not saved")[i],
                        if (i == 0) now - 64000 else null, if (i == 1) 3 else null, emptyList())
                }.toMap()
                val mixed = project.copy(chats = 8, folders = mapOf("f" to "Research", "g" to "ދިވެހި"),
                    files = docs.mapIndexed { i, doc ->
                        doc.copy(title = if (i == 0) "ދިވެހި ލިޔުން" else doc.title,
                            language = if (i == 0) "dv" else "en", chats = 2, folderId = "f",
                            updatedAt = Instant.ofEpochMilli(now - 7200000).toString())
                    })
                fun capture(view: View, name: String) {
                    fun spec(dp: Int) = View.MeasureSpec.makeMeasureSpec(ui.dp(dp), View.MeasureSpec.EXACTLY)
                    view.measure(spec(width), spec(800))
                    view.layout(0, 0, view.measuredWidth, view.measuredHeight)
                    val bitmap = Bitmap.createBitmap(view.width, view.height, Bitmap.Config.ARGB_8888)
                    view.draw(Canvas(bitmap))
                    File(base.filesDir, "sidebar-$width-$theme-$name.png").outputStream().use {
                        check(bitmap.compress(Bitmap.CompressFormat.PNG, 100, it))
                    }
                    bitmap.recycle()
                }
                fun render(name: String, data: Project = project, filter: Filter = Filter()): View {
                    val library = Library(context, data, filter, {}, {}, {})
                    val view = library.view()
                    if (name == "stale") {
                        library.showSidebar(live)
                        library.showSidebar(null)
                    } else if (data === mixed) library.showSidebar(live)
                    if (filter.query.isNotEmpty()) {
                        view.all().filterIsInstance<EditText>().single().requestFocus()
                        library.searchResults("old", mapOf("notes" to "stale result"))
                        if (data === mixed) library.searchResults(filter.query, mapOf("notes" to "Some island notes"))
                    }
                    capture(view, name)
                    return view
                }
                prefs.edit().clear().apply()
                val normal = render("normal")
                check(normal.all().filterIsInstance<TextView>().count { it.text.toString() == "Island journal" && it.width > 0 } == 2)
                check(normal.all().filterIsInstance<TextView>().any { it.text.toString() == "Field notes" })
                render("collapsed", filter = Filter().apply { collapsed = true })
                render("empty", project.copy(files = emptyList()))
                render("search", filter = Filter("Island"))
                render("none", filter = Filter("No such file"))
                render("body", mixed, Filter("Island"))
                val stale = render("stale", mixed)
                check(stale.all().filterIsInstance<TextView>().none { it.text.startsWith("Working") })
                prefs.edit().putBoolean("compact", true).apply()
                render("compact")
                prefs.edit().putBoolean("project.${project.id}", true)
                    .putStringSet("files.${project.id}", setOf("notes")).apply()
                render("folders", mixed, Filter().apply { managingFolders = true })
                prefs.edit().putBoolean("focus", true).putBoolean("summary", false)
                    .putBoolean("details", false).putBoolean("compact", false).apply()
                render("focus", mixed)
                prefs.edit().clear().apply()
            }
        }
    }
}
