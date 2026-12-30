package com.edzet.remote

import android.content.Context
import android.graphics.Color
import android.graphics.Typeface
import android.graphics.drawable.InsetDrawable
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.widget.FrameLayout
import android.widget.HorizontalScrollView
import android.widget.LinearLayout
import android.widget.TextView
import androidx.core.graphics.ColorUtils
import androidx.core.view.doOnLayout
import androidx.recyclerview.widget.LinearLayoutManager
import androidx.recyclerview.widget.PagerSnapHelper
import androidx.recyclerview.widget.RecyclerView
import kotlin.math.roundToInt

private fun StudioUi.rule() = View(ctx).apply { setBackgroundColor(p.line) }

private fun StudioUi.readerLabel(value: String, padding: Int = 10) =
    text(value, TypeScale.LabelLarge, lines = 1).apply {
        gravity = Gravity.CENTER
        textAlignment = View.TEXT_ALIGNMENT_CENTER
        textSize = EdzetUi.FS_13
        includeFontPadding = false
        fontFeatureSettings = "tnum"
        setPadding(dp(padding), 0, dp(padding), 0)
    }

private fun StudioUi.control(view: View, label: String, action: () -> Unit) {
    view.contentDescription = label
    view.tooltipText = label
    view.isFocusable = true
    view.foreground = InsetDrawable(feedback(), 0, dp(6), 0, dp(6))
    view.setOnClickListener {
        if (it.isAttachedToWindow && it.isEnabled) {
            tapHaptic(it)
            action()
        }
    }
}

internal class ReaderTopBarView(
    context: Context,
    private val title: String,
    private val type: ProjectFileType,
    onBack: () -> Unit,
    onQuickSwitch: () -> Unit,
    onRefresh: () -> Unit,
    onOpenDesktop: () -> Unit,
    onChat: () -> Unit,
    saved: Boolean = true,
    stale: Boolean = false,
    symbol: Int = type.symbol,
    onLiveBrowser: (() -> Unit)? = null,
) : LinearLayout(context) {
    private val ui = StudioUi(context)
    private val check = ui.icon(R.drawable.ic_check, ui.p.quiet, 14)
    private val banner = ui.readerLabel("New version saved · Refresh")
    private val heading = ui.row()
    private val desktop = ui.workspaceTool(R.drawable.ic_monitor, "Open on Desktop", onOpenDesktop)

    fun busy(value: Boolean) {
        desktop.isEnabled = !value
        desktop.alpha = if (value) .54f else 1f
    }

    init {
        orientation = VERTICAL
        layoutDirection = LAYOUT_DIRECTION_LTR
        with(ui) {
            setBackgroundColor(p.chrome)
            heading.apply {
                background = InsetDrawable(surface(p.surface, 16), 0, dp(7), 0, dp(7))
                inset(10)
                control(this, "Quick Switcher", onQuickSwitch)
                addView(icon(symbol, p.accent, 16))
                addView(text(title, TypeScale.BodyMedium, lines = 1).apply {
                    typeface = Typeface.create(Typeface.DEFAULT, 600, false)
                    setPadding(dp(6), 0, dp(6), 0)
                }, LayoutParams(WRAP, WRAP, 1f))
                addView(check)
                addView(icon(R.drawable.ic_down, p.muted, 15).apply {
                    (layoutParams as LayoutParams).marginStart = dp(3)
                })
            }
            addView(row().apply {
                addView(workspaceTool(R.drawable.ic_back, "Back", onBack))
                addView(FrameLayout(ctx).apply {
                    addView(heading, FrameLayout.LayoutParams(WRAP, FULL, Gravity.CENTER))
                }, LayoutParams(0, FULL, 1f))
                addView(workspaceTool(R.drawable.ic_refresh, "Refresh", onRefresh))
                if (onLiveBrowser != null) addView(workspaceTool(R.drawable.tree_globe, "Live browser", onLiveBrowser))
                else addView(desktop)
                addView(workspaceTool(R.drawable.tree_message_square, "Chat", onChat))
            }, FULL, dp(48))
            addView(rule(), FULL, dp(1))
            addView(banner.apply {
                setTextColor(p.accent)
                setBackgroundColor(p.accentTint)
                accessibilityLiveRegion = ACCESSIBILITY_LIVE_REGION_POLITE
                control(this, text.toString(), onRefresh)
            }, FULL, dp(36))
        }
        showStatus(saved, stale)
    }

    fun showStatus(saved: Boolean, stale: Boolean) {
        check.visibility = if (saved) VISIBLE else GONE
        banner.visibility = if (stale) VISIBLE else GONE
        heading.contentDescription = "${type.label}, $title${if (saved) ", saved" else ""}, Quick Switcher"
    }
}

