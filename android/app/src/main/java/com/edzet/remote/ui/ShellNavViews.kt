package com.edzet.remote

import android.content.Context
import android.content.res.ColorStateList
import android.graphics.Typeface
import android.graphics.drawable.InsetDrawable
import android.graphics.drawable.LayerDrawable
import android.icu.text.BreakIterator
import android.view.Gravity
import android.view.View
import android.widget.FrameLayout
import android.widget.LinearLayout
import android.widget.ScrollView
import androidx.core.graphics.ColorUtils

internal fun StudioUi.fileColor(type: ProjectFileType) = p.fileColor(type)

internal fun Palette.fileColor(type: ProjectFileType) = when (type) {
    ProjectFileType.DOC -> accent
    ProjectFileType.PPT -> warning
    ProjectFileType.SHEET -> success
    ProjectFileType.CANVAS -> ColorUtils.blendARGB(accent, danger, .4f)
    ProjectFileType.WEB -> aiTeal
}

internal val Document.fileSymbol get() = if (kind == "design") R.drawable.ic_pen_tool else fileType.symbol
internal val Document.fileLabel get() = if (kind == "design") "Design" else fileType.label

/** Measure icon and text separately so the label always fits inside the painted pill. */
internal class ConnectionChip(context: Context, online: Boolean, action: () -> Unit) : FrameLayout(context) {
    private val ui = StudioUi(context)
    private val glyph = ui.icon(R.drawable.ic_monitor, ui.p.muted, 14)
    private val status = ui.text("", TypeScale.LabelLarge, lines = 1).apply {
        includeFontPadding = false
        gravity = Gravity.CENTER
        textAlignment = TEXT_ALIGNMENT_CENTER
    }

    init {
        with(ui) {
            minimumHeight = dp(48)
            tooltipText = "Connection"
            isFocusable = true
            accessibilityLiveRegion = ACCESSIBILITY_LIVE_REGION_POLITE
            addView(row().apply {
                gravity = Gravity.CENTER_VERTICAL
                background = surface(p.surface, 16, p.line)
                minimumHeight = dp(32)
                setPadding(dp(12), 0, dp(14), 0)
                addView(glyph)
                addView(View(ctx), dp(6), 1)
                addView(status, WRAP, WRAP)
            }, LayoutParams(WRAP, WRAP, Gravity.CENTER))
            foreground = InsetDrawable(feedback(), 0, dp(8), 0, dp(8))
            setOnClickListener { action() }
        }
        setConnected(online)
    }

    fun setConnected(connected: Boolean) {
        status.text = if (connected) "Connected" else "Reconnecting"
        glyph.setImageResource(if (connected) R.drawable.ic_monitor else R.drawable.ic_refresh)
    }
}

internal fun StudioUi.divider(indent: Int = 0) = View(ctx).apply {
    setBackgroundColor(p.line)
    layoutParams = LinearLayout.LayoutParams(FULL, dp(1)).apply { leftMargin = dp(indent) }
}

