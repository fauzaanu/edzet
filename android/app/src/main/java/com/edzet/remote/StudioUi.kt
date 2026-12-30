package com.edzet.remote

import android.animation.ValueAnimator
import android.content.Context
import android.content.res.ColorStateList
import android.graphics.Color
import android.graphics.Typeface
import android.graphics.drawable.Drawable
import android.graphics.drawable.GradientDrawable
import android.graphics.drawable.InsetDrawable
import android.graphics.drawable.LayerDrawable
import android.graphics.drawable.RippleDrawable
import android.graphics.drawable.StateListDrawable
import android.text.TextUtils
import android.view.Gravity
import android.view.HapticFeedbackConstants
import android.view.View
import android.view.ViewGroup
import android.widget.Button
import android.widget.EditText
import android.widget.FrameLayout
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.ProgressBar
import android.widget.ScrollView
import android.widget.TextView
import androidx.appcompat.app.AlertDialog
import androidx.appcompat.widget.Toolbar
import androidx.core.graphics.ColorUtils

internal const val FULL = ViewGroup.LayoutParams.MATCH_PARENT
internal const val WRAP = ViewGroup.LayoutParams.WRAP_CONTENT
internal const val UI_ROW_GAP = 4
internal const val UI_ROW_GAP_COMPACT = 2

internal fun studioDialog(context: Context): AlertDialog.Builder = AlertDialog.Builder(context)

internal enum class ButtonKind { Primary, Secondary, Quiet }

private fun enabledColors(normal: Int, disabled: Int, selected: Int = normal) = ColorStateList(
    arrayOf(intArrayOf(-android.R.attr.state_enabled), intArrayOf(android.R.attr.state_selected), intArrayOf()),
    intArrayOf(disabled, selected, normal)
)

internal open class StudioButton(context: Context, kind: ButtonKind) : Button(context, null, 0) {
    init {
        val ui = StudioUi(context)
        with(ui) {
            val primary = kind == ButtonKind.Primary
            val foregroundColor = if (primary) p.onAccent else p.ink
            setTextColor(enabledColors(foregroundColor, p.quiet, if (primary) foregroundColor else p.accent))
            typeface = Typeface.create(Typeface.DEFAULT, 500, false)
            textSize = EdzetUi.FS_CONTROL
            isAllCaps = false
            gravity = Gravity.CENTER
            minHeight = dp(48)
            minWidth = dp(48)
            // Leave the entire touch target active outside the visible 36/32dp control.
            val gap = dp((48 - if (primary) EdzetUi.H_PRIMARY else EdzetUi.H_CONTROL) / 2)
            fun inset(drawable: Drawable) = InsetDrawable(drawable, 0, gap, 0, gap)
            val solid = p.accentSolid
            background = inset(StateListDrawable().apply {
                val base = if (kind == ButtonKind.Quiet) Color.TRANSPARENT else p.container
                addState(intArrayOf(-android.R.attr.state_enabled), surface(base, EdzetUi.UI_RADIUS))
                if (!primary) addState(intArrayOf(android.R.attr.state_selected), surface(p.tint, EdzetUi.UI_RADIUS))
                fun interactive(pressed: Boolean) = when (kind) {
                    ButtonKind.Primary -> ColorUtils.blendARGB(solid, Color.BLACK, if (pressed) .18f else .10f)
                    ButtonKind.Secondary -> ColorUtils.blendARGB(base, p.ink, if (pressed) .11f else .07f)
                    ButtonKind.Quiet -> if (pressed) p.pressed else p.hover
                }
                addState(intArrayOf(android.R.attr.state_pressed), surface(interactive(true), EdzetUi.UI_RADIUS))
                addState(intArrayOf(android.R.attr.state_hovered), surface(interactive(false), EdzetUi.UI_RADIUS))
                addState(intArrayOf(), surface(if (primary) solid else base, EdzetUi.UI_RADIUS))
            })
            setPadding(dp(if (primary) 16 else 12), gap, dp(if (primary) 16 else 12), gap)
            foreground = inset(StateListDrawable().apply {
                addState(intArrayOf(android.R.attr.state_enabled, android.R.attr.state_focused),
                    surface(p.tint, EdzetUi.UI_RADIUS))
            })
        }
    }

