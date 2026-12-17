package com.edzet.remote

import android.animation.ValueAnimator
import android.content.Context
import android.graphics.LinearGradient
import android.graphics.Matrix
import android.graphics.Shader
import android.graphics.Typeface
import android.view.View
import android.view.animation.Animation
import android.view.animation.LinearInterpolator
import android.view.animation.RotateAnimation
import android.widget.LinearLayout
import androidx.core.graphics.ColorUtils
import androidx.core.view.ViewCompat

internal class ActivityViews(context: Context, private val expanded: MutableSet<String>) : StudioUi(context) {
    fun render(events: List<ChatActivity>) = column().apply {
        layoutDirection = View.LAYOUT_DIRECTION_LTR
        var afterThought = false
        for (calls in activityGroups(events)) {
            if (childCount > 0) space(4)
            when {
                calls.first().thought -> addView(thought(calls.first()), WRAP, WRAP)
                calls.size == 1 -> addView(pill(calls), WRAP, WRAP)
                else -> addView(group(calls), LinearLayout.LayoutParams(FULL, WRAP).apply {
                    // The transparent hit area can overlap a non-interactive thought.
                    if (afterThought) topMargin = -dp(10)
                })
            }
            afterThought = calls.first().thought
        }
    }

    private fun label(value: String, color: Int, medium: Boolean = true) =
        text(value, TypeScale.BodySmall, color, 1).apply {
            letterSpacing = .023f
            includeFontPadding = false
            setLineSpacing(0f, 1f)
            if (medium) typeface = Typeface.create(Typeface.DEFAULT, 450, false)
        }

    private fun thought(event: ChatActivity) = row().apply {
        val active = event.status == "running"
        val title = if (active) "Thinking…" else event.seconds?.let { "Thought for ${it}s" } ?: "Thought"
        minimumHeight = dp(24)
        addView(icon(R.drawable.activity_sparkles, if (active) p.accent else p.quiet, 13))
        addView(label(title, if (active) p.muted else p.quiet).apply {
            setPadding(dp(6), 0, 0, 0)
            if (active) addOnAttachStateChangeListener(object : View.OnAttachStateChangeListener {
                private var shimmer: ValueAnimator? = null
                override fun onViewAttachedToWindow(view: View) {
                    if (!ValueAnimator.areAnimatorsEnabled()) return
                    val width = paint.measureText(title)
                    val gradient = LinearGradient(-width, 0f, width, 0f, intArrayOf(p.quiet, p.ink, p.quiet),
                        floatArrayOf(.35f, .5f, .65f), Shader.TileMode.CLAMP)
                    paint.shader = gradient
                    val matrix = Matrix()
                    shimmer = ValueAnimator.ofFloat(-width * .35f, width * 1.35f).apply {
                        duration = 1800
                        repeatCount = ValueAnimator.INFINITE
                        interpolator = LinearInterpolator()
                        addUpdateListener {
                            matrix.setTranslate(it.animatedValue as Float, 0f)
                            gradient.setLocalMatrix(matrix)
                            view.invalidate()
                        }
                        start()
                    }
                }
                override fun onViewDetachedFromWindow(view: View) {
                    shimmer?.cancel()
                    shimmer = null
                    paint.shader = null
                }
            })
        })
    }

