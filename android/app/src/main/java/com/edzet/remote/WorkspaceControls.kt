package com.edzet.remote

import android.graphics.drawable.InsetDrawable
import android.view.Gravity
import android.view.View
import android.widget.PopupWindow
import android.widget.ScrollView
import android.widget.TextView

internal fun StudioUi.workspaceTool(symbol: Int, label: String, click: () -> Unit) =
    icon(symbol, p.muted, 42, pad = 13).apply {
        layoutParams = android.widget.LinearLayout.LayoutParams(dp(48), dp(48))
        contentDescription = label
        isFocusable = true
        tooltipText = label
        foreground = InsetDrawable(feedback(), dp(6))
        setOnClickListener {
            if (isAttachedToWindow) {
                tapHaptic(it)
                click()
            }
        }
    }

// The visible 24dp status controls sit inside larger touch targets.
internal fun StudioUi.workspaceButton(label: String, symbol: Int, selector: Boolean = false, click: (View) -> Unit) =
    text(label, TypeScale.LabelLarge, lines = 1).apply {
        gravity = Gravity.CENTER
        textAlignment = View.TEXT_ALIGNMENT_CENTER
        minHeight = dp(48)
        isFocusable = true
        minWidth = dp(if (selector) 80 else 48)
        background = InsetDrawable(surface(p.pill, 6, if (selector) p.line else p.fieldLine), 0, dp(9), 0, dp(9))
        foreground = InsetDrawable(feedback(), 0, dp(9), 0, dp(9))
        setPadding(dp(8), dp(11), dp(8), dp(11))
        val glyph = ctx.getDrawable(symbol)!!.mutate().apply {
            setTint(p.ink)
            val size = dp(if (selector) 12 else 14)
            setBounds(0, 0, size, size)
        }
        compoundDrawablePadding = dp(4)
        if (selector) setCompoundDrawables(null, null, glyph, null)
        else setCompoundDrawables(glyph, null, null, null)
        setOnClickListener { if (isAttachedToWindow) click(it) }
    }

internal fun StudioUi.workspaceModes(doc: Document, mode: String, switch: (String) -> Unit): TextView {
    val options = linkedMapOf("pages" to "Pages")
    if (doc.design) options["design"] = "HTML Design"
    if (doc.paged) {
        options["html"] = "HTML"
        options["source"] = "Markdown"
    } else options["preview"] = "Slides"
    val current = options[mode] ?: options.values.first()
    return workspaceButton(current, R.drawable.ic_down, true) { anchor ->
        val menu = column().apply { inset(5, 5, 5) }
        val popup = PopupWindow(ScrollView(ctx).apply { addView(menu) }, dp(176), WRAP, true).apply {
            setBackgroundDrawable(surface(p.elevated, 10, p.line))
            elevation = dp(8).toFloat()
            isOutsideTouchable = true
        }
        for ((id, label) in options) {
            val selected = id == mode
            menu.addView(text(label, TypeScale.BodyMedium, if (selected) p.accent else p.ink).apply {
                textSize = EdzetUi.FS_13
                gravity = Gravity.CENTER_VERTICAL
                minHeight = dp(48)
                setPadding(dp(10), 0, dp(10), 0)
                isFocusable = true
                isSelected = selected
                if (selected) {
                    background = surface(p.tint, 6)
                    val check = ctx.getDrawable(R.drawable.ic_check)!!.mutate().apply {
                        setTint(p.accent)
                        setBounds(0, 0, dp(15), dp(15))
                    }
                    setCompoundDrawables(null, null, check, null)
                }
                foreground = feedback()
                setOnClickListener {
                    popup.dismiss()
                    if (!selected && anchor.isAttachedToWindow) switch(id)
                }
            }, menu.rowParams(UI_ROW_GAP_COMPACT))
        }
        val detach = object : View.OnAttachStateChangeListener {
            override fun onViewAttachedToWindow(v: View) = Unit
            override fun onViewDetachedFromWindow(v: View) = popup.dismiss()
        }
        anchor.addOnAttachStateChangeListener(detach)
        popup.setOnDismissListener { anchor.removeOnAttachStateChangeListener(detach) }
        popup.showAsDropDown(anchor)
    }.apply {
        contentDescription = "Preview mode"
        tooltipText = "Document view · $current"
        accessibilityDelegate = object : View.AccessibilityDelegate() {
            override fun onInitializeAccessibilityNodeInfo(host: View, info: android.view.accessibility.AccessibilityNodeInfo) {
                super.onInitializeAccessibilityNodeInfo(host, info)
                info.className = "android.widget.Spinner"
                info.contentDescription = "Preview mode, $current"
            }
        }
    }
}
