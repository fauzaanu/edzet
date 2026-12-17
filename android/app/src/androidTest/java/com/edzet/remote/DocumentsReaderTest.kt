package com.edzet.remote

import android.content.res.Configuration
import android.graphics.Bitmap
import android.graphics.Canvas
import android.text.Spanned
import android.text.style.BackgroundColorSpan
import android.text.style.UnderlineSpan
import android.view.View
import android.view.ViewGroup
import android.widget.TextView
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.Test
import java.io.File

class DocumentsReaderTest {
    private fun View.all(): Sequence<View> = sequence {
        yield(this@all)
        if (this@all is ViewGroup) for (i in 0 until childCount) yieldAll(getChildAt(i).all())
    }

    @Test fun savedMarkdown() {
        val instrumentation = InstrumentationRegistry.getInstrumentation()
        val cases = mapOf(
            "classic" to """
                # Island notes

                The **tide** turned. ==High water== at *noon*.

                > ދިވެހި ނޯޓު 2026

                - [x] Read the log
                - [ ] Review the survey and record observations

                Name | Depth
                --- | ---:
                Reef | 12 m

                ```kt
                val depth = 12
                ```
            """,
            "rich" to """
                # ދިވެހި ނޯޓު

                {align=center}
                [Survey]{u=single color=#1355ac size=17pt} and **notes** [2]{sup=true}

                [Reference](https://example.invalid) and `code` ~~removed~~ ==mark==

                1. ދިވެހި 2026
                   1. Mixed text ދިވެހި

                :::table{dir=rtl caption="Depth"}
                | ދިވެހި | < | m |
                |:-|:-:|-:|
                | Reef | **A** | 12 |
                | ^ | B | 18 |
                :::

                ![Map](assets/map.png){caption="{n}: Lagoon"}

                ---
                > English quote
            """,
            "empty" to "",
        )
        instrumentation.runOnMainSync {
            for (dark in listOf(false, true)) for ((name, body) in cases) {
                val ctx = instrumentation.targetContext.createConfigurationContext(Configuration().apply {
                    uiMode = if (dark) Configuration.UI_MODE_NIGHT_YES else Configuration.UI_MODE_NIGHT_NO
                })
                val parsed = parseEdzetMarkdown(body.trimIndent(), if (name == "rich") """{"dialect":2}""" else "{}")
                if (name == "empty") parsed.put("truncated", true)
                val root = previewView(ctx, Document("test", "Survey", "note"), parsed)
                val width = ((if (dark) 304 else 396) * ctx.resources.displayMetrics.density).toInt()
                root.layoutDirection = View.LAYOUT_DIRECTION_LTR
                root.measure(View.MeasureSpec.makeMeasureSpec(width, View.MeasureSpec.EXACTLY), 0)
                root.layout(0, 0, width, root.measuredHeight)
                if (InstrumentationRegistry.getArguments().getString("documentsCapture") == "yes") {
                    val image = Bitmap.createBitmap(width, root.height, Bitmap.Config.ARGB_8888)
                    image.eraseColor(Palette(ctx).canvas)
                    root.draw(Canvas(image))
                    File(ctx.filesDir, "documents-$name-$dark.png").outputStream().use {
                        image.compress(Bitmap.CompressFormat.PNG, 100, it)
                    }
                    image.recycle()
                }
                val views = root.all().filterIsInstance<TextView>().toList()
                fun find(value: String) = views.first { it.text.contains(value) }
                when (name) {
                    "classic" -> {
                        check(find("Island notes").isAccessibilityHeading)
                        val quote = find("2026")
                        check(quote.layout.getParagraphDirection(0) == -1)
                        check((quote.parent as ViewGroup).getChildAt(1).left > quote.right)
                        check(find("Depth").layout.getLineLeft(0) > 0)
                        val text = find("High water").text as Spanned
                        check(text.getSpans(0, text.length, BackgroundColorSpan::class.java).isNotEmpty())
                        check(find("☑").right <= find("Read the log").left)
                    }
                    "rich" -> {
                        val text = find("Survey").text as Spanned
                        check(text.getSpans(0, text.length, UnderlineSpan::class.java).isNotEmpty())
                        check(find("2026").right <= (find("2026").parent as ViewGroup).getChildAt(1).left)
                        check(find("Map").urls.isEmpty())
                        check(find("Reef").height > find("12").height)
                        check(find("Reef").left > find("12").left)
                        find("Figure 1: Lagoon")
                    }
                    else -> { find("No saved text"); find("Showing part") }
                }
            }
        }
    }
}
