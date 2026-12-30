package com.edzet.remote

import android.graphics.Rect
import android.view.Gravity
import android.view.KeyEvent
import android.view.View
import android.widget.PopupWindow
import android.widget.ScrollView
import android.widget.TextView

// Desktop rem units use the 14 px root in app.css.
internal enum class MenusStyle(val width: Int) { Context(189), New(196), ViewOptions(168), Projects(236) }

/** DocumentTree header popovers and ContextMenu use different origins and padding. */
internal class MenusPopup(private val anchor: View, private val style: MenusStyle) : StudioUi(anchor.context) {
    private val contextMenu = style == MenusStyle.Context
    private val rows = column().apply {
        val pad = if (contextMenu) 5 else 6
        inset(pad, pad, pad)
        layoutDirection = View.LAYOUT_DIRECTION_LTR
    }
    private val shortcuts = mutableMapOf<Int, View>()
    private val scroll: ScrollView = object : ScrollView(ctx) {
        override fun dispatchKeyEvent(event: KeyEvent): Boolean {
            if (event.action == KeyEvent.ACTION_DOWN) {
                val code = event.keyCode
                if (code == KeyEvent.KEYCODE_ESCAPE || code == KeyEvent.KEYCODE_TAB) {
                    dismiss()
                    return true
                }
                if (code == KeyEvent.KEYCODE_F2 || code == KeyEvent.KEYCODE_D && event.isCtrlPressed)
                    shortcuts[code]?.let { return it.performClick() }
                val enabled = (0 until rows.childCount).map(rows::getChildAt).filter { it.isFocusable }
                if (enabled.isNotEmpty()) {
                    val index = enabled.indexOf(findFocus())
                    val next = when (code) {
                        KeyEvent.KEYCODE_DPAD_DOWN -> (index + 1) % enabled.size
                        KeyEvent.KEYCODE_DPAD_UP -> if (index <= 0) enabled.lastIndex else index - 1
                        KeyEvent.KEYCODE_MOVE_HOME -> 0
                        KeyEvent.KEYCODE_MOVE_END -> enabled.lastIndex
                        else -> null
                    }
                    if (next != null) return enabled[next].requestFocus()
                }
            }
            return super.dispatchKeyEvent(event)
        }
    }.apply {
        background = surface(p.elevated, if (contextMenu) 10 else 12)
        clipToOutline = true
        addView(rows, FULL, WRAP)
    }
    private val popup = PopupWindow(scroll, WRAP, WRAP, true).apply {
        elevation = dp(10).toFloat()
        isOutsideTouchable = true
        setBackgroundDrawable(surface(p.elevated, if (contextMenu) 10 else 12))
    }

    fun divider() {
        val margin = if (contextMenu) 4 else 6
        rows.addView(column().apply {
            tag = "divider"
            inset(margin + 2, margin, margin)
            addView(View(ctx).apply { setBackgroundColor(p.line) }, FULL, dp(1))
        }, FULL, WRAP)
    }

