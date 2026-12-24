package com.edzet.remote

import android.content.Context
import android.graphics.Canvas
import android.graphics.LinearGradient
import android.graphics.Paint
import android.graphics.Path
import android.graphics.Shader
import android.graphics.Typeface
import android.view.Gravity
import android.view.View
import android.widget.FrameLayout
import android.widget.LinearLayout
import android.widget.TextView
import androidx.core.view.descendants
import androidx.core.view.doOnLayout
import org.junit.Test

class ComponentShot_ReadersTest {
    private fun capture(
        name: String,
        title: String,
        kind: ProjectFileType,
        body: StudioUi.(LinearLayout) -> Unit,
    ) {
        ComponentShotHelper.captureBothThemes(name, widthDp = 412, heightDp = 892) { ctx, _ ->
            with(StudioUi(ctx)) {
                column().apply {
                    setBackgroundColor(p.frame)
                    val stale = kind == ProjectFileType.DOC
                    val top = ReaderTopBarView(ctx, title, kind, {}, {}, {}, {}, {}, stale = stale)
                    addView(top, FULL, WRAP)
                    body(this)
                    doOnLayout {
                        check(top.height == dp(48) + dp(1) + if (stale) dp(36) else 0)
                        val desktop = top.descendants.single { it.contentDescription == "Open on Desktop" }
                        check(desktop.isClickable && desktop.width == dp(48))
                        val heading = top.descendants.filterIsInstance<TextView>().single { it.text == title }
                        check(heading.textDirection == View.TEXT_DIRECTION_FIRST_STRONG && heading.width > 0)
                    }
                }
            }
        }
    }

    @Test fun document() = capture("readers-doc", "Coastal journal", ProjectFileType.DOC) { root ->
        root.fill(FrameLayout(ctx).apply {
            addView(Artwork(ctx, 380, 538) {
                box(0, 0, 380, 538, p.paper)
                label("PASSAGE     /     FIELD JOURNAL", 30, 36, 9, p.accent, bold = true)
                label("03", 350, 36, 10, p.muted, right = true)
                box(30, 49, 350, 50, p.line)
                label("The morning crossing", 30, 92, 29, serif = true)
                label("North channel    ·    06:20    ·    Light easterly", 30, 116, 12, p.muted)
                sea(30, 140, 320, 166)
                label("A single sail just beyond the harbour wall.", 30, 325, 11, p.muted)
                listOf(
                    "We were out before the first ferry. The tide had",
                    "turned, leaving a narrow band of silver along the",
                    "breakwater. By the time we reached the channel,",
                    "the last of the shore lights had gone out.",
                    "",
                    "We let the wind carry us east. For half an hour",
                    "the only sound was water against the hull.",
                ).forEachIndexed { i, line -> label(line, 30, 358 + i * 20, 13, serif = true) }
                box(30, 501, 350, 502, p.line)
                label("Logbook   /   October", 30, 520, 10, p.muted)
            }.apply {
                background = surface(p.paper, 3)
                foreground = surface(0, 3, p.bezel)
                elevation = dp(3).toFloat()
                clipToOutline = true
            }, FrameLayout.LayoutParams(dp(380), dp(538), Gravity.CENTER))
        })
        root.addView(DocumentModeBarView(ctx, "pages", "3 / 12", {}, onPageJump = {}).apply {
            doOnLayout {
                check(height == dp(52) + dp(1))
                check(descendants.filterIsInstance<TextView>().single { it.isSelected }.text == "Pages")
            }
        }, FULL, WRAP)
    }