    // TextView pins a compound icon to the edge when a button expands. Keep
    // the icon next to the centered label without shrinking the hit area.
    override fun onLayout(changed: Boolean, left: Int, top: Int, right: Int, bottom: Int) {
        super.onLayout(changed, left, top, right, bottom)
        val icon = compoundDrawables[0] ?: return
        val offset = if (gravity and Gravity.HORIZONTAL_GRAVITY_MASK == Gravity.CENTER_HORIZONTAL && lineCount == 1)
            layout.getLineLeft(0).toInt().coerceAtLeast(0) else 0
        icon.setBounds(offset, 0, offset + icon.bounds.width(), icon.bounds.height())
    }
}

internal open class StudioUi(val ctx: Context) {
    val p = Palette.of(ctx)
    fun dp(n: Int) = (ctx.resources.displayMetrics.density * n + .5f).toInt()
    fun column() = LinearLayout(ctx).apply { orientation = LinearLayout.VERTICAL }
    fun row() = LinearLayout(ctx).apply { gravity = Gravity.CENTER_VERTICAL; isBaselineAligned = false }
    fun LinearLayout.space(height: Int) = addView(View(ctx), FULL, dp(height))
    fun LinearLayout.rowParams(gap: Int = UI_ROW_GAP_COMPACT) =
        LinearLayout.LayoutParams(FULL, WRAP).apply {
            if (childCount > 0) topMargin = dp(gap)
        }
    fun LinearLayout.fill(child: View) = addView(child, LinearLayout.LayoutParams(
        if (orientation == LinearLayout.VERTICAL) FULL else 0,
        if (orientation == LinearLayout.VERTICAL) 0 else WRAP, 1f))
    fun LinearLayout.inset(x: Int, top: Int = 0, bottom: Int = 0) =
        setPadding(dp(x), dp(top), dp(x), dp(bottom))

    fun surface(fill: Int, radius: Int, border: Int = 0) = GradientDrawable().apply {
        setColor(fill)
        cornerRadius = dp(radius).toFloat()
        if (border != 0) setStroke(dp(1), border)
    }

    fun feedback(): Drawable {
        val state = StateListDrawable().apply {
            addState(intArrayOf(-android.R.attr.state_enabled), surface(Color.TRANSPARENT, EdzetUi.UI_RADIUS))
            addState(intArrayOf(android.R.attr.state_focused), surface(p.tint, EdzetUi.UI_RADIUS))
            addState(intArrayOf(android.R.attr.state_hovered), surface(p.hover, EdzetUi.UI_RADIUS))
        }
        return RippleDrawable(ColorStateList.valueOf(p.pressed), state, surface(Color.WHITE, EdzetUi.UI_RADIUS))
    }

    fun tapHaptic(view: View) {
        view.performHapticFeedback(HapticFeedbackConstants.CLOCK_TICK)
    }

    fun skeletonBlock(heightDp: Int, radiusDp: Int = 8, widthFraction: Float = 1f): View {
        val tint = ColorUtils.setAlphaComponent(p.ink, if (p.dark) 22 else 15)
        return View(ctx).apply {
            background = surface(tint, radiusDp)
            layoutParams = LinearLayout.LayoutParams(
                if (widthFraction >= 0.99f) FULL else (ctx.resources.displayMetrics.widthPixels * widthFraction).toInt().coerceAtLeast(dp(64)),
                dp(heightDp),
            )
        }
    }

    fun skeletonDocument(stage: String = "Loading preview…"): LinearLayout = column().apply {
        inset(20, 22, 20)
        addView(skeletonBlock(20, 6, 0.56f))
        space(14)
        addView(skeletonBlock(12, 6, 0.92f))
        space(8)
        addView(skeletonBlock(12, 6, 0.84f))
        space(8)
        addView(skeletonBlock(12, 6, 0.72f))
        space(18)
        addView(skeletonBlock(120, 12, 1f))
        space(16)
        addView(skeletonBlock(12, 6, 0.88f))
        space(8)
        addView(skeletonBlock(12, 6, 0.64f))
        if (stage.isNotBlank()) {
            space(20)
            addView(text(stage, TypeScale.BodySmall, p.muted).apply {
                gravity = Gravity.CENTER
                textAlignment = View.TEXT_ALIGNMENT_CENTER
                accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
                tag = "skeleton_stage"
            }, FULL, WRAP)
        }
    }

