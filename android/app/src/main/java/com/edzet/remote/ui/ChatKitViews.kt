package com.edzet.remote

import android.animation.ValueAnimator
import android.content.Context
import android.content.res.ColorStateList
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Paint
import android.graphics.Path
import android.graphics.Typeface
import android.graphics.drawable.InsetDrawable
import android.text.format.DateFormat
import android.view.Gravity
import android.view.KeyEvent
import android.view.View
import android.view.ViewGroup
import android.view.animation.Animation
import android.view.animation.LinearInterpolator
import android.view.animation.RotateAnimation
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import androidx.core.graphics.ColorUtils
import androidx.core.view.ViewCompat
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.DateTimeParseException

internal fun StudioUi.chatAction(label: String, color: Int, fill: Int, border: Int = 0, action: () -> Unit) =
    text(label, TypeScale.LabelLarge, color, 1).apply {
        minHeight = dp(48)
        gravity = Gravity.CENTER
        textAlignment = View.TEXT_ALIGNMENT_GRAVITY
        includeFontPadding = false
        background = InsetDrawable(surface(fill, 17, border), 0, dp(7), 0, dp(7))
        foreground = InsetDrawable(feedback(), 0, dp(7), 0, dp(7))
        setPadding(dp(12), 0, dp(12), 0)
        isFocusable = true
        setOnClickListener { action() }
    }

private fun StudioUi.actionWithIcon(label: String, symbol: Int, size: Int, color: Int, fill: Int,
                                    border: Int = 0, action: () -> Unit) =
    chatAction(label, color, fill, border, action).apply {
        val mark = ctx.getDrawable(symbol)!!.mutate().apply {
            setTint(color)
            setBounds(0, 0, dp(size), dp(size))
        }
        compoundDrawablePadding = dp(6)
        setCompoundDrawablesRelative(mark, null, null, null)
    }

internal fun StudioUi.chatIcon(id: Int, label: String, action: () -> Unit) =
    icon(id, p.muted, 44, pad = 13).apply {
        foreground = InsetDrawable(feedback(), dp(5))
        contentDescription = label
        tooltipText = label
        isFocusable = true
        setOnClickListener { action() }
    }

internal fun StudioUi.chatSpinner() = icon(R.drawable.activity_loader_circle, p.aiTeal, 13).apply {
    addOnAttachStateChangeListener(object : View.OnAttachStateChangeListener {
        override fun onViewAttachedToWindow(v: View) {
            if (ValueAnimator.areAnimatorsEnabled()) v.startAnimation(RotateAnimation(
                0f, 360f, Animation.RELATIVE_TO_SELF, .5f, Animation.RELATIVE_TO_SELF, .5f
            ).apply {
                duration = 1000
                repeatCount = Animation.INFINITE
                interpolator = LinearInterpolator()
            })
        }
        override fun onViewDetachedFromWindow(v: View) = v.clearAnimation()
    })
}