    @Test fun slides() = capture("readers-slides", "Passage", ProjectFileType.PPT) { root ->
        val titles = listOf("Passage", "The harbour", "First light", "Open water", "The crossing",
            "Low tide", "Navigation", "Landfall", "The lagoon", "At anchor", "After dusk")
        root.fill(SlideDeckChromeView(ctx, titles.size, 2, onFit = {}, onSelect = {}) { index, thumb ->
            Artwork(ctx, 384, 216) {
                val mirrored = index % 2 == 1
                val x = if (mirrored) 208 else 22
                val imageX = if (mirrored) 0 else 192
                box(0, 0, 384, 216, p.paper)
                sea(imageX, 0, 192, 216, index)
                label("PASSAGE     /     ${(index + 1).toString().padStart(2, '0')}",
                    x, 33, 9, p.accent, bold = true)
                label(titles[index], x, 103, 26, serif = true)
                label("Notes from the coast", x, 126, 12, p.muted)
                box(x, 176, x + 24, 178, p.accent)
                label("OCTOBER", x, 194, 8, p.muted, bold = true)
            }.apply { if (!thumb) tag = "full-slide-$index" }
        }.apply {
            doOnLayout {
                val slide = checkNotNull(findViewWithTag<View>("full-slide-2"))
                check(kotlin.math.abs(slide.height - slide.width * 9f / 16) <= 1)
                check(descendants.any { it.isSelected && it.contentDescription == "Slide 3" })
            }
        })
    }

    @Test fun sheet() = capture("readers-sheet", "Quarterly revenue", ProjectFileType.SHEET) { root ->
        root.addView(WorkbookHeaderBarView(ctx).apply {
            showFormula("B4", "=SUM(B2:B3)")
            doOnLayout {
                check(height == dp(44) + dp(1))
                check(descendants.filterIsInstance<TextView>().single { it.isTextSelectable }.text.toString() == "=SUM(B2:B3)")
            }
        }, FULL, WRAP)
        root.fill(Artwork(ctx, 412, 749) {
            val rows = listOf(
                listOf("Bookings", "October", "November", "December"),
                listOf("Day sails", "8,640", "9,450", "10,200"),
                listOf("Charters", "4,200", "5,100", "6,400"),
                listOf("Revenue", "12,840", "14,550", "16,600"),
                emptyList(),
                listOf("Costs", "October", "November", "December"),
                listOf("Fuel", "860", "950", "1,100"),
                listOf("Crew", "2,700", "3,100", "3,200"),
                listOf("Provisions", "540", "650", "800"),
                listOf("Mooring", "300", "300", "300"),
                listOf("Total costs", "4,400", "5,000", "5,400"),
                emptyList(),
                listOf("Net revenue", "8,440", "9,550", "11,200"),
            )
            val edges = listOf(0, 36, 148, 236, 324, 412)
            box(0, 0, 412, 749, p.paper)
            box(0, 0, 412, 29, p.surface)
            box(0, 0, 36, 749, p.surface)
            box(148, 0, 236, 29, p.tint)
            box(0, 125, 36, 157, p.tint)
            for (col in 0..3) {
                label(('A' + col).toString(), (edges[col + 1] + edges[col + 2]) / 2 - 4,
                    19, 11, if (col == 1) p.accent else p.muted, bold = true)
            }
            for (i in 0..22) {
                val y = 29 + i * 32
                val header = i == 0 || i == 5
                val total = i == 3 || i == 10 || i == 12
                if (header) box(36, y, 412, y + 32, p.chrome)
                if (i == 12) box(36, y, 412, y + 32, p.accentTint)
                label((i + 1).toString(), 24, y + 20, 11, if (i == 3) p.accent else p.muted, right = true)
                rows.getOrNull(i)?.forEachIndexed { col, value ->
                    val x = if (col == 0) 46 else edges[col + 2] - 10
                    label(value, x, y + 21, if (header) 11 else 13, if (header) p.muted else p.ink,
                        bold = total || header, right = col > 0)
                }
                box(0, y, 412, y + 1, p.line)
            }
            for (x in edges.drop(1)) box(x, 0, x + 1, 749, p.line)
            box(148, 125, 236, 157, p.accentTint)
            paint.style = Paint.Style.STROKE
            paint.strokeWidth = 2f
            box(148, 125, 236, 157, p.accent)
            paint.style = Paint.Style.FILL
            box(233, 154, 239, 160, p.accent)
        })
        root.addView(WorkbookSheetTabsView(ctx, listOf("Revenue", "Q4 Forecast", "Summary"),
            0, onSelect = {}, onSheetList = {}).apply {
            doOnLayout {
                check(height == dp(48) + dp(1))
                check(descendants.filterIsInstance<TextView>().single { it.isSelected }.text == "Revenue")
            }
        }, FULL, WRAP)
    }

