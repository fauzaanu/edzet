package com.edzet.remote

import android.animation.ValueAnimator
import android.content.Context
import android.graphics.Canvas
import android.graphics.Paint
import android.graphics.Typeface
import android.transition.ChangeBounds
import android.transition.TransitionManager
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import androidx.core.graphics.ColorUtils
import androidx.core.view.doOnLayout
import org.json.JSONObject
import java.text.DateFormat
import java.time.Instant
import java.util.Date
import kotlin.math.roundToInt

internal data class UsageWindowModel(
    val period: String,
    val leftPercent: Int,
    val group: String = "",
    val resetAt: String = "",
    val paused: Boolean = false,
) {
    val percent get() = leftPercent.coerceIn(0, 100)
}

internal data class UsageEntryModel(
    val harness: String,
    val label: String,
    val available: Boolean,
    val observedAt: String = "",
    val permissionsUnavailable: Boolean = false,
    val quota: List<UsageWindowModel> = emptyList(),
) {
    val provider get() = if (harness == "agy") "antigravity" else harness
    val name get() = when (provider) {
        "codex" -> "Codex"
        "antigravity" -> "Antigravity"
        else -> label.ifBlank { harness }
    }
    val unavailable get() = when {
        permissionsUnavailable -> "Permissions unavailable"
        !available || quota.isEmpty() -> "Unavailable"
        else -> null
    }

    companion object {
        fun parse(reply: JSONObject): List<UsageEntryModel> = reply.objects("entries").map { entry ->
            UsageEntryModel(
                harness = entry.optString("harness"),
                label = entry.optString("label"),
                available = entry.optBoolean("available"),
                observedAt = entry.optString("observedAt"),
                permissionsUnavailable = entry.optBoolean("permissionsUnavailable"),
                quota = entry.objects("quota").mapNotNull { window ->
                    val paused = window.optBoolean("paused")
                    val left = window.optDouble("leftPercent")
                    if (!paused && !left.isFinite()) return@mapNotNull null
                    UsageWindowModel(
                        period = window.optString("period"),
                        leftPercent = if (left.isFinite()) left.coerceIn(0.0, 100.0).roundToInt() else 0,
                        group = window.optString("group"),
                        resetAt = window.optString("resetAt"),
                        paused = paused,
                    )
                },
            )
        }
    }
}

// Group before filtering so ties preserve the CLI's order even when a group's first window is paused.
internal fun bindingQuota(entry: UsageEntryModel): UsageWindowModel? =
    entry.quota.groupBy { it.group }.values.mapNotNull { windows ->
        windows.filterNot { it.paused }.minByOrNull { it.leftPercent }
    }.maxByOrNull { it.leftPercent } ?: entry.quota.firstOrNull()

internal enum class QuotaTone { Healthy, Warn, Danger, None }

internal fun quotaTone(window: UsageWindowModel): QuotaTone = when {
    window.paused -> QuotaTone.None
    window.percent <= 10 -> QuotaTone.Danger
    window.percent <= 25 -> QuotaTone.Warn
    else -> QuotaTone.Healthy
}

private fun Palette.tone(window: UsageWindowModel) = when (quotaTone(window)) {
    QuotaTone.Healthy -> accent
    QuotaTone.Warn -> warning
    QuotaTone.Danger -> danger
    QuotaTone.None -> muted
}

private fun String.instantMillis() = runCatching { Instant.parse(this).toEpochMilli() }.getOrNull()

internal fun usageCountdown(resetAt: Long, now: Long): String {
    val minutes = ((resetAt - now) / 60_000.0).roundToInt().coerceAtLeast(0)
    return when {
        minutes < 60 -> "${minutes}m"
        minutes < 1440 -> "${minutes / 60}h ${minutes % 60}m"
        else -> "${minutes / 1440}d ${minutes / 60 % 24}h"
    }
}