/** Mount last in the phone column, first in the tablet row. */
internal class StudioNavBar(
    context: Context,
    selected: Tab = Tab.FILES,
    runningAgents: Int = 0,
    onNavigate: (Tab) -> Unit,
) : LinearLayout(context) {
    private val ui = StudioUi(context)
    private var imeVisible = false
    private val badge = with(ui) {
        text("", TypeScale.LabelLarge, p.onAccent, 1).apply {
            textSize = EdzetUi.FS_10
            typeface = Typeface.DEFAULT_BOLD
            fontFeatureSettings = "tnum"
            includeFontPadding = false
            textAlignment = TEXT_ALIGNMENT_CENTER
            gravity = Gravity.CENTER
            minimumWidth = dp(16)
            setPadding(dp(4), 0, dp(4), 0)
            background = surface(p.accentSolid, 10)
        }
    }

    private inner class Destination(val tab: Tab) {
        val glyph = ui.icon(tab.symbol, ui.p.muted, 20)
        val label = ui.text(tab.label, lines = 1).apply {
            textSize = EdzetUi.FS_11_5
            includeFontPadding = false
            textAlignment = TEXT_ALIGNMENT_CENTER
        }
        val pill = FrameLayout(context).apply {
            addView(glyph, FrameLayout.LayoutParams(ui.dp(20), ui.dp(20), Gravity.CENTER))
        }
        val cell = with(ui) {
            column().apply {
                gravity = Gravity.CENTER
                isFocusable = true
                foreground = feedback()
                contentDescription = tab.label
                addView(FrameLayout(ctx).apply {
                    addView(pill, FrameLayout.LayoutParams(dp(56), dp(30), Gravity.CENTER))
                    if (tab == Tab.CHAT) {
                        addView(badge, FrameLayout.LayoutParams(WRAP, dp(16), Gravity.TOP or Gravity.START).apply {
                            marginStart = dp(44)
                        })
                    }
                }, dp(72), dp(30))
                space(4)
                addView(label, WRAP, WRAP)
            }
        }

        fun select(active: Boolean) = with(ui) {
            cell.isSelected = active
            val color = if (active) p.accent else p.muted
            pill.background = if (active) surface(p.accentTint, 15) else null
            glyph.imageTintList = ColorStateList.valueOf(color)
            label.setTextColor(color)
            label.typeface = Typeface.create(Typeface.DEFAULT, if (active) 600 else 500, false)
        }
    }

    private val destinations = Tab.entries.associateWith { Destination(it) }

    init {
        layoutDirection = LAYOUT_DIRECTION_LTR
        isBaselineAligned = false
        setBackgroundColor(ui.p.paper)
        destinations.forEach { (tab, destination) ->
            destination.cell.setOnClickListener { onNavigate(tab) }
            addView(destination.cell)
        }
        resize(resources.configuration.screenWidthDp)
        select(selected)
        setRunningAgents(runningAgents)
    }

    fun select(tab: Tab) = destinations.forEach { (key, item) -> item.select(key == tab) }

    fun setRunningAgents(count: Int) {
        badge.visibility = if (count > 0) VISIBLE else GONE
        badge.text = if (count > 99) "99+" else count.toString()
        destinations.getValue(Tab.CHAT).cell.contentDescription = when {
            count <= 0 -> Tab.CHAT.label
            count == 1 -> "Chat, 1 running agent"
            else -> "Chat, $count running agents"
        }
    }

    fun setImeVisible(visible: Boolean) {
        imeVisible = visible
        visibility = if (visible && orientation == HORIZONTAL) GONE else VISIBLE
    }

    fun resize(widthDp: Int) = with(ui) {
        val rail = WorkspaceState(width = widthDp).rail
        orientation = if (rail) VERTICAL else HORIZONTAL
        layoutParams = if (rail) LayoutParams(dp(72), FULL) else LayoutParams(FULL, dp(64))
        foreground = LayerDrawable(arrayOf(surface(p.line, 0))).apply {
            if (rail) {
                setLayerWidth(0, dp(1))
                setLayerGravity(0, Gravity.END or Gravity.FILL_VERTICAL)
            } else {
                setLayerHeight(0, dp(1))
                setLayerGravity(0, Gravity.TOP or Gravity.FILL_HORIZONTAL)
            }
        }
        destinations.values.forEachIndexed { index, it ->
            it.cell.layoutParams = if (rail) LayoutParams(FULL, dp(72)).apply {
                if (index > 0) topMargin = dp(UI_ROW_GAP)
            } else LayoutParams(0, FULL, 1f)
        }
        setImeVisible(imeVisible)
    }
}

internal class ReconnectBannerView(
    context: Context, expired: Boolean, onRetry: () -> Unit, onScan: () -> Unit,
) : LinearLayout(context) {
    private val scan: View

    init {
        with(StudioUi(context)) {
            layoutDirection = LAYOUT_DIRECTION_LTR
            orientation = VERTICAL
            setBackgroundColor(p.elevated)
            accessibilityLiveRegion = ACCESSIBILITY_LIVE_REGION_POLITE
            fun action(name: String, primary: Boolean, click: () -> Unit) =
                button(name, 0, if (primary) ButtonKind.Primary else ButtonKind.Secondary, click).apply {
                    val gap = dp(7)
                    val fill = if (primary) p.accentSolid else p.surface
                    background = InsetDrawable(surface(fill, 16), 0, gap, 0, gap)
                    foreground = InsetDrawable(feedback(), 0, gap, 0, gap)
                    setPadding(dp(12), 0, dp(12), 0)
                    minHeight = 0
                    maxLines = 1
                    textSize = EdzetUi.FS_12_5
                }
            scan = action("Scan QR", true, onScan)
            addView(row().apply {
                inset(14)
                addView(icon(R.drawable.ic_refresh, p.accent, 15))
                fill(text("Reconnecting…", TypeScale.LabelLarge, lines = 1).apply {
                    textSize = EdzetUi.FS_13
                    setPadding(dp(8), 0, dp(4), 0)
                })
                addView(action("Retry", false, onRetry), WRAP, FULL)
                addView(scan, LayoutParams(WRAP, FULL).apply { marginStart = dp(6) })
            }, FULL, dp(44) - dp(1))
            addView(divider())
        }
        setExpired(expired)
    }

    fun setExpired(expired: Boolean) {
        scan.visibility = if (expired) VISIBLE else GONE
    }
}

