package com.edzet.remote

import android.content.Context
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.DashPathEffect
import android.graphics.Paint
import android.graphics.Typeface
import android.text.TextUtils
import android.view.Gravity
import android.view.MotionEvent
import android.view.ScaleGestureDetector
import android.view.View
import android.view.ViewGroup
import android.widget.AbsListView
import android.widget.BaseAdapter
import android.widget.FrameLayout
import android.widget.HorizontalScrollView
import android.widget.ListView
import android.widget.TextView
import androidx.core.graphics.ColorUtils
import org.json.JSONArray
import org.json.JSONObject
import kotlin.math.roundToInt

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
            strip.addView(object : TextView(context) {
                override fun onDraw(canvas: Canvas) {
                    super.onDraw(canvas)
                    if (isSelected) canvas.drawRect(0f, (height - ui.dp(2)).toFloat(), width.toFloat(),
                        height.toFloat(), Paint().apply { color = context.getColor(R.color.solid) })
                }
            }.apply {
                text = name
                gravity = Gravity.CENTER
                includeFontPadding = false
                textSize = 13f
                minWidth = ui.dp(44)
                setPadding(ui.dp(10), 0, ui.dp(10), 0)
                setOnClickListener { select(index) }
                textDirection = TEXT_DIRECTION_FIRST_STRONG
                maxLines = 1
                maxWidth = ui.dp(224)
                ellipsize = TextUtils.TruncateAt.END
            }, android.widget.LinearLayout.LayoutParams(WRAP, ui.dp(23)).apply { marginStart = ui.dp(2) })
        }
    }

    fun select(index: Int) {
        if (index == selectedTabPosition || index !in 0 until strip.childCount) return
        selectedTabPosition = index
        for (i in 0 until strip.childCount) {
            val tab = strip.getChildAt(i) as TextView
            tab.isSelected = i == index
            tab.setTextColor(if (tab.isSelected) ui.p.ink else ui.p.muted)
            tab.typeface = if (tab.isSelected) Typeface.DEFAULT_BOLD else Typeface.DEFAULT
            tab.background = if (tab.isSelected) ui.surface(ui.p.paper, 5) else ui.feedback()
        }
        post { strip.getChildAt(index).requestRectangleOnScreen(android.graphics.Rect(0, 0,
            strip.getChildAt(index).width, height), true) }
        change(index)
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

internal class WorkbookGrid(context: Context, sheet: JSONObject, private val styles: JSONArray,
    private val show: (String, String) -> Unit) : StudioUi(context) {
    private val rtl = sheet.optBoolean("rtl")
    private val heights = sheet.optJSONObject("heights")
    private val cells = mutableMapOf<Int, MutableMap<Int, JSONArray>>()
    private val rows: List<Int>
    private val columns: List<Int>
    private val edges: IntArray
    private val gutter: Int
    private val widths = sheet.optJSONObject("widths")
    private val solid = ctx.getColor(R.color.solid)
    private var activeRow = 0
    private var activeColumn = 0
    private var zoom = 1f
    private fun scaled(size: Int) = (dp(size) * zoom).roundToInt()
    private var initialLayout = true
    private var pendingScroll: Int? = null
    private val scroll = object : HorizontalScrollView(ctx) {
        private val pinch = ScaleGestureDetector(ctx, object : ScaleGestureDetector.SimpleOnScaleGestureListener() {
            private var factor = 1f
            private var focusX = 0f
            private var focusY = 0f
            override fun onScaleBegin(detector: ScaleGestureDetector): Boolean {
                factor = 1f
                return true
            }
            override fun onScale(detector: ScaleGestureDetector): Boolean {
                focusX = detector.focusX
                focusY = detector.focusY
                factor *= detector.scaleFactor
                return true
            }
            override fun onScaleEnd(detector: ScaleGestureDetector) {
                resize(factor, focusX, focusY)
            }
        }).apply { isQuickScaleEnabled = false }

        private var scaling = false
        override fun dispatchTouchEvent(event: MotionEvent): Boolean {
            pinch.onTouchEvent(event)
            if (event.actionMasked == MotionEvent.ACTION_DOWN) scaling = false
            if (!scaling && event.pointerCount > 1) {
                scaling = true
                val cancel = MotionEvent.obtain(event)
                cancel.action = MotionEvent.ACTION_CANCEL
                super.dispatchTouchEvent(cancel)
                cancel.recycle()
            }
            return scaling || super.dispatchTouchEvent(event)
        }

        override fun onLayout(changed: Boolean, l: Int, t: Int, r: Int, b: Int) {
            super.onLayout(changed, l, t, r, b)
            if (rtl && initialLayout) scrollTo(tableWidth, 0)
            pendingScroll?.let { scrollTo(it, 0) }
            pendingScroll = null
            initialLayout = false
            update()
        }

        override fun onMeasure(widthMeasureSpec: Int, heightMeasureSpec: Int) {
            // Bind before ListView lays out its rows. Adding cells in the layout
            // callback leaves them unmeasured until another traversal.
            val viewport = MeasureSpec.getSize(widthMeasureSpec)
            val start = pendingScroll?.coerceIn(0, maxOf(0, tableWidth - viewport))
                ?: if (initialLayout && rtl) maxOf(0, tableWidth - viewport) else scrollX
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
        rows = workbookAxis(cells.keys, 200)
        gutter = dp(maxOf(52, (rows.last() + 1).toString().length * 8 + 14))
        columns = workbookAxis(used, 26).let { if (rtl) it.reversed() else it }
        edges = IntArray(columns.size + 1)
        measureColumns()
    }

    private fun measureColumns() {
        edges[0] = if (rtl) 0 else gutter
        for ((i, col) in columns.withIndex()) {
            val width = widths?.optInt(col.toString(), 104) ?: 104
            edges[i + 1] = edges[i] + scaled(width.coerceIn(16, 1200))
        }
    }

    private val tableWidth get() = edges.last() + if (rtl) gutter else 0

    // Apply a pinch once at release so large, sparse grids never rebuild on each frame.
    private fun resize(factor: Float, x: Float, y: Float) {
        val old = zoom
        zoom = (zoom * factor).coerceIn(.7f, 2f)
        if (old == zoom || list.childCount == 0) return
        val focus = (y - header.height).roundToInt().coerceIn(0, list.height)
        val child = (0 until list.childCount).firstOrNull { list.getChildAt(it).bottom > focus } ?: 0
        val position = list.firstVisiblePosition + child
        val offset = focus - (focus - list.getChildAt(child).top) * zoom / old
        val origin = if (rtl) 0 else gutter
        val start = ((scroll.scrollX + x - origin) * zoom / old + origin - x).roundToInt()
        measureColumns()
        val table = scroll.getChildAt(0)
        table.minimumWidth = tableWidth
        table.layoutParams = table.layoutParams.apply { width = tableWidth }
        visible = IntRange.EMPTY
        (list.adapter as BaseAdapter).notifyDataSetChanged()
        list.setSelectionFromTop(position, offset.roundToInt())
        pendingScroll = start
    }

    fun render(): View {
        show("A1", cells[0]?.get(0)?.getString(2).orEmpty())
        val total = tableWidth
        val table = column().apply {
            minimumWidth = total
            setBackgroundColor(ColorUtils.blendARGB(p.paper, ColorUtils.compositeColors(p.line, p.paper), .82f))
            addView(header, FULL, dp(26))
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
                    val height = heights?.optInt(row.toString(), 26) ?: 26
                    layoutParams = AbsListView.LayoutParams(FULL, scaled(height.coerceIn(16, 600)))
                    tag = row
                    bind(this, row)
                }
            }
        }
        scroll.setOnScrollChangeListener { _, _, _, _, _ -> update() }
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
            line.addView(view, FrameLayout.LayoutParams(width - dp(1), FULL).apply {
                leftMargin = x + if (rtl) dp(1) else 0
                bottomMargin = dp(1)
            })
        }
        for (i in visible) {
            val col = columns[i]
            val cell = cells[row]?.get(col)
            val view = when {
                row < 0 -> heading(workbookColumn(col), row, col)
                cell == null -> View(ctx).apply { setBackgroundColor(p.paper) }
                else -> value(cell.getString(2), styles.getJSONObject(cell.getInt(3)))
            }
            if (row >= 0) {
                val address = workbookColumn(col) + (row + 1)
                view.contentDescription = if (cell == null) address else "$address, ${cell.getString(2)}"
                if ((activeRow == row || activeRow < 0) && (activeColumn == col || activeColumn < 0)) {
                    view.isSelected = true
                    view.foreground = if (activeRow < 0 || activeColumn < 0)
                        android.graphics.drawable.ColorDrawable(ColorUtils.setAlphaComponent(solid, 33))
                    else surface(Color.TRANSPARENT, 0).apply { setStroke(dp(2), solid) }
                }
                view.setOnClickListener { select(row, col) }
            }
            place(view, edges[i], edges[i + 1] - edges[i])
        }
        val label = heading(if (row < 0) "" else (row + 1).toString(), row, -1)
        label.translationX = (if (rtl) minOf(scroll.scrollX + scroll.width - gutter, edges.last()) else scroll.scrollX).toFloat()
        place(label, 0, gutter)
    }

    private fun select(row: Int, col: Int) {
        activeRow = row
        activeColumn = col
        val address = when {
            row < 0 && col < 0 -> "A1:XFD1048576"
            row < 0 -> workbookColumn(col).let { "$it:$it" }
            col < 0 -> "${row + 1}:${row + 1}"
            else -> workbookColumn(col) + (row + 1)
        }
        show(address, cells[row]?.get(col)?.getString(2).orEmpty())
        visible = IntRange.EMPTY
        update()
    }

    private fun heading(label: String, row: Int, col: Int): TextView {
        val corner = row < 0 && col < 0
        val marked = !corner && if (row < 0) activeColumn < 0 || activeColumn == col else activeRow < 0 || activeRow == row
        val whole = marked && if (row < 0) activeRow < 0 else activeColumn < 0
        return object : TextView(ctx) {
            override fun onDraw(canvas: Canvas) {
                super.onDraw(canvas)
                val brush = Paint(Paint.ANTI_ALIAS_FLAG)
                val w = width.toFloat()
                val h = height.toFloat()
                if (corner) {
                    brush.color = p.quiet
                    val x = if (rtl) dp(5).toFloat() else w - dp(5)
                    canvas.drawPath(android.graphics.Path().apply {
                        moveTo(x, h - dp(15))
                        lineTo(x, h - dp(5))
                        lineTo(x + (if (rtl) dp(10) else -dp(10)), h - dp(5))
                        close()
                    }, brush)
                } else if (marked) {
                    brush.color = solid
                    val size = dp(2).toFloat()
                    if (row < 0) canvas.drawRect(0f, h - size, w, h, brush)
                    else if (rtl) canvas.drawRect(0f, 0f, size, h, brush)
                    else canvas.drawRect(w - size, 0f, w, h, brush)
                }
            }
        }.apply {
            text = label
            gravity = Gravity.CENTER
            includeFontPadding = false
            textSize = 11f
            isSelected = marked
            typeface = if (marked) Typeface.DEFAULT_BOLD else Typeface.DEFAULT
            setTextColor(when { whole -> ctx.getColor(R.color.on_accent); marked -> p.ink; else -> p.muted })
            setBackgroundColor(when { whole -> p.accent; marked -> ColorUtils.blendARGB(p.canvas, solid, .16f); else -> p.canvas })
            contentDescription = when { corner -> "Select all"; row < 0 -> "Column $label"; else -> "Row $label" }
            setOnClickListener { select(row, col) }
        }
    }

    private fun value(content: String, style: JSONObject): TextView {
        fun color(key: String, fallback: Int): Int {
            val raw = style.optString(key)
            if (raw.length != 7 || !raw.startsWith("#")) return fallback
            return raw.substring(1).toIntOrNull(16)?.or(Color.BLACK) ?: fallback
        }
        return WorkbookCell(ctx, style.optString("border"), p.ink).apply {
            text = content
            textSize = 13f * zoom
            includeFontPadding = false
            fontFeatureSettings = "tnum"
            textDirection = View.TEXT_DIRECTION_FIRST_STRONG
            val wrap = style.optBoolean("wrap")
            val pad = if (wrap) scaled(3) else 0
            setPadding(scaled(6), pad, scaled(6), pad)
            val fill = color("fill", p.paper)
            val ink = if (ColorUtils.calculateContrast(p.ink, fill) >= 4.5) p.ink
                else if (Color.luminance(fill) > .18f) Color.BLACK else Color.WHITE
            setTextColor(color("color", if (content in workbookErrors) p.danger else ink))
            setBackgroundColor(fill)
            setTypeface(Typeface.DEFAULT, (if (style.optBoolean("bold")) Typeface.BOLD else 0) or
                (if (style.optBoolean("italic")) Typeface.ITALIC else 0))
            paint.isUnderlineText = style.optBoolean("underline")
            gravity = (if (wrap) Gravity.TOP else Gravity.CENTER_VERTICAL) or when (style.optString("align")) {
                "center" -> Gravity.CENTER_HORIZONTAL
                "left" -> Gravity.LEFT
                "right" -> Gravity.RIGHT
                else -> if (rtl) Gravity.RIGHT else Gravity.LEFT
            }
            if (!wrap) {
                maxLines = 1
                ellipsize = TextUtils.TruncateAt.END
            }
        }
    }
}

private val workbookErrors = setOf("#DIV/0!", "#N/A", "#NAME?", "#REF!", "#VALUE!", "#NUM!", "#CYCLE!", "#ERROR!")

private class WorkbookCell(ctx: Context, private val border: String, private val ink: Int) : TextView(ctx) {
    override fun onDraw(canvas: Canvas) {
        super.onDraw(canvas)
        if (border.length != 4) return
        val unit = resources.displayMetrics.density
        val stroke = Paint().apply { color = ink }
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
