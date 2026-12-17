package com.edzet.remote

import android.animation.ValueAnimator
import android.content.Context
import android.content.res.ColorStateList
import android.graphics.Color
import android.graphics.Typeface
import android.graphics.drawable.GradientDrawable
import android.graphics.drawable.InsetDrawable
import android.graphics.drawable.StateListDrawable
import android.text.TextUtils
import android.view.Gravity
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
import androidx.appcompat.widget.Toolbar

internal const val FULL = ViewGroup.LayoutParams.MATCH_PARENT
internal const val WRAP = ViewGroup.LayoutParams.WRAP_CONTENT

internal enum class TypeScale(val size: Float, val weight: Int = 400) {
    BodySmall(12f), BodyMedium(14f), BodyLarge(15f), LabelLarge(12f, 550),
    TitleMedium(14f, 550), TitleLarge(17f, 600), HeadlineSmall(18f, 600),
    HeadlineMedium(21f, 600), HeadlineLarge(24f, 650)
}

internal enum class ButtonKind { Primary, Secondary, Quiet }

internal open class StudioButton(context: Context, kind: ButtonKind) : Button(context, null, 0) {
    init {
        val ui = StudioUi(context)
        with(ui) {
            val primary = kind == ButtonKind.Primary
            val foregroundColor = if (primary) ctx.getColor(R.color.on_accent) else p.ink
            setTextColor(foregroundColor)
            typeface = Typeface.create(Typeface.DEFAULT, 550, false)
            textSize = 14f
            isAllCaps = false
            gravity = Gravity.CENTER
            minHeight = dp(48)
            minWidth = dp(48)
            background = InsetDrawable(surface(when (kind) {
                ButtonKind.Primary -> ctx.getColor(R.color.solid)
                ButtonKind.Secondary -> p.elevated
                ButtonKind.Quiet -> Color.TRANSPARENT
            }, 9, if (kind == ButtonKind.Secondary) p.line else 0), 0, dp(4), 0, dp(4))
            setPadding(dp(12), 0, dp(12), 0)
            foreground = feedback()
        }
    }

    override fun setEnabled(enabled: Boolean) {
        super.setEnabled(enabled)
        alpha = if (enabled) 1f else .54f
    }
}

internal open class StudioUi(val ctx: Context) {
    val p = Palette(ctx)
    fun dp(n: Int) = (ctx.resources.displayMetrics.density * n + .5f).toInt()
    fun column() = LinearLayout(ctx).apply { orientation = LinearLayout.VERTICAL }
    fun row() = LinearLayout(ctx).apply { gravity = Gravity.CENTER_VERTICAL; isBaselineAligned = false }
    fun LinearLayout.space(height: Int) = addView(View(ctx), FULL, dp(height))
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

    fun feedback() = StateListDrawable().apply {
        addState(intArrayOf(android.R.attr.state_pressed), surface(if (p.dark) 0x24ffffff else 0x20101828, 9))
        addState(intArrayOf(android.R.attr.state_focused), surface(Color.TRANSPARENT, 9, p.accent))
    }

    fun text(value: String, style: TypeScale = TypeScale.BodyMedium,
             color: Int = p.ink, lines: Int = Int.MAX_VALUE) = TextView(ctx).apply {
        textSize = style.size
        typeface = Typeface.create(Typeface.DEFAULT, style.weight, false)
        setLineSpacing(0f, 1.13f)
        text = value
        setTextColor(color)
        textDirection = View.TEXT_DIRECTION_FIRST_STRONG
        textAlignment = View.TEXT_ALIGNMENT_TEXT_START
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
                image.setTint(currentTextColor)
                image.setBounds(0, 0, dp(18), dp(18))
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
            textDirection = View.TEXT_DIRECTION_FIRST_STRONG
            textAlignment = View.TEXT_ALIGNMENT_TEXT_START
        }
        setTitleTextColor(p.ink)
        setSubtitleTextColor(p.muted)
        setBackgroundColor(p.canvas)
        if (back == null) {
            logo = InsetDrawable(ctx.getDrawable(R.drawable.edzet), 0, 0, dp(8), 0)
            setContentInsetsAbsolute(dp(14), dp(8))
        } else {
            navigationIcon = ctx.getDrawable(R.drawable.ic_back)!!.mutate().apply { setTint(p.ink) }
            navigationContentDescription = "Back"
            setNavigationOnClickListener { if (isAttachedToWindow) back() }
        }
        minimumHeight = dp(48)
    }

    fun Toolbar.action(id: Int, description: String, click: () -> Unit) {
        val item = menu.add(description)
        item.setIcon(id)
        item.icon?.mutate()?.setTint(p.ink)
        item.contentDescription = description
        item.setShowAsAction(android.view.MenuItem.SHOW_AS_ACTION_ALWAYS)
        item.setOnMenuItemClickListener { if (isAttachedToWindow) click(); true }
    }

    fun field(placeholder: String) = EditText(ctx).apply {
        hint = placeholder
        textSize = 14f
        background = surface(p.container, 8, p.line)
        minHeight = dp(48)
        setPadding(dp(10), dp(6), dp(10), dp(6))
        setTextColor(p.ink)
        setHintTextColor(p.muted)
        textDirection = View.TEXT_DIRECTION_FIRST_STRONG
        isSaveEnabled = false
        importantForAutofill = View.IMPORTANT_FOR_AUTOFILL_NO
        imeOptions = android.view.inputmethod.EditorInfo.IME_FLAG_NO_PERSONALIZED_LEARNING or
            android.view.inputmethod.EditorInfo.IME_FLAG_NO_EXTRACT_UI
    }

    fun fieldPanel(field: EditText) = column().apply {
        inset(16, 6, 6)
        addView(field, FULL, WRAP)
    }

    fun card(content: View) = FrameLayout(ctx).apply {
        background = surface(p.elevated, 12, p.line)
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
