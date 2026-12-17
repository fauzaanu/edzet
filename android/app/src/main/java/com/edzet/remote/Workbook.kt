package com.edzet.remote

import android.content.Context
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.DashPathEffect
import android.graphics.Paint
import android.graphics.Typeface
import android.text.TextUtils
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.widget.AbsListView
import android.widget.BaseAdapter
import android.widget.FrameLayout
import android.widget.HorizontalScrollView
import android.widget.ListView
import android.widget.TextView
import org.json.JSONArray
import org.json.JSONObject

internal class SheetTabs(context: Context, names: List<String>, private val change: (Int) -> Unit) :
    HorizontalScrollView(context) {
    private val ui = StudioUi(context)
    private val strip = ui.row()
    var selectedTabPosition = -1
        private set

    init {
        isHorizontalScrollBarEnabled = false
        addView(strip)
        names.forEachIndexed { index, name ->
            strip.addView(ui.button(name, 0, ButtonKind.Quiet) { select(index) }.apply {
                textDirection = TEXT_DIRECTION_FIRST_STRONG
                maxLines = 1
                maxWidth = ui.dp(240)
                ellipsize = TextUtils.TruncateAt.END
            })
        }
    }

    fun select(index: Int) {
        if (index == selectedTabPosition || index !in 0 until strip.childCount) return
        selectedTabPosition = index
        for (i in 0 until strip.childCount) {
            val tab = strip.getChildAt(i) as TextView
            tab.isSelected = i == index
            tab.setTextColor(if (tab.isSelected) ui.p.accent else ui.p.muted)
            tab.background = if (tab.isSelected) ui.surface(ui.p.tint, 8) else null
        }
        post { strip.getChildAt(index).requestRectangleOnScreen(android.graphics.Rect(0, 0,
            strip.getChildAt(index).width, height), true) }
        change(index)
    }
}

internal fun workbookView(context: Context, reply: JSONObject): View = with(StudioUi(context)) {
    val sheets = reply.getJSONArray("sheets")
    val styles = reply.getJSONArray("styles")
    val panel = FrameLayout(context)
    val tabs = SheetTabs(context, List(sheets.length()) { sheets.getJSONObject(it).getString("name") }) { index ->
        panel.removeAllViews()
        panel.addView(WorkbookGrid(context, sheets.getJSONObject(index), styles).render(), FULL, FULL)
    }
    tabs.select(reply.optInt("active").coerceAtLeast(0).coerceAtMost(sheets.length() - 1))
    column().apply {
        addView(tabs, FULL, WRAP)
        fill(panel)
    }
}

// Keep short gaps for layout, collapse long runs of empty rows or columns.
// Original addresses in the headers always identify the saved coordinates.
internal fun workbookAxis(used: Set<Int>, minimum: Int): List<Int> = buildList {
    for (i in 0 until minimum) add(i)
    for (index in used.sorted()) {
        if (index < minimum) continue
        if (index - last() <= 12) {
            for (i in last() + 1 until index) add(i)
        }
        add(index)
    }
}

internal fun workbookColumn(index: Int): String {
    var n = index + 1
    var label = ""
    while (n > 0) {
        label = ('A' + (n - 1) % 26) + label
        n = (n - 1) / 26
    }
    return label
}

private class WorkbookGrid(context: Context, sheet: JSONObject, private val styles: JSONArray) : StudioUi(context) {
    private val rtl = sheet.optBoolean("rtl")
    private val heights = sheet.optJSONObject("heights")
    private val cells = mutableMapOf<Int, MutableMap<Int, JSONArray>>()
    private val rows: List<Int>
    private val columns: List<Int>
    private val edges: IntArray
    private val gutter: Int
    private var initialLayout = true
    private val scroll = object : HorizontalScrollView(ctx) {
        override fun onMeasure(widthMeasureSpec: Int, heightMeasureSpec: Int) {
            // Bind before ListView lays out its rows. Adding cells in the layout
            // callback leaves them unmeasured until another traversal.
            val viewport = MeasureSpec.getSize(widthMeasureSpec)
            val start = if (initialLayout && rtl) maxOf(0, tableWidth - viewport) else scrollX
            update(start, viewport)
            super.onMeasure(widthMeasureSpec, heightMeasureSpec)
        }
    }
    private val list = ListView(ctx)
    private val header = FrameLayout(ctx)
    private var visible = IntRange.EMPTY

