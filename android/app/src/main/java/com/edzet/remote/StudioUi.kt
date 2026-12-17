package com.edzet.remote

import android.animation.ValueAnimator
import android.content.Context
import android.content.res.ColorStateList
import android.graphics.Color
import android.graphics.drawable.GradientDrawable
import android.text.TextUtils
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.view.animation.PathInterpolator
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.ScrollView
import androidx.appcompat.widget.Toolbar
import com.google.android.material.appbar.MaterialToolbar
import com.google.android.material.button.MaterialButton
import com.google.android.material.card.MaterialCardView
import com.google.android.material.progressindicator.LinearProgressIndicator
import com.google.android.material.textview.MaterialTextView
import com.google.android.material.R as M

internal const val FULL = ViewGroup.LayoutParams.MATCH_PARENT
internal const val WRAP = ViewGroup.LayoutParams.WRAP_CONTENT

internal open class StudioUi(val ctx: Context) {
    val p = Palette(ctx)
    fun dp(n: Int) = (ctx.resources.displayMetrics.density * n + .5f).toInt()
    fun column() = LinearLayout(ctx).apply { orientation = LinearLayout.VERTICAL }
    fun row() = LinearLayout(ctx).apply { gravity = Gravity.CENTER_VERTICAL }
    fun LinearLayout.space(height: Int) = addView(View(ctx), FULL, dp(height))
    fun LinearLayout.fill(child: View) = addView(child, LinearLayout.LayoutParams(
        if (orientation == LinearLayout.VERTICAL) FULL else 0,
        if (orientation == LinearLayout.VERTICAL) 0 else WRAP, 1f))
    fun LinearLayout.inset(x: Int, top: Int = 0, bottom: Int = 0) =
        setPadding(dp(x), dp(top), dp(x), dp(bottom))

    fun text(value: String, style: Int = M.style.TextAppearance_Material3_BodyMedium,
             color: Int = p.ink, lines: Int = Int.MAX_VALUE) = MaterialTextView(ctx).apply {
        setTextAppearance(style)
        text = value
        setTextColor(color)
        textDirection = View.TEXT_DIRECTION_FIRST_STRONG
        textAlignment = View.TEXT_ALIGNMENT_TEXT_START
        if (lines != Int.MAX_VALUE) {
            maxLines = lines
            ellipsize = TextUtils.TruncateAt.END
        }
    }

    fun LinearLayout.label(value: String, style: Int = M.style.TextAppearance_Material3_BodyMedium,
                           color: Int = p.ink, lines: Int = Int.MAX_VALUE) =
        text(value, style, color, lines).also { addView(it, FULL, WRAP) }

    fun icon(id: Int, color: Int, size: Int = 24, fill: Int? = null, pad: Int = 0) =
        ImageView(ctx).apply {
            setImageResource(id)
            imageTintList = ColorStateList.valueOf(color)
            if (fill != null) background = GradientDrawable().apply {
                shape = GradientDrawable.OVAL
                setColor(fill)
            }
            setPadding(dp(pad), dp(pad), dp(pad), dp(pad))
            layoutParams = LinearLayout.LayoutParams(dp(size), dp(size))
        }

    fun button(name: String, symbol: Int, style: Int = M.attr.materialButtonStyle, click: () -> Unit) =
        MaterialButton(ctx, null, style).apply {
            text = name
            if (symbol != 0) {
                setIconResource(symbol)
                iconGravity = MaterialButton.ICON_GRAVITY_TEXT_START
            }
            minHeight = dp(52)
            setOnClickListener { if (isAttachedToWindow) click() }
        }

    fun toolbar(title: String, back: (() -> Unit)? = null) = MaterialToolbar(ctx).apply {
        setTitle(title)
        setTitleTextColor(p.ink)
        setBackgroundColor(p.canvas)
        if (back == null) {
            logo = android.graphics.drawable.InsetDrawable(ctx.getDrawable(R.drawable.edzet), 0, 0, dp(10), 0)
            setContentInsetsAbsolute(dp(20), dp(12))
        } else {
            setNavigationIcon(R.drawable.ic_back)
            setNavigationIconTint(p.ink)
            navigationContentDescription = "Back"
            setNavigationOnClickListener { if (isAttachedToWindow) back() }
        }
        minimumHeight = dp(64)
    }

    fun MaterialToolbar.action(id: Int, description: String, click: () -> Unit) {
        val item = menu.add(description)
        item.setIcon(id)
        item.icon?.mutate()?.setTint(p.ink)
        item.contentDescription = description
        item.setShowAsAction(android.view.MenuItem.SHOW_AS_ACTION_ALWAYS)
        item.setOnMenuItemClickListener { if (isAttachedToWindow) click(); true }
    }

    fun MaterialToolbar.status(name: String, click: () -> Unit) {
        val status = button(name, R.drawable.ic_monitor, M.attr.materialButtonTonalStyle, click).apply {
            setPadding(dp(14), 0, dp(14), 0)
            minHeight = dp(48)
        }
        addView(status, Toolbar.LayoutParams(WRAP, WRAP, Gravity.END or Gravity.CENTER_VERTICAL))
    }

    fun card(content: View) = MaterialCardView(ctx).apply {
        radius = dp(20).toFloat()
        cardElevation = 0f
        strokeWidth = 0
        setCardBackgroundColor(p.paper)
        addView(content)
    }

    fun LinearLayout.scroll(padding: Int = 24): LinearLayout {
        val body = column().apply { inset(padding, 12, 24) }
        fill(ScrollView(ctx).apply { addView(body) })
        return body
    }

    fun LinearLayout.progress() {
        if (ValueAnimator.areAnimatorsEnabled()) {
            addView(LinearProgressIndicator(ctx).apply { isIndeterminate = true }, FULL, WRAP)
        }
    }

    // Immediate input, no exit blocker. Only occasional navigation fades in.
    fun View.arrive() {
        if (!ValueAnimator.areAnimatorsEnabled()) return
        alpha = .78f
        animate().alpha(1f).setDuration(120).setInterpolator(PathInterpolator(.23f, 1f, .32f, 1f)).start()
    }

    fun fileIcon(kind: String): ImageView {
        val (symbol, color, fill) = when (kind) {
            "presentation" -> Triple(R.drawable.ic_deck, "#AC4804", "#FFE6D2")
            "spreadsheet" -> Triple(R.drawable.ic_sheet, "#14734F", "#D5F4E4")
            "browser" -> Triple(R.drawable.tree_globe, "#325CD1", "#DEE7FF")
            else -> Triple(R.drawable.ic_doc, "#325CD1", "#DEE7FF")
        }
        return icon(symbol, Color.parseColor(if (p.dark) fill else color), 44,
            Color.parseColor(if (p.dark) color else fill), 10)
    }
}
