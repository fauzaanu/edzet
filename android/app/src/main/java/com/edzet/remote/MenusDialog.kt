package com.edzet.remote

import android.app.Dialog
import android.view.KeyEvent
import android.view.View
import android.view.Window
import android.view.WindowManager
import android.view.inputmethod.EditorInfo
import android.widget.ScrollView
import androidx.core.widget.doAfterTextChanged

internal class MenusDialog(private val owner: View, title: String) : StudioUi(owner.context) {
    private val dialog = Dialog(ctx)
    private val body = column().apply {
        layoutDirection = View.LAYOUT_DIRECTION_LTR
        inset(16, 16, 10)
        addView(text(title, TypeScale.TitleLarge))
        space(12)
    }
    private val actions = row().apply { gravity = android.view.Gravity.END or android.view.Gravity.CENTER_VERTICAL }

    private fun button(label: String, primary: Boolean = false, run: () -> Unit) =
        StudioButton(ctx, if (primary) ButtonKind.Primary else ButtonKind.Quiet).apply {
            text = label
            setOnClickListener { dialog.dismiss(); run() }
            actions.addView(this, WRAP, WRAP)
        }

    private fun show() {
        if (!owner.isAttachedToWindow) return
        body.space(10)
        body.addView(actions, FULL, WRAP)
        dialog.requestWindowFeature(Window.FEATURE_NO_TITLE)
        dialog.setContentView(ScrollView(ctx).apply { addView(body, FULL, WRAP) })
        val listener = object : View.OnAttachStateChangeListener {
            override fun onViewDetachedFromWindow(v: View) = dialog.dismiss()
            override fun onViewAttachedToWindow(v: View) = Unit
        }
        owner.addOnAttachStateChangeListener(listener)
        dialog.setOnDismissListener { owner.removeOnAttachStateChangeListener(listener) }
        dialog.window?.apply {
            setBackgroundDrawable(surface(p.elevated, 14))
            setLayout(minOf(dp(396), owner.rootView.width - dp(32)), WRAP)
            setDimAmount(if (p.dark) .44f else .22f)
        }
        dialog.show()
    }

    fun name(old: String?, submit: (String) -> Unit) {
        val input = field("Name").apply {
            isSingleLine = true
            imeOptions = EditorInfo.IME_ACTION_DONE or EditorInfo.IME_FLAG_NO_PERSONALIZED_LEARNING
            setText(old.orEmpty())
            selectAll()
        }
        body.addView(input, FULL, WRAP)
        val error = text("", TypeScale.BodySmall, p.danger).apply {
            accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
        }
        body.addView(error, FULL, WRAP)
        button("Cancel") {}
        val accept = button(if (old == null) "Create" else "Rename", true) {
            submit(input.text.toString().trim())
        }
        fun validate() {
            val value = input.text.toString().trim()
            error.text = when {
                value.toByteArray().size > 256 -> "Choose a shorter name."
                value.any { it in "\u0000\r\n" } -> "Use a single line for the name."
                else -> ""
            }
            error.visibility = if (error.text.isEmpty()) View.GONE else View.VISIBLE
            accept.isEnabled = value.isNotEmpty() && value != old && error.text.isEmpty()
        }
        input.doAfterTextChanged { validate() }
        validate()
        input.setOnEditorActionListener { _, action, event ->
            val done = action == EditorInfo.IME_ACTION_DONE ||
                (event?.keyCode == KeyEvent.KEYCODE_ENTER && event.action == KeyEvent.ACTION_DOWN)
            if (done && accept.isEnabled) accept.performClick()
            done
        }
        input.requestFocus()
        dialog.window?.setSoftInputMode(WindowManager.LayoutParams.SOFT_INPUT_STATE_ALWAYS_VISIBLE)
        show()
    }

    fun manage(title: String, index: Int, count: Int, reorder: (String) -> Unit,
               doc: Document? = null, folders: Map<String, String> = emptyMap(), move: (String) -> Unit = {}) {
        body.addView(text(title, TypeScale.TitleMedium))
        button("Cancel") {}
        if (doc != null) {
            body.space(12)
            body.addView(text("Destination folder", TypeScale.BodySmall, p.muted))
            var selected = doc.folderId
            val confirm = button("Move", true) { move(selected) }.apply { isEnabled = false }
            val choices = column().apply { inset(4, 4, 4) }
            val marks = mutableMapOf<String, View>()
            for ((id, label) in linkedMapOf("" to "Workspace root") + folders) {
                choices.addView(row().apply {
                    minimumHeight = dp(44)
                    inset(8)
                    fill(text(label, TypeScale.BodyMedium))
                    val check = icon(R.drawable.ic_check, p.accent, 15)
                    marks[id] = check
                    check.visibility = if (selected == id) View.VISIBLE else View.INVISIBLE
                    addView(check)
                    isSelected = selected == id
                    isFocusable = true
                    foreground = feedback()
                    setOnClickListener {
                        marks[selected]?.let { previous ->
                            previous.visibility = View.INVISIBLE
                            (previous.parent as View).isSelected = false
                        }
                        selected = id
                        isSelected = true
                        check.visibility = View.VISIBLE
                        confirm.isEnabled = selected != doc.folderId
                    }
                }, choices.rowParams(UI_ROW_GAP_COMPACT))
            }
            body.addView(ScrollView(ctx).apply {
                background = surface(p.canvas, 8, p.line)
                addView(choices, FULL, WRAP)
            }, FULL, if (choices.childCount <= 4) WRAP else dp(176))
        }
        fun arrow(label: String, symbol: Int, enabled: Boolean, direction: String) {
            actions.addView(icon(symbol, p.ink, 44, pad = 14).apply {
                contentDescription = label
                tooltipText = label
                isEnabled = enabled
                alpha = if (enabled) 1f else .4f
                isFocusable = enabled
                foreground = feedback()
                setOnClickListener { dialog.dismiss(); reorder(direction) }
            })
        }
        arrow("Move up", R.drawable.menus_arrow_up, index > 0, "-1")
        arrow("Move down", R.drawable.menus_arrow_down, index in 0 until count - 1, "1")
        show()
    }
}