    init {
        val data = sheet.getJSONArray("cells")
        val used = mutableSetOf<Int>()
        for (i in 0 until data.length()) {
            val cell = data.getJSONArray(i)
            cells.getOrPut(cell.getInt(0)) { mutableMapOf() }[cell.getInt(1)] = cell
            used.add(cell.getInt(1))
        }
        rows = workbookAxis(cells.keys, 24)
        gutter = dp(maxOf(40, (rows.last() + 1).toString().length * 8 + 14))
        columns = workbookAxis(used, 5).let { if (rtl) it.reversed() else it }
        val widths = sheet.optJSONObject("widths")
        edges = IntArray(columns.size + 1)
        edges[0] = if (rtl) 0 else gutter
        for ((i, col) in columns.withIndex()) {
            val width = widths?.optInt(col.toString(), 120) ?: 120
            edges[i + 1] = edges[i] + dp(width.coerceIn(48, 640))
        }
    }

    private val tableWidth get() = edges.last() + if (rtl) gutter else 0

    fun render(): View {
        val total = tableWidth
        val table = column().apply {
            minimumWidth = total
            setBackgroundColor(Color.rgb(216, 222, 226))
            addView(header, FULL, dp(34))
            fill(list)
        }
        scroll.layoutDirection = View.LAYOUT_DIRECTION_LTR
        scroll.addView(table, total, FULL)
        list.divider = null
        list.isVerticalScrollBarEnabled = false
        list.adapter = object : BaseAdapter() {
            override fun getCount() = rows.size
            override fun getItem(position: Int) = rows[position]
            override fun getItemId(position: Int) = rows[position].toLong()
            override fun isEnabled(position: Int) = false
            override fun areAllItemsEnabled() = false
            override fun getView(position: Int, recycled: View?, parent: ViewGroup): View {
                val row = rows[position]
                return ((recycled as? FrameLayout) ?: FrameLayout(ctx)).apply {
                    val height = heights?.optInt(row.toString(), 42) ?: 42
                    layoutParams = AbsListView.LayoutParams(FULL, dp(height.coerceIn(32, 640)))
                    tag = row
                    bind(this, row)
                }
            }
        }
        scroll.setOnScrollChangeListener { _, _, _, _, _ -> update() }
        scroll.addOnLayoutChangeListener { _, _, _, _, _, _, _, _, _ ->
            if (rtl && initialLayout) scroll.scrollTo(total, 0)
            initialLayout = false
            update()
        }
        return scroll
    }

    // Recycle vertically through ListView and materialize only the columns
    // intersecting the viewport, even for a wide sheet.
    private fun update(start: Int = scroll.scrollX, viewport: Int = scroll.width) {
        val end = start + viewport
        val first = edges.binarySearch(start).let { if (it < 0) -it - 2 else it }
        val last = edges.binarySearch(end).let { if (it < 0) -it - 2 else it }
        val range = maxOf(0, first)..minOf(columns.lastIndex, last)
        val changed = range != visible
        visible = range
        fun refresh(line: FrameLayout, row: Int) {
            if (changed) bind(line, row)
            line.getChildAt(line.childCount - 1)?.translationX =
                (if (rtl) minOf(end, edges.last() + gutter) - gutter else start).toFloat()
        }
        refresh(header, -1)
        for (i in 0 until list.childCount) {
            val line = list.getChildAt(i) as FrameLayout
            refresh(line, line.tag as Int)
        }
    }

