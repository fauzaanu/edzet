package com.edzet.remote

import android.content.res.Configuration
import android.graphics.Bitmap
import android.graphics.Canvas
import android.util.DisplayMetrics
import android.view.ContextThemeWrapper
import android.view.View
import android.view.View.MeasureSpec
import android.view.ViewGroup
import android.widget.CheckBox
import android.widget.EditText
import android.widget.ListView
import android.widget.ScrollView
import android.widget.TextView
import androidx.core.view.descendants
import androidx.test.platform.app.InstrumentationRegistry
import java.io.File
import org.json.JSONArray
import org.json.JSONObject
import org.junit.Test

class ComponentCatalogShotsTest {
    private val widthDp = 360

    @Test fun captureCatalog() {
        val runner = InstrumentationRegistry.getInstrumentation()
        val base = runner.targetContext
        val output = File(base.filesDir, "catalog-shots").apply { mkdirs() }
        val components = JSONArray()
        for (component in GalleryComponent.entries) {
            val sourceSet = if (component == GalleryComponent.Switch) "debug" else "main"
            val metadata = JSONObject()
                .put("id", component.name)
                .put("label", component.label)
                .put("kind", if (component.isBlock) "block" else "primitive")
                .put("androidSource", "android/app/src/$sourceSet/java/com/edzet/remote/${component.source}")
                .put("widthDp", widthDp)
                .put("status", "native")
            for (theme in listOf("light", "dark")) {
                val dark = theme == "dark"
                val name = "${component.name}-$theme.png"
                // Fix the review scale at 3x, independently of the emulator's display settings.
                val config = Configuration(base.resources.configuration).apply {
                    fontScale = 1f
                    densityDpi = DisplayMetrics.DENSITY_XXHIGH
                    screenWidthDp = widthDp
                    screenHeightDp = 800 // Keep the native usage and project scroll limits deterministic.
                    uiMode = (uiMode and Configuration.UI_MODE_NIGHT_MASK.inv()) or
                        if (dark) Configuration.UI_MODE_NIGHT_YES else Configuration.UI_MODE_NIGHT_NO
                }
                val context = ContextThemeWrapper(base.createConfigurationContext(config), R.style.AppTheme)
                lateinit var bitmap: Bitmap
                runner.runOnMainSync {
                    val gallery = GalleryComponents(context, bilingual = true)
                    check(gallery.p.dark == dark)
                    bitmap = gallery.capture(component)
                }
                try {
                    File(output, name).outputStream().use {
                        check(bitmap.compress(Bitmap.CompressFormat.PNG, 100, it))
                    }
                } finally {
                    bitmap.recycle()
                }
                metadata.put(theme, name)
            }
            components.put(metadata)
        }
        File(output, "manifest.json").writeText(JSONObject().put("components", components).toString(2) + "\n")
    }

    private fun GalleryComponents.capture(component: GalleryComponent): Bitmap {
        val view = when (component) {
            GalleryComponent.Modal -> {
                val alert = dialog().apply { create() }
                check(Palette(alert.context).dark == p.dark)
                alert.window!!.decorView
            }
            else -> sample(component)
        }
        // Full-width panels already include their own insets. Chat options is a sheet.
        val margin = if (component.isBlock && component != GalleryComponent.ChatOptions) 0 else dp(12)
        val width = dp(widthDp)
        view.measure(MeasureSpec.makeMeasureSpec(width - 2 * margin, MeasureSpec.EXACTLY),
            MeasureSpec.makeMeasureSpec(0, MeasureSpec.UNSPECIFIED))
        view.layout(0, 0, view.measuredWidth, view.measuredHeight)
        check(view.height > 0)
        if (component == GalleryComponent.Input) {
            val focused = (view as ViewGroup).descendants.filterIsInstance<EditText>().single { it.text.isNotEmpty() }
            focused.isCursorVisible = false
            check(focused.requestFocus() && focused.layout.getParagraphDirection(0) == -1)
        }
        if (component == GalleryComponent.Checkbox || component == GalleryComponent.ChatOptions) {
            val boxes = (view as ViewGroup).descendants.filterIsInstance<CheckBox>().toList()
            check(boxes.any { it.isChecked } && boxes.any { !it.isChecked })
            check(boxes.all { it.height >= dp(48) })
        }
        if (component.isBlock) {
            for (child in (view as ViewGroup).descendants) {
                when (child) {
                    is ScrollView -> check(child.getChildAt(0).height <= child.height) { "$component scrolls" }
                    is ListView -> check(child.childCount == child.count) { "$component has hidden rows" }
                    is TextView -> child.layout?.let { layout ->
                        check((0 until layout.lineCount).none { layout.getEllipsisCount(it) > 0 }) {
                            "$component truncated ${child.text}"
                        }
                    }
                }
            }
        }
        view.jumpDrawablesToCurrentState()
        val image = Bitmap.createBitmap(width, view.height + 2 * margin, Bitmap.Config.ARGB_8888)
        Canvas(image).apply {
            drawColor(p.canvas)
            translate(margin.toFloat(), margin.toFloat())
            view.draw(this)
        }
        return image
    }
}