// Inset only the paint. Each label retains the full-height hit target.
private class ReaderTabs(
    context: Context,
    names: List<String>,
    initial: Int,
    private val sheets: Boolean,
    onSelect: (Int) -> Unit,
) : HorizontalScrollView(context) {
    private val ui = StudioUi(context)
    private val strip = ui.row()
    private var active = -1

    init {
        isHorizontalScrollBarEnabled = false
        addView(strip, WRAP, FULL)
        with(ui) {
            if (!sheets) strip.background = InsetDrawable(surface(p.surface, 9), 0, dp(5), 0, dp(5))
            strip.inset(if (sheets) 8 else 3)
            names.forEachIndexed { index, name ->
                val tab = readerLabel(name, if (sheets) 14 else 12).apply {
                    minWidth = dp(48)
                    maxWidth = dp(224)
                    setTextColor(p.muted)
                    control(this, name) {
                        if (index != active) {
                            select(index)
                            onSelect(index)
                        }
                    }
                }
                strip.addView(tab, WRAP, FULL)
            }
        }
        select(initial)
    }

    fun select(index: Int) = with(ui) {
        if (index == active || index !in 0 until strip.childCount) return@with
        val selected = strip.getChildAt(index)
        for (i in intArrayOf(active, index)) {
            if (i < 0) continue
            val tab = strip.getChildAt(i) as TextView
            val current = i == index
            tab.isSelected = current
            tab.setTextColor(if (!current) p.muted else if (sheets) p.accent else p.ink)
            tab.elevation = if (current) dp(1).toFloat() else 0f
            val gap = dp(7)
            tab.background = if (current) InsetDrawable(
                surface(p.elevated, if (sheets) 9 else 6, p.line), 0, gap, 0, gap
            ) else null
            val pad = dp(if (sheets) 14 else 12)
            tab.setPadding(pad, 0, pad, 0)
            if (sheets && current) {
                tab.foreground = InsetDrawable(surface(p.accent, 1), dp(12), dp(46), dp(12), 0)
            } else tab.foreground = InsetDrawable(feedback(), 0, gap, 0, gap)
        }
        active = index
        doOnLayout {
            if (index == active) scrollTo((selected.left + selected.right - width) / 2, 0)
        }
    }
}

internal class DocumentModeBarView(
    context: Context,
    mode: String,
    metric: String,
    onMode: (String) -> Unit,
    onPageJump: (() -> Unit)? = null,
    modes: List<String> = listOf("pages", "design", "source", "html"),
) : LinearLayout(context) {
    private val ui = StudioUi(context)
    private val counter = ui.readerLabel(metric)

    init {
        orientation = VERTICAL
        layoutDirection = LAYOUT_DIRECTION_LTR
        with(ui) {
            setBackgroundColor(p.chrome)
            addView(rule(), FULL, dp(1))
            addView(row().apply {
                inset(12)
                val names = modes.map { if (it == "html") "HTML" else it.replaceFirstChar(Char::uppercase) }
                addView(ReaderTabs(ctx, names, modes.indexOf(mode), false) {
                    onMode(modes[it])
                }, LayoutParams(0, dp(48), 1f))
                addView(counter.apply {
                    maxWidth = dp(124)
                    minWidth = dp(56)
                    if (onPageJump != null) {
                        background = InsetDrawable(surface(p.elevated, 9, p.line), 0, dp(8), 0, dp(8))
                        setPadding(dp(10), 0, dp(10), 0)
                        control(this, "Go to page", onPageJump)
                    } else setTextColor(p.muted)
                }, LayoutParams(WRAP, dp(48)).apply { marginStart = dp(8) })
            }, FULL, dp(52))
        }
        showMetric(metric)
    }

    fun showMetric(value: String) {
        counter.text = value
        counter.visibility = if (value.isBlank()) GONE else VISIBLE
        if (counter.isClickable) counter.contentDescription = "Go to page, $value"
    }
}