internal class ChatTopHeaderView(
    context: Context,
    title: String,
    document: String,
    following: Boolean,
    running: Int,
    provider: String,
    onSwitch: () -> Unit,
    onAgents: () -> Unit,
    onFollow: (Boolean) -> Unit,
    onHistory: () -> Unit,
    onNewChat: () -> Unit,
    onClose: (() -> Unit)? = null,
    contextIcon: Int = R.drawable.tree_file_text,
    contextKind: String = "Document",
) : LinearLayout(context) {
    private val ui = StudioUi(context)
    private val file = ui.text(document, TypeScale.LabelLarge, ui.p.muted, 1)
    private val count = ui.text("$running running", TypeScale.LabelLarge, ui.p.accent, 1)
    private val follow: ImageView = ui.chatIcon(R.drawable.ic_eye_off, "Follow agent") {
        setFollowing(!isFollowing)
        onFollow(isFollowing)
    }
    private val history = ui.chatIcon(R.drawable.ic_history, "Chat history", onHistory)
    private val fresh = ui.chatIcon(R.drawable.ic_new_chat, "New chat", onNewChat)
    val isFollowing: Boolean get() = follow.isSelected

    fun actions(available: Boolean, hasThread: Boolean) {
        history.isEnabled = available
        fresh.isEnabled = available && hasThread
        fresh.alpha = if (fresh.isEnabled) 1f else .45f
    }

    fun following(available: Boolean, enabled: Boolean, active: Boolean) {
        follow.visibility = if (available) VISIBLE else GONE
        follow.isEnabled = enabled
        follow.alpha = if (enabled) 1f else .5f
        if (active != isFollowing) setFollowing(active)
    }

    fun setFollowing(enabled: Boolean) = with(ui) {
        follow.isSelected = enabled
        follow.setImageResource(if (enabled) R.drawable.ic_eye else R.drawable.ic_eye_off)
        follow.contentDescription = if (enabled) "Stop following" else "Follow agent"
        follow.tooltipText = follow.contentDescription
        follow.imageTintList = ColorStateList.valueOf(if (enabled) p.accent else p.muted)
        follow.background = if (enabled) InsetDrawable(surface(p.accentTint, 10), dp(5)) else null
        // Restore the 18dp glyph after InsetDrawable changes the padding.
        val padding = dp(44) - dp(18)
        val start = padding / 2
        follow.setPadding(start, start, padding - start, padding - start)
    }

    init {
        orientation = VERTICAL
        layoutDirection = LAYOUT_DIRECTION_LTR
        with(ui) {
            setBackgroundColor(p.chrome)
            addView(row().apply {
                setPadding(dp(16), 0, dp(6), 0)
                fill(text(title.ifBlank { "Chat" }, TypeScale.TitleMedium, p.ink, 1).apply {
                    textSize = EdzetUi.FS_15
                    typeface = Typeface.create(Typeface.DEFAULT, 600, false)
                    isAccessibilityHeading = true
                    setPadding(0, 0, dp(8), 0)
                })
                fun button(icon: ImageView) {
                    addView(icon, LayoutParams(dp(44), dp(44)).apply { marginStart = dp(2) })
                }
                setFollowing(following)
                button(follow)
                button(history)
                button(fresh)
                if (onClose != null) button(chatIcon(R.drawable.history_close, "Close chat", onClose))
            }, FULL, dp(48))
            if (document.isNotBlank() || running > 0) addView(row().apply {
                inset(16, 0, 8)
                if (document.isNotBlank()) addView(row().apply {
                    background = surface(p.surface, 10, p.line)
                    foreground = feedback()
                    inset(10)
                    isFocusable = true
                    contentDescription = "Switch ${contextKind.lowercase()}, $document"
                    addView(icon(contextIcon, p.muted, 15))
                    file.setPadding(dp(6), 0, 0, 0)
                    addView(file, WRAP, WRAP)
                    setOnClickListener { onSwitch() }
                }, WRAP, dp(28))
                if (running > 0) addView(row().apply {
                    background = surface(p.accentTint, 14)
                    foreground = feedback()
                    inset(10)
                    isFocusable = true
                    contentDescription = "Working agents, $running running"
                    addView(providerIcon(provider, 15, tint = p.accent))
                    count.setPadding(dp(6), 0, 0, 0)
                    addView(count, WRAP, WRAP)
                    setOnClickListener { onAgents() }
                }, LayoutParams(WRAP, dp(28)).apply { if (document.isNotBlank()) marginStart = dp(8) })
            }, FULL, dp(36))
            addView(View(ctx).apply { setBackgroundColor(p.line) }, FULL, dp(1))
        }
    }

    override fun onMeasure(widthMeasureSpec: Int, heightMeasureSpec: Int) {
        val agents = if (count.parent == null) 0 else
            ui.dp(49) + kotlin.math.ceil(count.paint.measureText(count.text.toString())).toInt()
        val limit = (MeasureSpec.getSize(widthMeasureSpec) - ui.dp(73) - agents).coerceAtLeast(0)
        if (file.maxWidth != limit) file.maxWidth = limit
        super.onMeasure(widthMeasureSpec, heightMeasureSpec)
    }
}

// Measure real chip widths, including font scaling. The connector path is rebuilt
// after layout so a wrap always ends at the start of the next step.
private class ToolSteps(context: Context) : ViewGroup(context) {
    private val ui = StudioUi(context)
    private val gap = ui.dp(18)
    private val lineGap = ui.dp(10)
    private val path = Path()
    private val paint = Paint(Paint.ANTI_ALIAS_FLAG).apply {
        color = ui.p.quiet
        alpha = 180
        style = Paint.Style.STROKE
        strokeWidth = resources.displayMetrics.density
        strokeCap = Paint.Cap.ROUND
        strokeJoin = Paint.Join.ROUND
    }
    private val vertical get() = resources.configuration.fontScale >= 1.35f
    private val gutter get() = if (vertical) 0 else gap

    init { setWillNotDraw(false) }