/** Shared by the launcher's recent card and recycled switcher results. */
internal class ShellRow(context: Context, heightDp: Int) : LinearLayout(context) {
    private val ui = StudioUi(context)
    private val tile = ui.icon(R.drawable.tree_file_text, ui.p.accent, 32, ui.p.surface, 7)
    private val title = ui.text("", lines = 1).apply { typeface = Typeface.create(Typeface.DEFAULT, 500, false) }
    private val detail = ui.text("", TypeScale.BodySmall, ui.p.muted, 1)

    init {
        with(ui) {
            minimumHeight = dp(heightDp)
            gravity = Gravity.CENTER_VERTICAL
            isBaselineAligned = false
            addView(tile)
            fill(column().apply {
                inset(12, 4, 4)
                addView(title, FULL, WRAP)
                addView(detail, FULL, WRAP)
            })
            addView(icon(R.drawable.activity_chevron_right, p.quiet, 15))
        }
    }

    fun bind(name: String, subtitle: String, symbol: Int, color: Int) {
        title.text = name
        detail.text = subtitle
        tile.setImageResource(symbol)
        tile.imageTintList = ColorStateList.valueOf(color)
    }
}

internal class WorkspaceLauncherView(
    context: Context,
    project: Project,
    online: Boolean,
    onSwitch: () -> Unit,
    onConnection: () -> Unit,
    onOpen: (Document) -> Unit,
    onCreate: (String) -> Unit,
    recent: List<String> = emptyList(),
) : LinearLayout(context) {
    init {
        with(StudioUi(context)) {
            layoutDirection = LAYOUT_DIRECTION_LTR
            orientation = VERTICAL
            setBackgroundColor(p.chrome)
            addView(projectBar(project.name.ifBlank { "Projects" }, online, onSwitch, onConnection), FULL, dp(48))
            addView(divider())
            val body = column().apply {
                inset(16, 16, 16)
                if (project.files.isEmpty()) {
                    gravity = Gravity.CENTER
                    addView(emptyCard(project, onSwitch, onCreate), FULL, WRAP)
                } else {
                    addView(recentCard(project, recent, onOpen), FULL, WRAP)
                    space(16)
                    label("Create new", TypeScale.LabelLarge, p.muted).isAccessibilityHeading = true
                    space(8)
                    addView(createGrid(onCreate), FULL, WRAP)
                }
            }
            fill(ScrollView(ctx).apply {
                isFillViewport = true
                addView(body, FULL, WRAP)
            })
        }
    }
}

private fun StudioUi.projectBar(name: String, online: Boolean, switch: () -> Unit, connection: () -> Unit) =
    row().apply {
        inset(16)
        val iterator = BreakIterator.getCharacterInstance()
        val trimmed = name.trim()
        iterator.setText(trimmed)
        val initial = trimmed.take(iterator.next().coerceAtLeast(0)).uppercase()
        addView(row().apply {
            isFocusable = true
            foreground = feedback()
            contentDescription = "Switch project, $name"
            setOnClickListener { switch() }
            addView(text(initial, TypeScale.LabelLarge, p.accent).apply {
                gravity = Gravity.CENTER
                textAlignment = View.TEXT_ALIGNMENT_CENTER
                background = surface(p.accentTint, 7)
            }, dp(24), dp(24))
            // A wrap-content group keeps the chevron beside even a short title.
            addView(row().apply {
                addView(text(name, TypeScale.TitleMedium, lines = 1).apply {
                    setPadding(dp(8), 0, dp(4), 0)
                }, LinearLayout.LayoutParams(WRAP, WRAP, 1f))
                addView(icon(R.drawable.project_card_chevron_down, p.muted, 15))
            }, WRAP, WRAP)
        }, LinearLayout.LayoutParams(0, FULL, 1f).apply { marginEnd = dp(8) })
        addView(ConnectionChip(ctx, online, connection), WRAP, dp(48))
    }