internal class WorkbookHeaderBarView(context: Context) : LinearLayout(context) {
    private val ui = StudioUi(context)
    private val address = ui.readerLabel("")
    private val formula = ui.text("", TypeScale.BodyMedium)
    private val scroll = HorizontalScrollView(context)

    init {
        orientation = VERTICAL
        layoutDirection = LAYOUT_DIRECTION_LTR
        with(ui) {
            setBackgroundColor(p.paper)
            addView(row().apply {
                inset(12)
                addView(address.apply {
                    typeface = Typeface.create(Typeface.MONOSPACE, Typeface.BOLD)
                    background = surface(p.surface, 6)
                    minWidth = dp(54)
                    maxWidth = dp(120)
                }, WRAP, dp(28))
                addView(readerLabel("fx", 0).apply {
                    textSize = EdzetUi.FS_16
                    typeface = Typeface.create(Typeface.SERIF, Typeface.ITALIC)
                    setTextColor(p.muted)
                }, dp(42), FULL)
                addView(rule(), dp(1), dp(20))
                addView(scroll.apply {
                    isHorizontalScrollBarEnabled = false
                    addView(formula.apply {
                        literalText()
                        typeface = Typeface.MONOSPACE
                        textSize = EdzetUi.FS_13
                        gravity = Gravity.CENTER_VERTICAL or Gravity.START
                        setPadding(dp(12), 0, dp(12), 0)
                        setSingleLine()
                        setTextIsSelectable(true)
                    }, WRAP, FULL)
                }, LayoutParams(0, FULL, 1f))
            }, FULL, dp(44))
            addView(rule(), FULL, dp(1))
        }
    }

    fun showFormula(cell: String, content: String) {
        address.text = cell
        formula.text = content
        scroll.scrollTo(0, 0)
    }
}

internal class WorkbookSheetTabsView(
    context: Context,
    names: List<String>,
    activeIndex: Int,
    private val onSelect: (Int) -> Unit,
    onSheetList: (() -> Unit)? = null,
) : LinearLayout(context) {
    private val indices = names.indices
    var selectedTabPosition = activeIndex
        private set
    private val tabs = ReaderTabs(context, names, activeIndex, true, ::select)

    init {
        orientation = VERTICAL
        layoutDirection = LAYOUT_DIRECTION_LTR
        with(StudioUi(context)) {
            setBackgroundColor(p.chrome)
            addView(rule(), FULL, dp(1))
            addView(row().apply {
                addView(tabs, LayoutParams(0, FULL, 1f))
                if (onSheetList != null) {
                    addView(rule(), dp(1), dp(20))
                    addView(workspaceTool(R.drawable.tree_ellipsis, "All sheets", onSheetList))
                }
            }, FULL, dp(48))
        }
    }

    fun select(index: Int) {
        if (index !in indices || index == selectedTabPosition) return
        selectedTabPosition = index
        tabs.select(index)
        onSelect(index)
    }
}

private fun StudioUi.capsule() =
    surface(ColorUtils.setAlphaComponent(p.elevated, 242), 24, p.bezel)

/**
 * The host supplies a fresh preview for each binding, so it owns PDF/image
 * decoding and zoom. Indices are zero-based for all callbacks and methods.
 */