    @Test fun canvas() = capture("readers-canvas", "Voyage board", ProjectFileType.CANVAS) { root ->
        root.fill(FrameLayout(ctx).apply {
            addView(Artwork(ctx, 412, 843) {
                box(0, 0, 412, 843, p.chrome)
                paint.color = p.fieldLine
                for (x in 6..412 step 20) for (y in 6..843 step 20) canvas.drawCircle(x.toFloat(), y.toFloat(), 1f, paint)
                label("Passage", 32, 91, 30, serif = true)
                label("October   /   Storyboard", 33, 116, 13, p.muted)
                paint.style = Paint.Style.STROKE
                paint.strokeWidth = 2f
                paint.color = p.quiet
                canvas.drawPath(Path().apply {
                    moveTo(168f, 241f)
                    cubicTo(314f, 241f, 310f, 252f, 310f, 326f)
                    moveTo(105f, 405f)
                    cubicTo(105f, 575f, 290f, 454f, 290f, 579f)
                }, paint)
                paint.style = Paint.Style.FILL
                card(32, 167, 180, 142, if (p.dark) 0xff504129 else 0xffffe9b2)
                label("Opening scene", 48, 198, 15, bold = true)
                label("Follow the first boat", 48, 228, 13)
                label("leaving the harbour", 48, 248, 13)
                label("at sunrise.", 48, 268, 13)
                card(146, 333, 235, 188)
                sea(155, 342, 217, 130)
                label("First light", 162, 501, 15, bold = true)
                label("03 / 11", 363, 501, 12, p.muted, right = true)
                card(40, 381, 126, 71)
                label("06:20", 54, 412, 18, bold = true)
                label("Departure", 54, 434, 12, p.muted)
                card(174, 578, 184, 133, if (p.dark) 0xff224641 else 0xffc9f0e5)
                label("Sound notes", 190, 608, 15, bold = true)
                label("Water on the hull", 190, 637, 13)
                label("Wind in the rigging", 190, 657, 13)
                label("Distant ferry horn", 190, 677, 13)
            }, FULL, FULL)
            addView(CanvasPillToolbarView(ctx, {}, {}, {}, {}, {}, onAddNote = {}).apply {
                doOnLayout {
                    check(height == dp(48))
                    check(getChildAt(0).width <= width)
                }
            }, FrameLayout.LayoutParams(WRAP, WRAP, Gravity.BOTTOM or Gravity.CENTER_HORIZONTAL).apply {
                bottomMargin = dp(20)
            })
        })
    }

    // The same vector page is painted at full size and in the thumbnail strip.
    private class Artwork(
        context: Context,
        private val w: Int,
        private val h: Int,
        private val paintScene: Scene.() -> Unit,
    ) : View(context) {
        override fun onDraw(canvas: Canvas) {
            canvas.save()
            canvas.scale(width.toFloat() / w, height.toFloat() / h)
            Scene(canvas, Palette.of(context)).paintScene()
            canvas.restore()
        }
    }

    private class Scene(val canvas: Canvas, val p: Palette) {
        val paint = Paint(Paint.ANTI_ALIAS_FLAG)

        fun box(l: Int, t: Int, r: Int, b: Int, color: Int) {
            paint.color = color
            canvas.drawRect(l.toFloat(), t.toFloat(), r.toFloat(), b.toFloat(), paint)
        }