    override fun onMeasure(widthMeasureSpec: Int, heightMeasureSpec: Int) {
        val width = MeasureSpec.getSize(widthMeasureSpec)
        val limit = (width - 2 * gutter).coerceAtLeast(0)
        var x = 0
        var height = 0
        var line = 0
        for (i in 0 until childCount) {
            val child = getChildAt(i)
            child.measure(MeasureSpec.makeMeasureSpec(limit, MeasureSpec.AT_MOST),
                MeasureSpec.makeMeasureSpec(0, MeasureSpec.UNSPECIFIED))
            if (i > 0 && (vertical || x + child.measuredWidth > limit)) {
                height += line + lineGap
                x = 0
                line = 0
            }
            x += child.measuredWidth + gap
            line = maxOf(line, child.measuredHeight)
        }
        setMeasuredDimension(width, resolveSize(height + line, heightMeasureSpec))
    }

    override fun onLayout(changed: Boolean, l: Int, t: Int, r: Int, b: Int) {
        path.rewind()
        var x = gutter
        var y = 0
        var bottom = 0
        for (i in 0 until childCount) {
            val child = getChildAt(i)
            if (i > 0 && (vertical || x + child.measuredWidth > width - gutter)) {
                x = gutter
                y = bottom + lineGap
            }
            child.layout(x, y, x + child.measuredWidth, y + child.measuredHeight)
            if (i > 0 && !vertical) connect(getChildAt(i - 1), child)
            x = child.right + gap
            bottom = maxOf(bottom, child.bottom)
        }
    }

    private fun connect(from: View, to: View) {
        val start = from.right + ui.dp(3).toFloat()
        val end = to.left - ui.dp(4).toFloat()
        val y = from.top + from.height * .5f
        val target = to.top + to.height * .5f
        val d = ui.dp(3).toFloat()
        path.moveTo(start, y)
        if (from.top != to.top) {
            val mid = to.top - lineGap * .5f
            path.cubicTo(start + 4*d, y, start + 4*d, mid, start, mid)
            path.lineTo(end, mid)
            path.cubicTo(end - 4*d, mid, end - 4*d, target, end, target)
        } else path.lineTo(end, target)
        path.rLineTo(-d, -d)
        path.moveTo(end, target)
        path.rLineTo(-d, d)
    }

    override fun onDraw(canvas: Canvas) = canvas.drawPath(path, paint)
}