internal class SlideDeckChromeView(
    context: Context,
    private val count: Int,
    initialIndex: Int,
    private val onFit: (Int) -> Unit,
    private val onSelect: (Int) -> Unit,
    private val preview: (index: Int, thumbnail: Boolean) -> View,
) : LinearLayout(context) {
    private val ui = StudioUi(context)
    private val pages = RecyclerView(context)
    private val strip = RecyclerView(context)
    private val thumbnails = LinearLayoutManager(context, RecyclerView.HORIZONTAL, false)
    private val snap = PagerSnapHelper()
    private val counter = ui.readerLabel("", 2)
    private val previous = ui.workspaceTool(R.drawable.activity_chevron_right, "Previous slide") {
        select(index - 1)
    }.apply { scaleX = -1f }
    private val next = ui.workspaceTool(R.drawable.activity_chevron_right, "Next slide") {
        select(index + 1)
    }
    private var index = -1

    init {
        require(initialIndex in 0 until count)
        orientation = VERTICAL
        layoutDirection = LAYOUT_DIRECTION_LTR
        gravity = Gravity.CENTER_HORIZONTAL
        with(ui) {
            setBackgroundColor(p.frame)
            pages.layoutManager = LinearLayoutManager(ctx, RecyclerView.HORIZONTAL, false)
            pages.adapter = Slides(false)
            snap.attachToRecyclerView(pages)
            pages.addOnScrollListener(object : RecyclerView.OnScrollListener() {
                override fun onScrollStateChanged(recyclerView: RecyclerView, newState: Int) {
                    if (newState != RecyclerView.SCROLL_STATE_IDLE) return
                    val current = snap.findSnapView(pages.layoutManager) ?: return
                    activate(pages.getChildAdapterPosition(current))
                }
            })
            fill(pages)
            addView(row().apply {
                background = capsule()
                elevation = dp(6).toFloat()
                inset(4)
                addView(previous)
                addView(counter.apply {
                    accessibilityLiveRegion = ACCESSIBILITY_LIVE_REGION_POLITE
                }, WRAP, FULL)
                addView(next)
                addView(rule(), dp(1), dp(18))
                addView(readerLabel("Fit", 13).apply {
                    background = InsetDrawable(surface(p.surface, 17), 0, dp(7), 0, dp(7))
                    setPadding(dp(13), 0, dp(13), 0)
                    minWidth = dp(48)
                    control(this, "Fit slide to view") { onFit(index) }
                }, LayoutParams(WRAP, FULL).apply {
                    marginStart = dp(8)
                    marginEnd = dp(4)
                })
            }, WRAP, dp(48))
            space(16)
            addView(rule(), FULL, dp(1))
            strip.apply {
                layoutManager = thumbnails
                itemAnimator = null
                adapter = Slides(true)
                setPadding(dp(8), 0, dp(8), 0)
                clipToPadding = false
                setBackgroundColor(p.chrome)
            }
            addView(strip, FULL, dp(80))
        }
        select(initialIndex)
    }

    fun select(position: Int) {
        if (position !in 0 until count) return
        pages.scrollToPosition(position)
        activate(position)
    }

    private fun activate(position: Int) {
        if (position == index || position !in 0 until count) return
        val old = index
        index = position
        counter.text = "Slide ${position + 1} / $count"
        previous.isEnabled = position > 0
        next.isEnabled = position + 1 < count
        previous.alpha = if (previous.isEnabled) 1f else .35f
        next.alpha = if (next.isEnabled) 1f else .35f
        if (old >= 0) {
            strip.adapter?.notifyItemChanged(old, true)
            strip.adapter?.notifyItemChanged(index, true)
        }
        // Keep the preceding slide in view, including during the first layout.
        val offset = if (strip.width == 0) ui.dp(108) else (strip.width - ui.dp(124)) / 2
        thumbnails.scrollToPositionWithOffset(position, offset.coerceAtLeast(0))
        if (old >= 0) onSelect(position)
    }

    private class Slide(val card: FrameLayout, host: FrameLayout) : RecyclerView.ViewHolder(host)

    private inner class Slides(private val small: Boolean) : RecyclerView.Adapter<Slide>() {
        override fun getItemCount() = count

        override fun onCreateViewHolder(parent: ViewGroup, viewType: Int) = with(ui) {
            val card = object : FrameLayout(ctx) {
                override fun onMeasure(widthMeasureSpec: Int, heightMeasureSpec: Int) {
                    val w = minOf(MeasureSpec.getSize(widthMeasureSpec),
                        (MeasureSpec.getSize(heightMeasureSpec) * 16f / 9).roundToInt())
                    super.onMeasure(MeasureSpec.makeMeasureSpec(w, MeasureSpec.EXACTLY),
                        MeasureSpec.makeMeasureSpec((w * 9f / 16).roundToInt(), MeasureSpec.EXACTLY))
                }
            }.apply {
                background = surface(p.paper, if (small) 6 else 8)
                clipToOutline = true
                if (small) {
                    isFocusable = true
                } else {
                    elevation = dp(4).toFloat()
                    foreground = surface(Color.TRANSPARENT, 8, p.bezel)
                }
            }
            val host = FrameLayout(ctx).apply {
                layoutParams = RecyclerView.LayoutParams(if (small) dp(108) else FULL, FULL)
                val gap = dp(if (small) 4 else 14)
                setPadding(gap, gap, gap, gap)
                addView(card, FrameLayout.LayoutParams(FULL, if (small) dp(56) else FULL, Gravity.CENTER))
            }
            Slide(card, host)
        }

        override fun onBindViewHolder(holder: Slide, position: Int) = with(ui) {
            holder.card.apply {
                removeAllViews()
                addView(preview(position, small), FULL, FULL)
                if (small) {
                    contentDescription = "Slide ${position + 1}"
                    setOnClickListener { select(position) }
                    addView(readerLabel((position + 1).toString(), 4).apply {
                        textSize = EdzetUi.FS_10
                        minWidth = dp(17)
                        setTextColor(p.paper)
                        background = surface(ColorUtils.setAlphaComponent(p.ink, 201), EdzetUi.RADIUS_PAPER)
                    }, FrameLayout.LayoutParams(WRAP, dp(16), Gravity.BOTTOM or Gravity.START).apply {
                        marginStart = dp(4)
                        bottomMargin = dp(4)
                    })
                    highlight(holder, position)
                }
            }
            Unit
        }

        override fun onBindViewHolder(holder: Slide, position: Int, payloads: MutableList<Any>) {
            if (payloads.isEmpty()) onBindViewHolder(holder, position) else highlight(holder, position)
        }

        private fun highlight(holder: Slide, position: Int) = with(ui) {
            holder.card.isSelected = position == index
            holder.card.foreground = surface(Color.TRANSPARENT, 6, p.bezel).apply {
                if (position == index) setStroke(dp(2), p.accent)
            }
        }
    }
}

