package com.edzet.remote

import android.graphics.Bitmap
import android.graphics.Canvas
import android.os.ParcelFileDescriptor
import android.view.View
import android.view.ViewGroup
import android.widget.TextView
import androidx.test.core.app.ActivityScenario
import androidx.test.platform.app.InstrumentationRegistry
import java.io.File
import java.util.Base64
import org.json.JSONObject
import org.junit.Test

class PageTransferTest {
    @Test fun rejectMixedOrReorderedFramesAndUnlinkImmediately() {
        val cache = InstrumentationRegistry.getInstrumentation().targetContext.cacheDir
        val chunk = 512 shl 10
        fun frame(offset: Int) = JSONObject().apply {
            put("format", "pdf")
            put("projectId", "project")
            put("documentId", "story")
            put("version", 2)
            put("offset", offset)
            put("size", chunk + 1)
            val bytes = if (offset == 0) "%PDF-".toByteArray().copyOf(chunk) else byteArrayOf(0)
            put("data", Base64.getEncoder().encodeToString(bytes))
        }
        PageDownload(InstrumentationRegistry.getInstrumentation().targetContext, "project", "story").use { download ->
            check(download.append(frame(0)) == null)
            check(download.offset == chunk && download.version == 2)
            val descriptor = checkNotNull(download.append(frame(chunk)))
            ParcelFileDescriptor.AutoCloseInputStream(descriptor).use { input ->
                check(input.readBytes().contentEquals("%PDF-".toByteArray().copyOf(chunk + 1)))
            }
        }
        for ((key, value) in mapOf("format" to "html", "projectId" to "other", "documentId" to "other",
            "version" to 3, "offset" to 1, "size" to Int.MAX_VALUE)) {
            PageDownload(InstrumentationRegistry.getInstrumentation().targetContext, "project", "story").use {
                check(it.append(frame(0)) == null)
                check(cache.listFiles().orEmpty().none { f -> f.name.startsWith("edzet-") && f.extension == "pdf" })
                check(runCatching { it.append(frame(chunk).put(key, value)) }.isFailure)
            }
        }
    }

    private fun labels(view: View): List<String> = when (view) {
        is TextView -> listOf(view.text.toString())
        is ViewGroup -> (0 until view.childCount).flatMap { labels(view.getChildAt(it)) }
        else -> emptyList()
    }

    @Test fun emptyBrowserTrail() {
        ActivityScenario.launch(MainActivity::class.java).use { scenario ->
            scenario.onActivity { activity ->
                val doc = Document("sample", "Research", "browser")
                val detail = Detail(activity, doc, Project("fixture", "Field notes", listOf(doc)), {}, {}, {}, mode = "preview")
                detail.show(JSONObject("""{"ok":true,"format":"browser","nodes":[]}"""))
                val view = detail.view
                check(!doc.paged && doc.fileType.label == "Browser")
                check(labels(view).containsAll(listOf("Research", "Browser Trail", "No pages yet")))
                fun exact(n: Int) = View.MeasureSpec.makeMeasureSpec(n, View.MeasureSpec.EXACTLY)
                fun capture(name: String) {
                    val metrics = activity.resources.displayMetrics
                    view.measure(exact(metrics.widthPixels), exact(metrics.heightPixels))
                    view.layout(0, 0, view.measuredWidth, view.measuredHeight)
                    val bitmap = Bitmap.createBitmap(view.width, view.height, Bitmap.Config.ARGB_8888)
                    val canvas = Canvas(bitmap)
                    canvas.drawColor(Palette(activity).canvas)
                    view.draw(canvas)
                    File(activity.filesDir, "$name.png").outputStream().use {
                        bitmap.compress(Bitmap.CompressFormat.PNG, 100, it)
                    }
                    bitmap.recycle()
                }
                capture("empty-trail")
                detail.show(JSONObject("""{"ok":true,"format":"browser","nodes":[
                    {"title":"Coral atlas"},{"title":"Lagoon study","parent":1,"active":true}
                ]}"""))
                val populated = labels(view)
                check("No pages yet" !in populated)
                check(populated.containsAll(listOf("Research", "Browser Trail", "Coral atlas", "Lagoon study")))
                check(populated.any { "Page 2" in it && "From page 1" in it && "Active" in it })
                capture("populated-trail")
            }
        }
    }
}