internal class CompactToolGroupView(
    context: Context,
    private val group: CompactGroup,
    expanded: Boolean = false,
    private val onExpansionChanged: (Boolean) -> Unit = {},
) : LinearLayout(context) {
    private val ui = StudioUi(context)
    private val header = ui.row()
    private val toggle = ui.row()
    private val arrow = ui.icon(R.drawable.activity_chevron_right, ui.p.quiet, 14)
    private val steps: ToolSteps by lazy { ToolSteps(context).apply {
        group.calls.forEachIndexed { i, call -> addView(step(i, call)) }
    } }
    private val detail = ui.column()
    private var selected = -1
    var isExpanded = false
        private set

    init {
        orientation = VERTICAL
        layoutDirection = LAYOUT_DIRECTION_LTR
        with(ui) {
            header.minimumHeight = dp(36)
            group.thought?.let { thought ->
                val live = thought.status == "running"
                val label = if (live) "Thinking…" else thought.seconds?.let { "Thought for ${it}s" } ?: "Thought"
                header.addView(icon(R.drawable.activity_sparkles, if (live) p.accent else p.quiet, 14))
                header.addView(text(label, TypeScale.LabelLarge, p.muted, 1).apply {
                    setPadding(dp(5), 0, 0, 0)
                }, LayoutParams(WRAP, WRAP, 1f))
                if (group.calls.isNotEmpty()) header.addView(View(ctx).apply { setBackgroundColor(p.bezel) },
                    LayoutParams(dp(1), dp(14)).apply { leftMargin = dp(9); rightMargin = dp(9) })
            }
            if (group.calls.isNotEmpty()) {
                toggle.apply {
                    inset(8)
                    minimumHeight = dp(26)
                    background = surface(p.surface, 10, p.line)
                    foreground = feedback()
                    isFocusable = true
                    val noun = if (group.calls.size == 1) "tool call" else "tool calls"
                    contentDescription = "${group.calls.size} $noun, ${group.calls.count { it.status == "running" }} running"
                    addView(icon(R.drawable.activity_wrench, p.muted, 14))
                    addView(text(group.calls.size.toString(), TypeScale.LabelLarge, p.ink).apply {
                        setPadding(dp(5), 0, 0, 0)
                        fontFeatureSettings = "tnum"
                    })
                    if (group.active) {
                        addView(View(ctx), dp(5), 1)
                        addView(chatSpinner())
                    }
                    setOnClickListener { showSteps(!isExpanded) }
                }
                header.addView(toggle, WRAP, WRAP)
                if (group.failures > 0) header.addView(row().apply {
                    minimumHeight = dp(26)
                    inset(7)
                    background = surface(ColorUtils.setAlphaComponent(p.danger, 26), 10)
                    foreground = feedback()
                    addView(icon(R.drawable.activity_x, p.danger, 13))
                    addView(text(" ${group.failures} failed", TypeScale.LabelLarge, p.danger, 1))
                    isFocusable = true
                    contentDescription = if (group.failures == 1) "Inspect 1 failed call"
                        else "Inspect ${group.failures} failed calls"
                    setOnClickListener { inspectFailure() }
                }, LayoutParams(WRAP, WRAP).apply { leftMargin = dp(6) })
                header.addView(arrow, LayoutParams(dp(26), dp(26)))
                arrow.setPadding(dp(6), dp(6), dp(6), dp(6))
                header.contentDescription = "${group.calls.size} tool calls, ${group.failures} failed"
                header.minimumHeight = dp(48)
                header.setOnClickListener { showSteps(!isExpanded) }
                header.isFocusable = false
                header.importantForAccessibility = IMPORTANT_FOR_ACCESSIBILITY_NO
            }
            addView(header, WRAP, WRAP)
            detail.background = surface(p.surface, 9, p.line)
            detail.inset(10, 8, 8)
            if (group.calls.isNotEmpty()) showSteps(expanded)
        }
    }

    fun showSteps(open: Boolean) {
        if (group.calls.isEmpty()) return
        ViewCompat.setStateDescription(toggle, if (open) "Expanded" else "Collapsed")
        if (open == isExpanded) return
        isExpanded = open
        arrow.rotation = if (open) 90f else 0f
        if (open) addView(steps, LayoutParams(FULL, WRAP).apply { topMargin = ui.dp(4); bottomMargin = ui.dp(4) })
        else {
            select(-1)
            removeView(steps)
        }
        onExpansionChanged(open)
    }

    private fun inspectFailure() {
        showSteps(true)
        val failures = group.calls.indices.filter { group.calls[it].status == "failed" }
        val current = failures.indexOf(selected)
        select(if (current == 0 && failures.size == 1) -1 else failures[(current + 1) % failures.size])
    }

    private fun step(index: Int, call: ChatActivity) = with(ui) {
        val color = when (call.status) {
            "failed" -> p.danger
            "running" -> p.ink
            else -> p.muted
        }
        val title = call.title.removePrefix("edzet_").replaceFirst(Regex("^get_"), "read_")
            .replace('_', ' ').replaceFirstChar { it.uppercase() }
        row().apply {
            minimumHeight = dp(30)
            inset(8, 2, 2)
            background = stepBackground(call, false)
            foreground = feedback()
            addView(when (call.status) {
                "running" -> chatSpinner()
                "failed" -> icon(R.drawable.activity_x, color, 13)
                "cancelled" -> icon(R.drawable.ic_error, color, 13)
                else -> icon(R.drawable.activity_check, color, 13)
            })
            addView(text(title, TypeScale.BodySmall, color, 1).apply { setPadding(dp(4), 0, 0, 0) })
            contentDescription = "${index + 1} of ${group.calls.size}, ${call.heading}"
            isFocusable = true
            setOnClickListener {
                // Only catalog labels and normalized status are safe for inspection.
                SheetHost(ctx).open("Tool call ${index + 1} of ${group.calls.size}",
                    text(call.heading, TypeScale.BodyLarge, color).apply { setTextIsSelectable(true) })
            }
        }
    }

    private fun stepBackground(call: ChatActivity, active: Boolean) = with(ui) {
        val tint = if (call.status == "failed") ColorUtils.setAlphaComponent(p.danger, 26)
            else if (active) p.accentTint else p.surface
        surface(tint, 9, if (active) p.accent else Color.TRANSPARENT)
    }

    private fun select(index: Int) = with(ui) {
        if (selected >= 0) steps.getChildAt(selected).apply {
            background = stepBackground(group.calls[selected], false)
            isSelected = false
        }
        selected = index
        removeView(detail)
        if (index >= 0) {
            val call = group.calls[index]
            steps.getChildAt(index).apply {
                background = stepBackground(call, true)
                isSelected = true
            }
            // parseActivity accepts only catalog names. Never interpolate wire summaries or arguments.
            detail.removeAllViews()
            detail.label(call.heading, TypeScale.BodySmall, if (call.status == "failed") p.danger else p.ink)
                .setTextIsSelectable(true)
            detail.accessibilityLiveRegion = ACCESSIBILITY_LIVE_REGION_POLITE
            addView(detail, LayoutParams(FULL, WRAP).apply { topMargin = dp(4) })
        }
    }
}