internal class CanvasPillToolbarView(
    context: Context,
    onZoomOut: () -> Unit,
    onResetZoom: () -> Unit,
    onZoomIn: () -> Unit,
    onFit: () -> Unit,
    onOutline: () -> Unit,
    onAddNote: (() -> Unit)? = null,
) : HorizontalScrollView(context) {
    private val ui = StudioUi(context)
    private val readout = ui.readerLabel("100%", 4)
    private var note: TextView? = null
    private val outline = ui.readerLabel("Outline", 12)
    private val compactOutline = ui.workspaceTool(R.drawable.tree_list_filter, "Canvas outline", onOutline)

    init {
        layoutDirection = LAYOUT_DIRECTION_LTR
        isHorizontalScrollBarEnabled = false
        with(ui) {
            background = capsule()
            clipToOutline = true
            elevation = dp(6).toFloat()
            addView(row().apply {
                inset(6)
                fun action(label: String, description: String, tap: () -> Unit) =
                    readerLabel(label, 12).apply {
                        minWidth = dp(48)
                        control(this, description, tap)
                        addView(this, WRAP, FULL)
                    }
                action("−", "Zoom out", onZoomOut).textSize = EdzetUi.FS_20
                addView(readout.apply {
                    minWidth = dp(48)
                    control(this, "Reset zoom to 100%", onResetZoom)
                }, WRAP, FULL)
                action("+", "Zoom in", onZoomIn).textSize = EdzetUi.FS_20
                addView(rule(), dp(1), dp(18))
                action("Fit", "Fit canvas to view", onFit)
                control(outline, "Canvas outline", onOutline)
                addView(outline, WRAP, FULL)
                addView(compactOutline)
                if (onAddNote != null) {
                    note = action("+ Note", "Add sticky note", onAddNote).apply {
                        setTextColor(p.accent)
                        typeface = Typeface.create(Typeface.DEFAULT, 600, false)
                        background = InsetDrawable(surface(p.accentTint, 17), 0, dp(7), 0, dp(7))
                        setPadding(dp(13), 0, dp(13), 0)
                    }
                }
            }, WRAP, dp(48))
        }
        showZoom(100)
    }

    fun editable(value: Boolean) {
        note?.visibility = if (value) VISIBLE else GONE
    }

    override fun onMeasure(widthMeasureSpec: Int, heightMeasureSpec: Int) {
        val compact = MeasureSpec.getSize(widthMeasureSpec) < ui.dp(360)
        outline.visibility = if (compact) GONE else VISIBLE
        compactOutline.visibility = if (compact) VISIBLE else GONE
        super.onMeasure(widthMeasureSpec, heightMeasureSpec)
    }

    fun showZoom(percent: Int) {
        readout.text = "$percent%"
        readout.contentDescription = "Zoom $percent%, reset to 100%"
    }
}