    fun item(label: String, symbol: Int = 0, available: Boolean = true, key: String = "",
             checked: Boolean? = null, subtype: Boolean = false, click: () -> Unit = {}) {
        val control = row().apply {
            minimumHeight = dp(if (ctx.getSystemService(android.view.accessibility.AccessibilityManager::class.java)
                    .isTouchExplorationEnabled) 48 else 28)
            inset(8)
            if (subtype) setPadding(dp(26), 0, dp(8), 0)
            if (symbol != 0) {
                addView(icon(symbol, p.muted, if (subtype) 14 else 15))
                addView(View(ctx), dp(8), 1)
            }
            fill(TextView(ctx).apply {
                text = label
                textSize = EdzetUi.FS_13
                setTextColor(if (available) p.ink else p.quiet)
                includeFontPadding = false
                setPadding(0, dp(4), 0, dp(4))
            })
            if (key.isNotEmpty()) addView(TextView(ctx).apply {
                text = key
                textSize = EdzetUi.FS_11
                includeFontPadding = false
                gravity = Gravity.CENTER
                minWidth = dp(24)
                minHeight = dp(18)
                setPadding(dp(5), 0, dp(5), 0)
                setTextColor(p.muted)
                background = surface(p.canvas, 4, p.line)
                importantForAccessibility = View.IMPORTANT_FOR_ACCESSIBILITY_NO
            })
            if (symbol == R.drawable.menus_file_down) addView(icon(R.drawable.menus_chevron_right, p.muted, 14))
            val mark = checked?.let {
                icon(R.drawable.ic_check, p.accent, 15).also { check ->
                    check.visibility = if (it) View.VISIBLE else View.INVISIBLE
                    addView(check)
                    isSelected = it
                }
            }
            if (available) {
                foreground = feedback()
                isFocusable = true
                setOnClickListener {
                    if (mark == null) popup.dismiss()
                    else {
                        isSelected = !isSelected
                        mark.visibility = if (isSelected) View.VISIBLE else View.INVISIBLE
                    }
                    if (anchor.isAttachedToWindow) click()
                }
            } else {
                isEnabled = false
                alpha = .92f
            }
        }
        if (available) when (key) {
            "Ctrl+D" -> shortcuts[KeyEvent.KEYCODE_D] = control
            "F2" -> shortcuts[KeyEvent.KEYCODE_F2] = control
        }
        val params = android.widget.LinearLayout.LayoutParams(FULL, WRAP).apply {
            if (rows.childCount > 0 && rows.getChildAt(rows.childCount - 1).tag != "divider") {
                topMargin = dp(UI_ROW_GAP_COMPACT)
            }
        }
        rows.addView(control, params)
    }

    fun dismiss() { popup.dismiss() }

    fun show() {
        if (!anchor.isAttachedToWindow) return
        val bounds = Rect().also(anchor::getWindowVisibleDisplayFrame)
        bounds.inset(dp(12), dp(12))
        if (bounds.isEmpty) return
        val location = IntArray(2).also(anchor::getLocationOnScreen)
        val width = dp((style.width * ctx.resources.configuration.fontScale.coerceAtLeast(1f)).toInt())
            .coerceAtMost(bounds.width())
        val left = location[0]
        val top = location[1]
        val below = top + anchor.height + dp(6)
        val above = top - dp(6)
        val limit = if (contextMenu) bounds.height() else maxOf(bounds.bottom - below, above - bounds.top)
        if (limit <= 0) return
        scroll.measure(View.MeasureSpec.makeMeasureSpec(width, View.MeasureSpec.EXACTLY),
            View.MeasureSpec.makeMeasureSpec(limit, View.MeasureSpec.AT_MOST))
        val height = scroll.measuredHeight
        val x = left + anchor.width / 2
        val y = top + anchor.height / 2
        val start = if (!contextMenu) left else if (x + dp(2) + width <= bounds.right) x + dp(2) else x - dp(2) - width
        val down = if (contextMenu) y + dp(2) else below
        val up = if (contextMenu) y - dp(2) else above
        val origin = if (down + height > bounds.bottom && (contextMenu || up - bounds.top > bounds.bottom - down))
            up - height else down
        val detach = object : View.OnAttachStateChangeListener {
            override fun onViewAttachedToWindow(v: View) = Unit
            override fun onViewDetachedFromWindow(v: View) = dismiss()
        }
        anchor.addOnAttachStateChangeListener(detach)
        popup.setOnDismissListener { anchor.removeOnAttachStateChangeListener(detach) }
        popup.width = width
        popup.height = height
        popup.showAtLocation(anchor, Gravity.TOP or Gravity.LEFT,
            start.coerceIn(bounds.left, bounds.right - width), origin.coerceIn(bounds.top, bounds.bottom - height))
    }
}