        fun label(
            text: String, x: Int, y: Int, size: Int, color: Int = p.ink,
            serif: Boolean = false, bold: Boolean = false, right: Boolean = false,
        ) {
            paint.typeface = Typeface.create(if (serif) Typeface.SERIF else Typeface.DEFAULT,
                if (bold) 600 else 400, false)
            paint.color = color
            paint.textSize = size.toFloat()
            paint.textAlign = if (right) Paint.Align.RIGHT else Paint.Align.LEFT
            paint.fontFeatureSettings = "tnum"
            canvas.drawText(text, x.toFloat(), y.toFloat(), paint)
        }

        fun card(x: Int, y: Int, w: Int, h: Int, color: Long = p.paper.toLong()) {
            paint.color = color.toInt()
            paint.setShadowLayer(8f, 0f, 3f, 0x20000000)
            canvas.drawRoundRect(x.toFloat(), y.toFloat(), (x + w).toFloat(), (y + h).toFloat(), 9f, 9f, paint)
            paint.clearShadowLayer()
        }

        fun sea(x: Int, y: Int, w: Int, h: Int, variation: Int = 2) = with(canvas) {
            save()
            translate(x.toFloat(), y.toFloat())
            clipRect(0, 0, w, h)
            val dusk = variation % 3 == 0
            val horizon = h * .55f
            val sun = w * (.28f + (variation % 4) * .1f)
            paint.shader = LinearGradient(0f, 0f, 0f, horizon,
                (if (dusk) 0xff575386 else 0xff77bfc7).toInt(), 0xffffd39f.toInt(), Shader.TileMode.CLAMP)
            drawRect(0f, 0f, w.toFloat(), horizon, paint)
            paint.shader = null
            paint.color = 0xfffff3ca.toInt()
            drawCircle(sun, horizon * .66f, h * .116f, paint)
            paint.color = 0xff447780.toInt()
            drawPath(Path().apply {
                moveTo(0f, horizon)
                lineTo(0f, h * .38f)
                cubicTo(w * .14f, h * .29f, w * .18f, horizon, w * .48f, horizon)
                moveTo(w * .62f, horizon)
                lineTo(w.toFloat(), h * .41f)
                lineTo(w.toFloat(), horizon)
            }, paint)
            paint.shader = LinearGradient(0f, horizon, 0f, h.toFloat(),
                0xff49999d.toInt(), 0xff103d54.toInt(), Shader.TileMode.CLAMP)
            drawRect(0f, horizon, w.toFloat(), h.toFloat(), paint)
            paint.shader = null
            for (i in 0..38) {
                val cx = (i * 37 % w).toFloat()
                val cy = horizon + (i * 19 % (h * .45f))
                paint.color = 0x447ae3dd
                drawRect(cx, cy, cx + w * .14f, cy + 1f, paint)
            }
            for (i in 0..10) {
                val cx = sun - 10 + (i * 7 % 13)
                val cy = horizon + 2f + i * 3
                paint.color = 0x99ffda9d.toInt()
                drawRect(cx, cy, cx + 16 - i, cy + 1.4f, paint)
            }
            translate(w * .68f, h * .72f)
            paint.color = 0xfffff8e7.toInt()
            drawPath(Path().apply {
                moveTo(0f, 0f)
                lineTo(0f, -h * .29f)
                lineTo(-h * .13f, 0f)
                moveTo(3f, 0f)
                lineTo(3f, -h * .21f)
                lineTo(h * .1f, 0f)
            }, paint)
            paint.color = 0xff102d42.toInt()
            drawPath(Path().apply {
                moveTo(-h * .16f, 2f)
                lineTo(h * .14f, 2f)
                lineTo(h * .10f, 8f)
                lineTo(-h * .12f, 8f)
            }, paint)
            restore()
        }
    }
}