private fun StudioUi.recentCard(project: Project, recent: List<String>, open: (Document) -> Unit) = column().apply {
    background = surface(p.paper, 14, p.line)
    inset(14, 13, 5)
    label("Recent in \u2068${project.name}\u2069", TypeScale.LabelLarge, p.muted, 1).isAccessibilityHeading = true
    space(5)
    val byId = project.files.associateBy { it.id }
    val latest = recent.mapNotNull(byId::get) + project.files.sortedByDescending { it.updatedAt }
    latest.distinctBy { it.id }.take(5).forEachIndexed { index, doc ->
        if (index > 0) addView(divider(44).apply {
            (layoutParams as LinearLayout.LayoutParams).apply {
                topMargin = dp(1)
                bottomMargin = dp(1)
            }
        })
        val kind = doc.fileType
        val detail = listOf(doc.fileLabel, doc.metric).filter(String::isNotBlank).joinToString(" · ")
        addView(ShellRow(ctx, 52).apply {
            bind(doc.displayTitle, detail, doc.fileSymbol, fileColor(kind))
            isFocusable = true
            foreground = feedback()
            setOnClickListener { open(doc) }
        }, FULL, WRAP)
    }
}

private fun StudioUi.createGrid(create: (String) -> Unit) = row().apply {
    val types = listOf(ProjectFileType.DOC to "Document", ProjectFileType.PPT to "Slides",
        ProjectFileType.SHEET to "Sheet", ProjectFileType.CANVAS to "Canvas")
    types.forEachIndexed { index, (type, name) ->
        if (index > 0) addView(View(ctx), dp(8), 1)
        addView(column().apply {
            gravity = Gravity.CENTER
            inset(8, 12, 12)
            minimumHeight = dp(64)
            background = surface(p.paper, 12, p.line)
            isFocusable = true
            foreground = feedback()
            addView(icon(type.symbol, fileColor(type), 20))
            space(6)
            addView(text(name, TypeScale.LabelLarge, lines = 1).apply {
                gravity = Gravity.CENTER
                includeFontPadding = false
                ellipsize = android.text.TextUtils.TruncateAt.END
                textAlignment = View.TEXT_ALIGNMENT_CENTER
                setAutoSizeTextTypeUniformWithConfiguration(
                    EdzetUi.FS_10.toInt(), EdzetUi.FS_12.toInt(), 1, android.util.TypedValue.COMPLEX_UNIT_SP,
                )
            }, WRAP, WRAP)
            contentDescription = "New ${type.label.lowercase()}"
            setOnClickListener { create(type.kind) }
        }, LinearLayout.LayoutParams(0, WRAP, 1f))
    }
}

private fun StudioUi.emptyCard(project: Project, switch: () -> Unit, create: (String) -> Unit) = column().apply {
    background = surface(p.paper, 16, p.line)
    inset(24, 24, 24)
    gravity = Gravity.CENTER_HORIZONTAL
    addView(icon(R.drawable.tree_file_text, p.accent, 48, p.accentTint, 12))
    space(14)
    val heading = if (project.noProject) "No project open on desktop" else "No files in \u2068${project.name}\u2069"
    label(heading, TypeScale.TitleLarge, lines = 2).apply {
        gravity = Gravity.CENTER
        textAlignment = View.TEXT_ALIGNMENT_CENTER
        isAccessibilityHeading = true
    }
    space(4)
    if (project.noProject) {
        label("Choose a desktop project to browse its files.", color = p.muted).apply {
            gravity = Gravity.CENTER
            textAlignment = View.TEXT_ALIGNMENT_CENTER
        }
        space(14)
        addView(button("Choose project", R.drawable.ic_arrow_left_right, click = switch), WRAP, WRAP)
        return@apply
    }
    label("Start a document or switch projects.", color = p.muted).apply {
        gravity = Gravity.CENTER
        textAlignment = View.TEXT_ALIGNMENT_CENTER
    }
    space(14)
    val primary = button("New document", R.drawable.tree_plus) { create(ProjectFileType.DOC.kind) }.apply { maxLines = 1 }
    val quiet = button("Switch project", 0, ButtonKind.Quiet, switch).apply { maxLines = 1 }
    addView(object : LinearLayout(ctx) {
        override fun onMeasure(widthMeasureSpec: Int, heightMeasureSpec: Int) {
            val natural = MeasureSpec.makeMeasureSpec(0, MeasureSpec.UNSPECIFIED)
            primary.measure(natural, natural)
            quiet.measure(natural, natural)
            val required = primary.measuredWidth + quiet.measuredWidth + dp(8)
            orientation = if (required <= MeasureSpec.getSize(widthMeasureSpec)) HORIZONTAL else VERTICAL
            super.onMeasure(widthMeasureSpec, heightMeasureSpec)
        }
    }.apply {
        gravity = Gravity.CENTER
        addView(primary, WRAP, WRAP)
        addView(quiet, WRAP, WRAP)
    }, FULL, WRAP)
}