internal class QuotaRingView(context: Context, private val window: UsageWindowModel) : View(context) {
    private val p = Palette.of(context)
    private val paint = Paint(Paint.ANTI_ALIAS_FLAG).apply { style = Paint.Style.STROKE }

    override fun onDraw(canvas: Canvas) {
        // Desktop's 16-unit viewBox has a radius of 6 and a 2.5-unit butt-capped stroke.
        val unit = minOf(width, height) / 16f
        val r = unit * 6
        val x = width / 2f
        val y = height / 2f
        paint.strokeWidth = unit * 2.5f
        paint.color = p.bezel
        canvas.drawCircle(x, y, r, paint)
        if (window.paused || window.percent == 0) return
        paint.color = p.tone(window)
        canvas.drawArc(x - r, y - r, x + r, y + r, -90f, window.percent * 3.6f, false, paint)
    }
}

internal class QuotaMeterBarView(context: Context, private val window: UsageWindowModel) : View(context) {
    private val p = Palette.of(context)
    private val paint = Paint(Paint.ANTI_ALIAS_FLAG)

    override fun onDraw(canvas: Canvas) {
        val r = height / 2f
        paint.color = ColorUtils.setAlphaComponent(p.ink, 26)
        canvas.drawRoundRect(0f, 0f, width.toFloat(), height.toFloat(), r, r, paint)
        if (window.paused || window.percent == 0) return
        val length = width * (window.percent / 100f)
        val start = if (layoutDirection == LAYOUT_DIRECTION_RTL) width - length else 0f
        paint.color = p.tone(window)
        canvas.drawRoundRect(start, 0f, start + length, height.toFloat(), r, r, paint)
    }
}

/** Add with MATCH_PARENT / WRAP_CONTENT below the weighted Files list. The host owns requests. */
internal class UsageFooterView(context: Context, private val refresh: () -> Unit) : LinearLayout(context) {
    private val ui = StudioUi(context)
    private val p = ui.p
    private var entries = emptyList<UsageEntryModel>()
    private var loading = true
    private var failed = false
    private var expanded = false
    private val resets = mutableMapOf<TextView, Long>()
    private var now = System.currentTimeMillis()

    private val title = caption("Usage", 12f, p.muted, 500)
    private val chevron = ui.icon(R.drawable.project_card_chevron_down, p.muted, 15)
    private val reload = ui.historyAction(R.drawable.ic_refresh, "Refresh usage", refresh, 16)
    private val trigger = with(ui) {
        row().apply {
            minimumHeight = dp(28)
            inset(6)
            foreground = feedback()
            isFocusable = true
            fill(title)
            addView(chevron)
            setOnClickListener { setExpanded(!expanded) }
        }
    }
    private val body = ui.column()
    private val scroll = object : ScrollView(context) {
        override fun onMeasure(widthMeasureSpec: Int, heightMeasureSpec: Int) {
            val screen = resources.configuration.screenHeightDp
            val cap = if (expanded) ui.dp(screen * 52 / 100)
                else maxOf(3 * ui.dp(26) + 2 * ui.dp(UI_ROW_GAP_COMPACT), ui.dp(screen * 26 / 100))
            val limit = if (MeasureSpec.getMode(heightMeasureSpec) == MeasureSpec.UNSPECIFIED) cap
                else minOf(cap, MeasureSpec.getSize(heightMeasureSpec))
            super.onMeasure(widthMeasureSpec, MeasureSpec.makeMeasureSpec(limit, MeasureSpec.AT_MOST))
        }
    }.apply {
        overScrollMode = OVER_SCROLL_IF_CONTENT_SCROLLS
        addView(body, FULL, WRAP)
    }

    init {
        orientation = VERTICAL
        setBackgroundColor(p.chrome)
        with(ui) {
            addView(View(ctx).apply { setBackgroundColor(p.line) }, FULL, dp(1))
            val panel = column().apply {
                background = surface(p.paper, 10)
                inset(0, 2, 2)
                addView(row().apply { fill(trigger); addView(reload) }, FULL, WRAP)
                addView(scroll, FULL, WRAP)
            }
            addView(panel, LayoutParams(FULL, WRAP).apply { setMargins(dp(6), dp(6), dp(6), dp(6)) })
        }
        rebuild()
    }

