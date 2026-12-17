package com.edzet.remote

import android.content.res.Configuration
import android.graphics.Bitmap
import android.graphics.Canvas
import android.util.Base64
import android.view.View
import androidx.test.platform.app.InstrumentationRegistry
import java.io.File
import org.json.JSONArray
import org.json.JSONObject
import org.junit.Test

class ProjectCardSidebarTest {
    private val docs = listOf("note", "presentation", "spreadsheet", "browser", "note").mapIndexed { index, kind ->
        Document("d$index", if (index == 0) "ދިވެހި ލިޔުން" else "Field notes $index", kind,
            metric = "12", chats = 2, version = 2, language = "en", folder = "Research")
    }
    private val project = Project("project", "Island journal", docs)
    private val icon = Base64.encodeToString(ByteArray(1024) { byteArrayOf(12, 95, -41, -1)[it % 4] }, Base64.NO_WRAP)
    private val now = System.currentTimeMillis()
    private val reply = JSONObject().put("ok", true).put("projectId", project.id).put("rows", JSONArray().apply {
        docs.forEachIndexed { index, doc ->
            put(JSONObject().put("id", doc.id).put("version", 2)
                .put("save", listOf("dirty", "failed", "conflict", "", "saving")[index])
                .put("active", index == 0).apply {
                    if (index == 0) put("working", now - 64000)
                    if (index == 1) put("checks", 3)
                    if (index == 3) put("icons", JSONArray(listOf(icon)))
                })
        }
    })

    @Test fun scope() {
        check(project.copy(id = "elsewhere").sidebar(reply).isEmpty())
        val rows = project.sidebar(reply)
        check(rows.getValue("d1").checks == 3)
        check(rows.getValue("d0").startedAt == now - 64000)
        check(sidebarIcon(rows.getValue("d3").icons.single())?.width == 16)
        check(sidebarIcon("!".repeat(1368)) == null)
        check(project.copy(files = docs.map { it.copy(version = 3) }).sidebar(reply).isEmpty())
    }

    @Test fun renderSidebar() {
        val runner = InstrumentationRegistry.getInstrumentation()
        runner.runOnMainSync {
            for (width in listOf(320, 420)) for (compact in listOf(false, true)) {
                val context = runner.targetContext.createConfigurationContext(Configuration().apply {
                    screenWidthDp = width
                    uiMode = if (compact) Configuration.UI_MODE_NIGHT_YES else Configuration.UI_MODE_NIGHT_NO
                })
                with(ProjectCard(context, project)) {
                    sidebar = project.sidebar(reply)
                    val frame = column().apply {
                        setBackgroundColor(surface)
                        addView(heading(false, true, false, {}, {}, {}, {}, caption(activity(now)!!, 11)))
                        docs.forEachIndexed { index, doc ->
                            val row = FileRow()
                            row.bind(ProjectRow.File(doc), docs.getOrNull(index - 1)?.let { ProjectRow.File(it) },
                                compact, true, "", {}, {}, {})
                            row.tick(now)
                            addView(row.view, FULL, WRAP)
                        }
                    }
                    frame.measure(View.MeasureSpec.makeMeasureSpec(dp(width - 30), View.MeasureSpec.EXACTLY),
                        View.MeasureSpec.makeMeasureSpec(0, View.MeasureSpec.UNSPECIFIED))
                    frame.layout(0, 0, frame.measuredWidth, frame.measuredHeight)
                    val bitmap = Bitmap.createBitmap(frame.width, frame.height, Bitmap.Config.ARGB_8888)
                    frame.draw(Canvas(bitmap))
                    File(context.filesDir, "sidebar-$width-$compact.png").outputStream().use {
                        check(bitmap.compress(Bitmap.CompressFormat.PNG, 100, it))
                    }
                    bitmap.recycle()
                }
            }
        }
    }
}