    private fun group(calls: List<ChatActivity>) = column().apply {
        val key = calls.first().id
        val summary = ActivitySummary(calls)
        val chevron = icon(R.drawable.activity_chevron_right, p.quiet, 12)
        val header = row().apply {
            minimumHeight = dp(48)
            isFocusable = true
            foreground = feedback()
            contentDescription = listOf(summary.label, summary.detail, summary.badge).joinToString(", ")
            addView(pill(calls, chevron), WRAP, WRAP)
        }
        addView(header, WRAP, WRAP)
        fun update(open: Boolean) {
            ViewCompat.setStateDescription(header, if (open) "Expanded" else "Collapsed")
            val angle = if (open) 90f else 0f
            if (chevron.isAttachedToWindow && ValueAnimator.areAnimatorsEnabled())
                chevron.animate().rotation(angle).setDuration(160).start()
            else chevron.rotation = angle
            if (childCount > 1) removeViewAt(1)
            if (open) addView(row().apply {
                setPadding(dp(15), 0, 0, 0)
                addView(View(ctx).apply { setBackgroundColor(p.line) }, dp(1), FULL)
                addView(column().apply {
                    setPadding(dp(8), 0, 0, 0)
                    for (call in calls) {
                        if (childCount > 0) space(4)
                        addView(pill(listOf(call)), WRAP, WRAP)
                    }
                }, FULL, WRAP)
            }, LinearLayout.LayoutParams(FULL, WRAP).apply {
                // Only four visible dp between the header and the first call.
                topMargin = -dp(6)
            })
        }
        header.setOnClickListener {
            if (!expanded.add(key)) expanded.remove(key)
            update(key in expanded)
        }
        update(key in expanded)
    }

    private fun pill(calls: List<ChatActivity>, chevron: View? = null) = row().apply {
        val summary = ActivitySummary(calls)
        minimumHeight = dp(28)
        setPadding(dp(9), 0, dp(6), 0)
        background = surface(p.container, 8)
        addView(icon(symbol(summary.label), p.muted, 14))
        val title = label(summary.label, p.ink).apply {
            if (summary.label.startsWith("edzet_")) {
                typeface = Typeface.create(Typeface.MONOSPACE, 400, false)
                letterSpacing = 0f
            }
            setPadding(dp(7), 0, 0, 0)
        }
        if (chevron != null) {
            addView(title, WRAP, WRAP)
            addView(label(summary.detail, p.muted, false).apply {
                letterSpacing = .042f
                setPadding(dp(7), 0, dp(11), 0)
            },
                LinearLayout.LayoutParams(WRAP, WRAP, 1f))
        } else addView(title, LinearLayout.LayoutParams(WRAP, WRAP, 1f))
        addView(badge(summary.badge), LinearLayout.LayoutParams(WRAP, WRAP).apply { leftMargin = dp(11) })
        if (chevron != null) addView(chevron, LinearLayout.LayoutParams(dp(12), dp(12)).apply { leftMargin = dp(7) })
    }

    private fun badge(value: String) = row().apply {
        val (color, drawable) = when (value) {
            "Running" -> p.accent to R.drawable.activity_loader_circle
            "Done" -> ctx.getColor(R.color.success) to R.drawable.activity_check
            "Stopped" -> p.muted to R.drawable.activity_x
            else -> p.danger to R.drawable.activity_x
        }
        minimumHeight = dp(18)
        val tint = if (value == "Running") ctx.getColor(R.color.solid) else color
        background = surface(ColorUtils.setAlphaComponent(tint, if (p.dark && value != "Running") 36 else 26), 5)
        setPadding(dp(6), 0, dp(7), 0)
        addView(icon(drawable, color, 11).apply {
            if (value == "Running" && ValueAnimator.areAnimatorsEnabled()) {
                startAnimation(RotateAnimation(0f, 360f, Animation.RELATIVE_TO_SELF, .5f, Animation.RELATIVE_TO_SELF, .5f).apply {
                    duration = 800
                    repeatCount = Animation.INFINITE
                    interpolator = LinearInterpolator()
                })
            }
        })
        addView(label(value, color).apply {
            textSize = 11f
            setPadding(dp(3), 0, 0, 0)
        }, WRAP, WRAP)
    }

    private fun symbol(name: String) = when (name) {
        "Web search", "Fetch page", "Find in page" -> R.drawable.activity_globe
        "Search files" -> R.drawable.activity_search
        "Command", "Command output" -> R.drawable.activity_square_terminal
        "Read file" -> R.drawable.activity_file_text
        "Write file", "Edit files", "Delete file", "Move file", "Update file" -> R.drawable.activity_file_pen
        "Subagent" -> R.drawable.activity_bot
        "Update plan" -> R.drawable.activity_list_checks
        "Image", "View image", "Generate image" -> R.drawable.activity_image
        else -> R.drawable.activity_wrench
    }
}