    fun render(reply: JSONObject, nowMillis: Long = System.currentTimeMillis()) {
        if (!reply.optBoolean("ok", true)) failed()
        else render(UsageEntryModel.parse(reply), nowMillis)
    }

    fun render(entries: List<UsageEntryModel>, nowMillis: Long = System.currentTimeMillis()) {
        this.entries = entries
        now = nowMillis
        loading = false
        failed = false
        rebuild()
    }

    fun loading() {
        loading = true
        failed = false
        rebuild()
    }

    fun failed() {
        loading = false
        failed = true
        rebuild()
    }

    fun tick(nowMillis: Long) {
        now = nowMillis
        resets.forEach { (label, at) ->
            val next = usageCountdown(at, now)
            if (label.text != next) {
                label.text = next
                label.contentDescription = "Resets in $next"
            }
        }
    }

    fun setExpanded(value: Boolean) {
        if (expanded == value) return
        if (isLaidOut && isAttachedToWindow && ValueAnimator.areAnimatorsEnabled()) {
            (parent as? ViewGroup)?.let { root ->
                TransitionManager.beginDelayedTransition(root, ChangeBounds().apply {
                    duration = 180
                    addTarget(this@UsageFooterView)
                })
            }
        }
        expanded = value
        scroll.scrollTo(0, 0)
        rebuild()
    }

    private fun rebuild() = with(ui) {
        title.textSize = if (expanded) 13.5f else 12f
        title.typeface = Typeface.create(Typeface.DEFAULT, if (expanded) 600 else 500, false)
        title.setTextColor(if (expanded) p.ink else p.muted)
        trigger.contentDescription = if (expanded) "Collapse usage" else "Expand usage"
        trigger.minimumHeight = dp(if (expanded) 48 else 28)
        chevron.rotation = if (expanded) 0f else 180f
        reload.visibility = if (expanded) VISIBLE else GONE
        reload.isEnabled = !loading
        reload.alpha = if (loading) .45f else 1f
        resets.clear()
        body.removeAllViews()
        if (failed || loading || entries.isEmpty()) {
            val status = when {
                failed -> "Couldn’t load usage"
                loading -> "Checking usage…"
                else -> "Usage unavailable"
            }
            body.addView(row().apply {
                inset(6)
                minimumHeight = dp(28)
                accessibilityLiveRegion = ACCESSIBILITY_LIVE_REGION_POLITE
                fill(caption(status, 12f, p.muted))
                if (failed) addView(button("Retry", 0, ButtonKind.Quiet, refresh))
            }, FULL, WRAP)
        }
        entries.forEachIndexed { index, entry ->
            if (expanded) {
                if (index > 0) body.space(7)
                body.addView(section(entry), LayoutParams(FULL, WRAP).apply {
                    marginStart = dp(6)
                    marginEnd = dp(6)
                })
            } else body.addView(summary(entry), body.rowParams(UI_ROW_GAP_COMPACT))
        }
        if (expanded) body.space(4)
    }

    private fun caption(value: String, size: Float, color: Int, weight: Int = 400, lines: Int = 1) =
        ui.text(value, TypeScale.BodySmall, color, lines).apply {
            textSize = size
            typeface = Typeface.create(Typeface.DEFAULT, weight, false)
            includeFontPadding = false
            fontFeatureSettings = "'tnum'"
        }