    fun skeletonCanvas(stage: String = "Loading canvas…"): LinearLayout = column().apply {
        inset(18, 22, 18)
        addView(row().apply {
            addView(skeletonBlock(96, 12, 0.44f), LinearLayout.LayoutParams(0, dp(96), 1f))
            addView(View(ctx), dp(12), 1)
            addView(skeletonBlock(96, 12, 0.44f), LinearLayout.LayoutParams(0, dp(96), 1f))
        }, FULL, WRAP)
        space(14)
        addView(skeletonBlock(136, 14, 1f))
        space(14)
        addView(row().apply {
            addView(skeletonBlock(82, 12, 0.35f), LinearLayout.LayoutParams(0, dp(82), 1f))
            addView(View(ctx), dp(12), 1)
            addView(skeletonBlock(82, 12, 0.55f), LinearLayout.LayoutParams(0, dp(82), 1.4f))
        }, FULL, WRAP)
        if (stage.isNotBlank()) {
            space(20)
            addView(text(stage, TypeScale.BodySmall, p.muted).apply {
                gravity = Gravity.CENTER
                textAlignment = View.TEXT_ALIGNMENT_CENTER
                accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
                tag = "skeleton_stage"
            }, FULL, WRAP)
        }
    }

    fun skeletonChatList(stage: String = "Loading messages…"): LinearLayout = column().apply {
        inset(4, 10, 10)
        for (i in 0 until 3) {
            if (i > 0) space(16)
            addView(row().apply {
                gravity = if (i % 2 == 0) Gravity.END else Gravity.START
                addView(skeletonBlock(if (i % 2 == 0) 38 else 56, 12, if (i % 2 == 0) 0.52f else 0.78f))
            }, FULL, WRAP)
        }
        if (stage.isNotBlank()) {
            space(16)
            addView(text(stage, TypeScale.BodySmall, p.muted).apply {
                gravity = Gravity.CENTER
                textAlignment = View.TEXT_ALIGNMENT_CENTER
                accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
            }, FULL, WRAP)
        }
    }

    fun text(value: String, style: TypeScale = TypeScale.BodyMedium,
             color: Int = p.ink, lines: Int = Int.MAX_VALUE) = TextView(ctx).apply {
        textSize = style.size
        typeface = Typeface.create(Typeface.DEFAULT, style.weight, false)
        setLineSpacing(0f, 1.13f)
        text = value
        setTextColor(color)
        userText()
        if (lines != Int.MAX_VALUE) {
            maxLines = lines
            ellipsize = TextUtils.TruncateAt.END
        }
    }

    fun LinearLayout.label(value: String, style: TypeScale = TypeScale.BodyMedium,
                           color: Int = p.ink, lines: Int = Int.MAX_VALUE) =
        text(value, style, color, lines).also { addView(it, FULL, WRAP) }

    fun icon(id: Int, color: Int, size: Int = 24, fill: Int? = null, pad: Int = 0) =
        ImageView(ctx).apply {
            setImageResource(id)
            imageTintList = ColorStateList.valueOf(color)
            if (fill != null) background = surface(fill, 10)
            setPadding(dp(pad), dp(pad), dp(pad), dp(pad))
            layoutParams = LinearLayout.LayoutParams(dp(size), dp(size))
        }

    fun button(name: String, symbol: Int, style: ButtonKind = ButtonKind.Primary, click: () -> Unit) =
        StudioButton(ctx, style).apply {
            text = name
            if (symbol != 0) {
                val image = ctx.getDrawable(symbol)!!.mutate()
                image.setTintList(enabledColors(currentTextColor, ColorUtils.setAlphaComponent(p.quiet, 204),
                    if (style == ButtonKind.Primary) currentTextColor else p.accent))
                image.setBounds(0, 0, dp(16), dp(16))
                setCompoundDrawables(image, null, null, null)
                compoundDrawablePadding = dp(6)
            }
            setOnClickListener { if (isAttachedToWindow) click() }
        }