internal class QueuedMessagesView(
    context: Context,
    private val onSteer: (Queued) -> Unit,
    private val onRemove: (Queued) -> Unit,
) : LinearLayout(context) {
    private val ui = StudioUi(context)
    private val bar = ui.row()
    private val title = ui.text("", TypeScale.LabelLarge)
    private val arrow = ui.icon(R.drawable.activity_chevron_right, ui.p.muted, 15)
    private val drafts = ui.column()
    private val list = object : ScrollView(context) {
        override fun onMeasure(widthMeasureSpec: Int, heightMeasureSpec: Int) {
            val cap = minOf(ui.dp(160), MeasureSpec.getSize(heightMeasureSpec)
                .takeUnless { MeasureSpec.getMode(heightMeasureSpec) == MeasureSpec.UNSPECIFIED } ?: Int.MAX_VALUE)
            super.onMeasure(widthMeasureSpec, MeasureSpec.makeMeasureSpec(cap, MeasureSpec.AT_MOST))
        }
    }
    var expanded = false
        set(value) {
            field = value
            if (value && list.parent == null) addView(list, FULL, WRAP)
            if (!value) removeView(list)
            arrow.rotation = if (value) 270f else 90f
            ViewCompat.setStateDescription(bar, if (value) "Expanded" else "Collapsed")
        }

    init {
        orientation = VERTICAL
        layoutDirection = LAYOUT_DIRECTION_LTR
        visibility = GONE
        with(ui) {
            background = surface(p.surface, 12, p.line)
            bar.apply {
                minimumHeight = dp(44)
                inset(12)
                isFocusable = true
                foreground = feedback()
                addView(icon(R.drawable.ic_list_ordered, p.muted, 16))
                title.setPadding(dp(8), 0, 0, 0)
                fill(title)
                addView(arrow)
                setOnClickListener { expanded = !expanded }
            }
            addView(bar, FULL, WRAP)
            list.addView(drafts, FULL, WRAP)
            expanded = false
        }
    }

    private var boundItems = emptyList<Queued>()
    private var boundRunning = false
    private var boundEnabled = true
    fun bind(items: List<Queued>, running: Boolean) = bind(items, running, true)

    fun bind(items: List<Queued>, running: Boolean, enabled: Boolean) = with(ui) {
        if (items == boundItems && running == boundRunning && enabled == boundEnabled) return@with
        boundEnabled = enabled
        boundItems = items
        boundRunning = running
        if (items.isEmpty()) expanded = false
        visibility = if (items.isEmpty()) GONE else VISIBLE
        title.text = "Queued · ${items.size}"
        bar.contentDescription = title.text
        drafts.removeAllViews()
        items.forEachIndexed { index, draft ->
            drafts.addView(View(ctx).apply { setBackgroundColor(p.line) }, FULL, dp(1))
            drafts.addView(row().apply {
                minimumHeight = dp(44)
                setPadding(dp(12), dp(3), dp(4), dp(3))
                addView(text("${index + 1}", TypeScale.LabelLarge, p.muted).apply {
                    fontFeatureSettings = "tnum"
                    setPadding(0, 0, dp(9), 0)
                })
                fill(text(draft.text, TypeScale.BodySmall, p.ink, 1))
                fun action(button: TextView) {
                    button.isEnabled = enabled
                    button.alpha = if (enabled) 1f else .55f
                    addView(button)
                }
                if (running) action(actionWithIcon("Steer now", R.drawable.ic_zap, 15, p.accent, p.accentTint) {
                    onSteer(draft)
                })
                action(chatAction("Remove", p.muted, Color.TRANSPARENT) { onRemove(draft) })
            }, FULL, WRAP)
        }
    }
}

