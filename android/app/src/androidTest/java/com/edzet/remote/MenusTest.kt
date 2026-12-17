package com.edzet.remote

import android.content.res.Configuration
import android.graphics.Bitmap
import android.graphics.Canvas
import android.view.ContextThemeWrapper
import android.view.View
import android.view.ViewGroup
import android.view.inspector.WindowInspector
import android.widget.EditText
import android.widget.TextView
import androidx.test.core.app.ActivityScenario
import androidx.test.platform.app.InstrumentationRegistry
import java.io.File
import org.junit.Test

class MenusTest {
    @Test fun libraryMenus() {
        org.junit.Assume.assumeTrue(android.os.Build.VERSION.SDK_INT >= 29)
        val runner = InstrumentationRegistry.getInstrumentation()
        val doc = Document("a", "Journal", "note", version = 2)
        val project = Project("menus-test", "Survey", listOf(doc, Document("b", "Deck", "presentation")),
            folders = mapOf("x" to "Archive", "y" to "ދިވެހި"), folderVersions = mapOf("x" to 1, "y" to 1))
        fun View.all(): Sequence<View> = sequence {
            yield(this@all)
            if (this@all is ViewGroup) for (i in 0 until childCount) yieldAll(getChildAt(i).all())
        }
        fun views() = WindowInspector.getGlobalWindowViews().asReversed().asSequence().flatMap { it.all() }
        fun click(title: String) {
            runner.waitForIdleSync()
            runner.runOnMainSync {
                var target = views().filter { it.isShown &&
                    (it.contentDescription == title || it is TextView && it.text.toString() == title) }
                    .firstOrNull { it.isClickable || (it.parent as? View)?.isClickable == true } ?: error("Missing $title")
                while (!target.isClickable) target = target.parent as View
                check(target.isEnabled && target.performClick())
            }
        }
        ActivityScenario.launch(MainActivity::class.java).use { scenario ->
            for (dark in listOf(false, true)) {
                lateinit var library: Library
                val calls = mutableListOf<List<String>>()
                lateinit var decor: View
                scenario.onActivity { activity ->
                    decor = activity.window.decorView
                    val context = ContextThemeWrapper(activity, R.style.AppTheme).apply {
                        applyOverrideConfiguration(Configuration().apply {
                            uiMode = if (dark) Configuration.UI_MODE_NIGHT_YES else Configuration.UI_MODE_NIGHT_NO
                        })
                    }
                    library = Library(context, project, Filter(), {}, {}, {}, action = { op, id, value ->
                        calls.add(listOf(op, id, value))
                    })
                    activity.setContentView(library.view().apply {
                        setBackgroundColor(Palette(context).canvas)
                        setPadding(12, 96, 12, 96)
                    })
                }
                fun shot(name: String) {
                    runner.waitForIdleSync()
                    Thread.sleep(280)
                    lateinit var image: Bitmap
                    runner.runOnMainSync {
                        image = Bitmap.createBitmap(decor.width, decor.height, Bitmap.Config.ARGB_8888)
                        val canvas = Canvas(image)
                        val origin = IntArray(2).also(decor::getLocationOnScreen)
                        val windows = WindowInspector.getGlobalWindowViews().filter { it.isShown }
                        check(decor in windows)
                        for (window in windows) {
                            val point = IntArray(2).also(window::getLocationOnScreen)
                            canvas.save()
                            canvas.translate((point[0] - origin[0]).toFloat(), (point[1] - origin[1]).toFloat())
                            window.draw(canvas)
                            canvas.restore()
                        }
                    }
                    File(runner.targetContext.filesDir, "menus-${if (dark) "dark" else "light"}-$name.png")
                        .outputStream().use { check(image.compress(Bitmap.CompressFormat.PNG, 100, it)) }
                    image.recycle()
                }
                runner.waitForIdleSync()
                Thread.sleep(220)
                click("Files view")
                shot("view")
                click("Compact rows")
                shot("compact")
                click("Compact rows")
                click("New")
                shot("new")
                click("Folder")
                check(calls.removeAt(0) == listOf("create", "", "folder"))
                click("More · Survey")
                shot("project")
                click("Pin project")
                click("More · Survey")
                shot("unpin-project")
                click("Unpin project")
                click("More · Survey")
                click("Manage folders")
                click("More · Archive")
                shot("folder")
                click("Rename")
                shot("rename-folder")
                click("Cancel")
                check(calls.isEmpty())
                click("More · Archive")
                click("Reorder…")
                shot("reorder")
                click("Move down")
                check(calls.removeAt(0) == listOf("reorderFolder", "x", "1"))
                click("Close folders")
                click("More · Journal")
                shot("file")
                click("Pin file")
                click("More · Journal")
                shot("unpin-file")
                click("Unpin file")
                click("More · Journal")
                click("Duplicate")
                check(calls.removeAt(0) == listOf("duplicate", "a", ""))
                click("More · Journal")
                click("Move to…")
                shot("move")
                click("ދިވެހި")
                shot("selected")
                check(calls.isEmpty())
                click("Move")
                check(calls.removeAt(0) == listOf("move", "a", "y"))
                click("More · Deck")
                shot("deck")
                click("Rename")
                shot("rename")
                fun enter(value: String) = runner.runOnMainSync {
                    views().filterIsInstance<EditText>().first { it.hint == "Name" }.setText(value)
                }
                enter("ދ".repeat(129))
                shot("error")
                enter("ދިވެހި")
                runner.runOnMainSync { library.replace(project.copy(files = listOf(doc))) }
                click("Rename")
                check(calls.isEmpty())
                shot("stale")
                runner.runOnMainSync { library.notice("") }
                scenario.onActivity {
                    MenusDialog(decor.findViewById<ViewGroup>(android.R.id.content).getChildAt(0), "New folder").name(null) { value ->
                        calls.add(listOf(value))
                    }
                }
                enter(" Archive ")
                shot("create")
                click("Create")
                check(calls.single() == listOf("Archive"))
            }
        }
    }
}
