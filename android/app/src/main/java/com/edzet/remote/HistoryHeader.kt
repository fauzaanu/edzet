package com.edzet.remote

import android.content.Context
import android.graphics.Typeface
import android.view.View
import android.widget.LinearLayout

internal fun StudioUi.historyAction(id: Int, label: String, action: () -> Unit, size: Int = 14) =
    icon(id, p.muted, size).apply {
        // Keep the glyph compact while making the whole cell tappable.
        layoutParams = LinearLayout.LayoutParams(dp(36), dp(44))
        val x = (dp(36) - dp(size)) / 2
        val y = (dp(44) - dp(size)) / 2
        setPadding(x, y, x, y)
        contentDescription = label
        tooltipText = label
        isFocusable = true
        foreground = feedback()
        setOnClickListener { action() }
    }

internal class HistoryHeader(
    context: Context,
    project: String,
    history: () -> Unit,
    fresh: () -> Unit,
    close: () -> Unit,
    contextIcon: Int = R.drawable.ic_folder,
    contextKind: String = "Project",
) : StudioUi(context) {
    private val list = historyAction(R.drawable.ic_history, "Chat history", history, 16)
    private val start = historyAction(R.drawable.ic_new_chat, "New chat", fresh, 16)
    val view = column().apply {
        layoutDirection = View.LAYOUT_DIRECTION_LTR
        setBackgroundColor(p.canvas)
        addView(row().apply {
            setPadding(dp(16), 0, dp(4), 0)
            addView(text("Chat").apply {
                textSize = 13.5f
                typeface = Typeface.create(Typeface.DEFAULT, 550, false)
                isAccessibilityHeading = true
            })
            fill(row().apply {
                setPadding(dp(8), 0, dp(8), 0)
                if (project.isNotBlank()) addView(row().apply {
                    background = surface(p.container, 12, p.line)
                    minimumHeight = dp(24)
                    setPadding(dp(8), 0, dp(9), 0)
                    tooltipText = "$contextKind: $project"
                    addView(icon(contextIcon, p.quiet, 12))
                    addView(text(project, TypeScale.BodySmall, p.muted, 1).apply {
                        setPadding(dp(5), 0, 0, 0)
                        maxWidth = dp(310)
                        typeface = Typeface.create(Typeface.DEFAULT, 450, false)
                    })
                })
            })
            // Keep the full touch cells while placing glyphs at desktop spacing.
            list.setPadding(dp(15), dp(14), dp(5), dp(14))
            addView(list)
            addView(start)
            addView(View(ctx).apply { setBackgroundColor(p.bezel) }, dp(1), dp(16))
            addView(historyAction(R.drawable.history_close, "Close chat", close, 16))
        }, FULL, dp(43))
        addView(View(ctx).apply { setBackgroundColor(p.line) }, FULL, dp(1))
    }

    fun actions(available: Boolean, hasThread: Boolean) {
        list.isEnabled = available
        start.isEnabled = available && hasThread
        start.alpha = if (hasThread) 1f else .45f
    }
}