    private fun resetLabel(window: UsageWindowModel, pill: Boolean): TextView? = with(ui) {
        val at = window.resetAt.instantMillis() ?: return null
        caption(usageCountdown(at, now), 11f, p.muted).apply {
            contentDescription = "Resets in $text"
            val size = dp(if (pill) 11 else 10)
            val arrow = ctx.getDrawable(R.drawable.ic_rotate_cw)!!.mutate().apply {
                setTint(p.muted)
                setBounds(0, 0, size, size)
            }
            setCompoundDrawablesRelative(arrow, null, null, null)
            compoundDrawablePadding = dp(3)
            if (pill) {
                background = surface(p.paper, 12)
                gravity = Gravity.CENTER
                textAlignment = TEXT_ALIGNMENT_CENTER
                setPadding(dp(10), dp(3), dp(10), dp(3))
            }
            resets[this] = at
        }
    }

    private fun summary(entry: UsageEntryModel) = with(ui) {
        row().apply {
            minimumHeight = dp(26)
            inset(6)
            foreground = feedback()
            isFocusable = true
            addView(providerIcon(entry.provider, 14, tint = p.ink))
            addView(View(ctx), dp(6), 1)
            fill(caption(entry.name, 12.5f, p.ink).apply { setPaddingRelative(0, 0, dp(6), 0) })
            val window = bindingQuota(entry)
            if (entry.unavailable != null || window == null) {
                addView(caption(entry.unavailable ?: "Unavailable", 11.5f, p.muted))
            } else {
                addView(caption(window.period, 11.5f, p.muted).apply { maxWidth = dp(72) })
                if (!window.paused) {
                    resetLabel(window, false)?.let {
                        addView(View(ctx), dp(8), 1)
                        addView(it)
                    }
                    addView(View(ctx), dp(10), 1)
                    addView(QuotaRingView(ctx, window), dp(14), dp(14))
                }
                val value = if (window.paused) "—" else "${window.percent}%"
                addView(caption(value, 12f, p.tone(window), 600).apply {
                    minWidth = dp(34)
                    textAlignment = TEXT_ALIGNMENT_VIEW_END
                    setPaddingRelative(dp(5), 0, 0, 0)
                })
            }
            setOnClickListener {
                setExpanded(true)
                trigger.requestFocus()
                scroll.doOnLayout {
                    val section = body.findViewWithTag<View>(entry) ?: return@doOnLayout
                    if (section.bottom > scroll.height) scroll.scrollTo(0, section.top)
                }
            }
        }
    }

    private fun section(entry: UsageEntryModel) = with(ui) {
        column().apply {
            tag = entry
            inset(10, 9, 15)
            background = surface(p.surface, 8, p.line)
            addView(row().apply {
                addView(providerIcon(entry.provider, 16, tint = p.ink))
                addView(View(ctx), dp(6), 1)
                fill(caption(entry.name, 13f, p.ink, 600, 2))
            }, FULL, WRAP)
            val unavailable = entry.unavailable
            if (unavailable != null) {
                space(7)
                addView(caption(unavailable, 12f, p.muted), FULL, WRAP)
            } else {
                for ((group, windows) in entry.quota.groupBy { it.group }) {
                    for (window in windows) {
                        space(9)
                        val label = listOf(group, window.period).filter(String::isNotBlank).joinToString(" · ")
                        val value = if (window.paused) "Paused" else "${window.percent}% left"
                        addView(row().apply {
                            fill(caption(label, 12f, p.muted, lines = 2))
                            addView(View(ctx), dp(8), 1)
                            addView(caption(value, 12f, p.tone(window), 600))
                            resetLabel(window, true)?.let {
                                addView(View(ctx), dp(8), 1)
                                addView(it)
                            }
                        }, FULL, WRAP)
                        space(6)
                        addView(QuotaMeterBarView(ctx, window), FULL, dp(5))
                    }
                }
                if (entry.harness == "claude") entry.observedAt.instantMillis()?.let { at ->
                    val date = DateFormat.getDateTimeInstance(DateFormat.MEDIUM, DateFormat.SHORT).format(Date(at))
                    space(8)
                    addView(caption("As of last Claude run · $date", 11f, p.muted, lines = 2))
                }
            }
        }
    }
}