    fun toolbar(title: String, back: (() -> Unit)? = null) = Toolbar(ctx).apply {
        setTitle(title)
        setTitleTextAppearance(ctx, R.style.BarTitle)
        setSubtitleTextAppearance(ctx, R.style.BarSubtitle)
        // Toolbar defaults to a horizontally scrolling single-line TextView.
        // Anchor a truncated RTL title to its first strong character instead.
        for (i in 0 until childCount) (getChildAt(i) as? TextView)?.apply {
            setHorizontallyScrolling(false)
            maxLines = 1
            ellipsize = TextUtils.TruncateAt.END
            userText()
            textAlignment = View.TEXT_ALIGNMENT_TEXT_START
        }
        setTitleTextColor(p.ink)
        setSubtitleTextColor(p.muted)
        layoutDirection = View.LAYOUT_DIRECTION_LTR
        background = LayerDrawable(arrayOf(surface(p.canvas, 0), surface(p.line, 0))).apply {
            setLayerHeight(1, dp(1))
            setLayerGravity(1, Gravity.BOTTOM or Gravity.FILL_HORIZONTAL)
        }
        if (back == null) {
            logo = InsetDrawable(ctx.getDrawable(R.drawable.edzet), 0, 0, dp(8), 0)
            setContentInsetsAbsolute(dp(16), dp(8))
        } else {
            navigationIcon = toolbarIcon(R.drawable.ic_back)
            contentInsetStartWithNavigation = dp(48)
            navigationContentDescription = "Back"
            setNavigationOnClickListener { if (isAttachedToWindow) back() }
        }
        minimumHeight = dp(48)
    }

    private fun toolbarIcon(id: Int) = LayerDrawable(arrayOf(ctx.getDrawable(id)!!.mutate().apply {
        setTintList(enabledColors(p.muted, p.quiet))
    })).apply { setLayerSize(0, dp(16), dp(16)) }

    fun Toolbar.action(id: Int, description: String, click: () -> Unit) {
        val item = menu.add(description)
        item.icon = toolbarIcon(id)
        item.contentDescription = description
        item.setShowAsAction(android.view.MenuItem.SHOW_AS_ACTION_ALWAYS)
        item.setOnMenuItemClickListener { if (isAttachedToWindow) click(); true }
    }

    /** Unframed editor for composite search rows and custom multiline surfaces. */
    fun studioInput(
        placeholder: String,
        size: Float = EdzetUi.FS_CONTROL,
        singleLine: Boolean = false,
        hintColor: Int = p.quiet,
    ): EditText = EditText(ctx).apply {
        hint = placeholder
        textSize = size
        if (singleLine) setSingleLine()
        background = null
        minHeight = dp(48)
        setPadding(0, 0, 0, 0)
        setTextColor(enabledColors(p.ink, p.quiet))
        setHintTextColor(enabledColors(hintColor, ColorUtils.setAlphaComponent(p.quiet, 179)))
        userText()
        importantForAutofill = View.IMPORTANT_FOR_AUTOFILL_NO
        imeOptions = android.view.inputmethod.EditorInfo.IME_FLAG_NO_PERSONALIZED_LEARNING or
            android.view.inputmethod.EditorInfo.IME_FLAG_NO_EXTRACT_UI
    }

    fun field(placeholder: String) = studioInput(placeholder).apply {
        val gap = dp((48 - EdzetUi.H_CONTROL) / 2)
        background = InsetDrawable(StateListDrawable().apply {
            addState(intArrayOf(-android.R.attr.state_enabled), surface(p.container, EdzetUi.UI_RADIUS))
            addState(intArrayOf(android.R.attr.state_focused), surface(p.tint, EdzetUi.UI_RADIUS))
            addState(intArrayOf(android.R.attr.state_hovered), surface(p.container, EdzetUi.UI_RADIUS, p.fieldLine))
            addState(intArrayOf(), surface(p.container, EdzetUi.UI_RADIUS))
        }, 0, gap, 0, gap)
        setPadding(dp(10), dp(13), dp(10), dp(13))
    }

    fun fieldPanel(field: EditText) = column().apply {
        inset(22, 12, 6)
        addView(field, FULL, WRAP)
    }

    fun card(content: View) = FrameLayout(ctx).apply {
        background = surface(p.elevated, EdzetUi.RADIUS_CARD, p.line)
        addView(content)
    }

    fun LinearLayout.scroll(padding: Int = 18): LinearLayout {
        val body = column().apply { inset(padding, 8, 16) }
        fill(ScrollView(ctx).apply { addView(body) })
        return body
    }

    fun LinearLayout.progress() {
        if (ValueAnimator.areAnimatorsEnabled()) {
            addView(ProgressBar(ctx, null, android.R.attr.progressBarStyleHorizontal).apply {
                isIndeterminate = true
                indeterminateTintList = ColorStateList.valueOf(p.accent)
            }, FULL, dp(3))
        }
    }
}