    private fun bind(line: FrameLayout, row: Int) {
        line.removeAllViews()
        fun place(view: View, x: Int, width: Int) {
            line.addView(view, FrameLayout.LayoutParams(width - 1, FULL).apply {
                leftMargin = x
                bottomMargin = 1
            })
        }
        for (i in visible) {
            val col = columns[i]
            val cell = cells[row]?.get(col)
            val view = when {
                row < 0 -> heading(workbookColumn(col))
                cell == null -> View(ctx).apply { setBackgroundColor(Color.WHITE) }
                else -> value(cell.getString(2), styles.getJSONObject(cell.getInt(3)), workbookColumn(col) + (row + 1))
            }
            place(view, edges[i], edges[i + 1] - edges[i])
        }
        val label = heading(if (row < 0) "" else (row + 1).toString())
        label.translationX = (if (rtl) minOf(scroll.scrollX + scroll.width - gutter, edges.last()) else scroll.scrollX).toFloat()
        place(label, 0, gutter)
    }

    private fun heading(label: String) = TextView(ctx).apply {
        text = label
        gravity = Gravity.CENTER
        textSize = 12f
        typeface = Typeface.create("sans-serif-medium", Typeface.NORMAL)
        setTextColor(Color.rgb(74, 87, 99))
        setBackgroundColor(Color.rgb(239, 243, 246))
    }

    private fun value(content: String, style: JSONObject, address: String): TextView {
        fun color(key: String, fallback: Int): Int {
            val raw = style.optString(key)
            if (raw.length != 7 || !raw.startsWith("#")) return fallback
            return raw.substring(1).toIntOrNull(16)?.or(Color.BLACK) ?: fallback
        }
        return WorkbookCell(ctx, style.optString("border")).apply {
            text = content
            textSize = 14f
            textDirection = View.TEXT_DIRECTION_FIRST_STRONG
            setPadding(dp(8), 0, dp(8), 0)
            setTextColor(color("color", Color.rgb(32, 43, 52)))
            setBackgroundColor(color("fill", Color.WHITE))
            setTypeface(Typeface.DEFAULT, (if (style.optBoolean("bold")) Typeface.BOLD else 0) or
                (if (style.optBoolean("italic")) Typeface.ITALIC else 0))
            paint.isUnderlineText = style.optBoolean("underline")
            gravity = Gravity.CENTER_VERTICAL or when (style.optString("align")) {
                "center" -> Gravity.CENTER_HORIZONTAL
                "left" -> Gravity.LEFT
                "right" -> Gravity.RIGHT
                else -> if (rtl) Gravity.RIGHT else Gravity.LEFT
            }
            if (!style.optBoolean("wrap")) maxLines = 1
            ellipsize = TextUtils.TruncateAt.END
            if (content.isNotEmpty()) setOnClickListener {
                androidx.appcompat.app.AlertDialog.Builder(ctx).setTitle(address).setMessage(content)
                    .setPositiveButton(android.R.string.ok, null).show()
            }
        }
    }
}

private class WorkbookCell(ctx: Context, private val border: String) : TextView(ctx) {
    override fun onDraw(canvas: Canvas) {
        super.onDraw(canvas)
        if (border.length != 4) return
        val unit = resources.displayMetrics.density
        val stroke = Paint().apply { color = Color.DKGRAY }
        val w = width.toFloat()
        val h = height.toFloat()
        for ((side, kind) in border.withIndex()) {
            if (kind == '0') continue
            stroke.strokeWidth = unit * (if (kind == '2') 2 else 1)
            stroke.pathEffect = if (kind == '3') DashPathEffect(floatArrayOf(4 * unit, 3 * unit), 0f) else null
            val inset = stroke.strokeWidth / 2
            when (side) {
                0 -> canvas.drawLine(0f, inset, w, inset, stroke)
                1 -> canvas.drawLine(w - inset, 0f, w - inset, h, stroke)
                2 -> canvas.drawLine(0f, h - inset, w, h - inset, stroke)
                3 -> canvas.drawLine(inset, 0f, inset, h, stroke)
            }
        }
    }
}
