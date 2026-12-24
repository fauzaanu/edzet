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
import android.widget.TextView
import androidx.core.view.descendants
import org.junit.Test

class ComponentShot_BrowserTest {
    @Test fun live() {
        ComponentShotHelper.captureBothThemes("browser-live") { ctx, _ ->
            val state = BrowserChromeState(
                expanded = true, title = "A river through mist", host = "fieldnotes.example",
                canBack = true, canForward = false, mobileFit = true, keyboardOpen = true,
            )
            page(ctx, state)
        }
    }

    @Test fun collapsed() {
        ComponentShotHelper.captureBothThemes("browser-collapsed") { ctx, _ ->
            page(ctx, BrowserChromeState(status = BrowserLiveStatus.Live))
        }
    }

    @Test fun unavailable() {
        ComponentShotHelper.captureBothThemes("browser-unavailable") { ctx, _ ->
            val ui = StudioUi(ctx)
            FrameLayout(ctx).apply {
                setBackgroundColor(ui.p.frame)
                val card = BrowserOverlayCard(ctx, "no_page", onRetry = {}, onTrail = {})
                addView(card, FrameLayout.LayoutParams(FULL, WRAP, Gravity.CENTER).apply {
                    leftMargin = ui.dp(20)
                    rightMargin = ui.dp(20)
                })
                card.addOnLayoutChangeListener { _, _, _, _, _, _, _, _, _ ->
                    for (name in listOf("Try again", "Browser Trail")) {
                        val button = card.descendants.filterIsInstance<TextView>().single { it.text == name }
                        check(button.isClickable && button.height >= ui.dp(44))
                    }
                }
            }
        }
    }

    private fun page(ctx: Context, state: BrowserChromeState): View = with(StudioUi(ctx)) {
        FrameLayout(ctx).apply {
            setBackgroundColor(p.paper)
            addView(column().apply {
                addView(RiverLandscape(ctx, p.dark), FULL, dp(342))
                addView(column().apply {
                    inset(26, 28)
                    label("FIELD NOTES    /    WATERWAYS", TypeScale.LabelLarge, p.accent).apply {
                        letterSpacing = .12f
                    }
                    space(12)
                    label("A river through mist").apply {
                        typeface = Typeface.SERIF
                        textSize = 35f
                        letterSpacing = -.03f
                    }
                    space(10)
                    label("By Mira Shaw     /     6 min read", TypeScale.BodyMedium, p.muted)
                    space(24)
                    addView(View(ctx).apply { setBackgroundColor(p.line) }, FULL, dp(1))
                    space(20)
                    for (paragraph in listOf(
                        "Before the first ferry, the valley is quiet. A line of silver bends around the foot of the hills, then disappears into the reeds.",
                        "From the bank, the water looks still. Only the leaves drifting past the old landing give away the speed of the current.",
                    )) {
                        label(paragraph).apply {
                            typeface = Typeface.SERIF
                            textSize = 17f
                            setLineSpacing(0f, 1.28f)
                        }
                        space(16)
                    }
                }, FULL, WRAP)
            }, FULL, FULL)

            val chrome = BrowserChromeView(ctx, onAction = {}, onInput = {})
            chrome.render(state)
            addView(chrome, FULL, FULL)
            chrome.addOnLayoutChangeListener { _, _, _, _, _, _, _, _, _ ->
                fun control(name: String) = chrome.descendants.single { it.contentDescription == name }
                if (state.expanded) {
                    check(control("Back").isEnabled && !control("Forward").isEnabled)
                    check(control("Mobile Fit").isSelected && control("Keyboard").isSelected)
                    check(chrome.input.bottom == chrome.height - dp(12))
                    val bar = chrome.descendants.filterIsInstance<BrowserControlBar>().single()
                    check(bar.bottom < chrome.input.top)
                    val actions = bar.descendants.filter { it.isClickable }.toList()
                    check(actions.size == 10 && actions.all { it.width >= dp(44) && it.height >= dp(44) })
                    for (key in listOf("Enter", "Backspace", "Tab", "Escape")) {
                        check(control(key).height >= dp(44))
                    }
                } else {
                    check(control("Browser controls · Live").height >= dp(44))
                    check(chrome.input.visibility == View.GONE)
                }
            }
        }
    }

    // Draw directly at the target density so small details stay sharp under the glass.
    private class RiverLandscape(context: Context, private val night: Boolean) : View(context) {
        override fun onDraw(canvas: Canvas) {
            canvas.scale(width / 412f, height / 342f)
            val paint = Paint(Paint.ANTI_ALIAS_FLAG)
            fun tone(day: Int, dusk: Int) = (if (night) dusk else day) or 0xff000000.toInt()
            paint.shader = LinearGradient(0f, 0f, 0f, 244f,
                tone(0x91bdc9, 0x152639), tone(0xffdeb1, 0x866d79), Shader.TileMode.CLAMP)
            canvas.drawRect(0f, 0f, 412f, 342f, paint)
            paint.shader = null
            paint.color = tone(0xfff4d8, 0xfbe5cb)
            canvas.drawCircle(278f, 172f, 36f, paint)
            fun layer(color: Int, start: Float, path: Path.() -> Unit) {
                paint.color = color
                canvas.drawPath(Path().apply {
                    moveTo(0f, start)
                    path()
                    lineTo(412f, 342f)
                    lineTo(0f, 342f)
                    close()
                }, paint)
            }
            layer(tone(0x93aca9, 0x4d556c), 148f) {
                cubicTo(97f, 128f, 138f, 223f, 231f, 203f)
                cubicTo(310f, 182f, 343f, 144f, 412f, 157f)
            }
            layer(tone(0x557f80, 0x2c4259), 200f) {
                cubicTo(94f, 144f, 147f, 237f, 240f, 223f)
                cubicTo(322f, 211f, 352f, 167f, 412f, 186f)
            }
            layer(tone(0x25585a, 0x172f41), 215f) {
                cubicTo(115f, 198f, 156f, 264f, 263f, 242f)
                cubicTo(336f, 231f, 350f, 211f, 412f, 212f)
            }
            layer(tone(0x103b3c, 0x0e1f2a), 241f) {
                cubicTo(152f, 232f, 202f, 311f, 412f, 238f)
            }
            paint.color = tone(0xf5dcae, 0xbba7aa)
            canvas.drawPath(Path().apply {
                moveTo(232f, 246f)
                cubicTo(359f, 252f, 97f, 270f, 254f, 287f)
                cubicTo(385f, 302f, 256f, 320f, 201f, 342f)
                lineTo(63f, 342f)
                cubicTo(212f, 303f, 371f, 312f, 218f, 291f)
                cubicTo(78f, 267f, 339f, 255f, 232f, 246f)
            }, paint)
        }
    }
}