internal class ActiveRunActionsView(
    context: Context,
    onQueue: () -> Unit,
    onSteer: () -> Unit,
) : LinearLayout(context) {
    private val queue: TextView
    private val steer: TextView

    init {
        layoutDirection = LAYOUT_DIRECTION_LTR
        gravity = Gravity.END or Gravity.CENTER_VERTICAL
        visibility = GONE
        with(StudioUi(context)) {
            queue = actionWithIcon("Queue", R.drawable.ic_list_plus, 17, p.ink, p.surface, p.line, onQueue)
            addView(queue)
            addView(View(ctx), dp(8), 1)
            steer = actionWithIcon("Steer now", R.drawable.ic_zap, 15, p.accent, p.surface, p.line, onSteer)
            addView(steer)
        }
    }

    fun bind(running: Boolean, ready: Boolean) = bind(running, ready, ready)

    fun bind(running: Boolean, canQueue: Boolean, canSteer: Boolean) {
        visibility = if (running) VISIBLE else GONE
        queue.isEnabled = running && canQueue
        steer.isEnabled = running && canSteer
        queue.alpha = if (queue.isEnabled) 1f else .55f
        steer.alpha = if (steer.isEnabled) 1f else .55f
    }
}

internal class ScheduledFollowupView(
    context: Context, followUp: FollowUp, onCancel: (FollowUp) -> Unit,
) : LinearLayout(context) {
    init {
        orientation = VERTICAL
        layoutDirection = LAYOUT_DIRECTION_LTR
        with(StudioUi(context)) {
            background = surface(p.paper, 12, p.line)
            inset(12, 12, 12)
            val whenDue = try {
                val pattern = if (DateFormat.is24HourFormat(ctx)) "MMMdHm" else "MMMdhm"
                val locale = resources.configuration.locales[0]
                val formatter = DateTimeFormatter.ofPattern(DateFormat.getBestDateTimePattern(locale, pattern), locale)
                formatter.withZone(ZoneId.systemDefault()).format(Instant.parse(followUp.dueAt))
            } catch (_: DateTimeParseException) {
                "Time unavailable"
            }
            addView(row().apply {
                addView(icon(R.drawable.project_card_clock, p.accent, 18))
                fill(column().apply {
                    inset(8)
                    label("Scheduled follow-up", TypeScale.TitleMedium).textSize = EdzetUi.FS_CONTROL
                    label(if (followUp.paused) "Paused · $whenDue" else whenDue, TypeScale.BodySmall, p.muted)
                })
                addView(chatAction("Cancel", p.muted, p.surface, p.line) { onCancel(followUp) }.apply {
                    contentDescription = "Cancel scheduled follow-up"
                })
            }, FULL, WRAP)
            space(8)
            label(followUp.title, TypeScale.BodyMedium, p.ink, 3)
            space(8)
            label("Runs when Edzet is open and this chat is idle.", TypeScale.BodySmall, p.muted)
        }
    }
}

internal class FollowToastView(
    context: Context,
    title: String,
    onOpen: () -> Unit,
    onDismiss: () -> Unit,
    created: Boolean = false,
    fileIcon: Int = R.drawable.tree_file_text,
) : LinearLayout(context) {
    private val dismiss = {
        visibility = GONE
        onDismiss()
    }

    init {
        layoutDirection = LAYOUT_DIRECTION_LTR
        gravity = Gravity.CENTER_VERTICAL
        isBaselineAligned = false
        accessibilityLiveRegion = ACCESSIBILITY_LIVE_REGION_POLITE
        with(StudioUi(context)) {
            layoutParams = LayoutParams(FULL, WRAP).apply { leftMargin = dp(16); rightMargin = dp(16) }
            background = surface(p.elevated, 12, p.bezel)
            elevation = dp(4).toFloat()
            setPadding(dp(12), dp(4), dp(4), dp(4))
            addView(icon(fileIcon, p.aiTeal, 18))
            val name = title.trim().ifBlank { "Untitled" }
            val action = if (created) "created" else "updated"
            fill(text("AI $action \u2068$name\u2069", TypeScale.BodyMedium, p.ink, 1).apply {
                textSize = EdzetUi.FS_CONTROL
                setPadding(dp(8), 0, dp(8), 0)
            })
            addView(chatAction("Open", p.onAccent, p.accentSolid, action = onOpen))
            addView(chatIcon(R.drawable.history_close, "Dismiss", action = dismiss))
        }
    }

    override fun dispatchKeyEvent(event: KeyEvent): Boolean {
        if (event.keyCode != KeyEvent.KEYCODE_ESCAPE) return super.dispatchKeyEvent(event)
        if (event.action == KeyEvent.ACTION_UP) dismiss()
        return true
    }
}
