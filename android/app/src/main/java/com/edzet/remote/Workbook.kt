package com.edzet.remote

import android.content.Context
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.DashPathEffect
import android.graphics.Paint
import android.graphics.Path
import android.graphics.Typeface
import android.graphics.drawable.ColorDrawable
import android.graphics.drawable.GradientDrawable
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
    private val indicatorPaint = Paint().apply { color = context.getColor(R.color.solid) }
    private val indicatorHeight = ui.dp(2).toFloat()
    var selectedTabPosition = -1
        private set

    init {
        isHorizontalScrollBarEnabled = false
        addView(strip)
        names.forEachIndexed { index, name ->
            strip.addView(object : TextView(context) {
                override fun onDraw(canvas: Canvas) {
                    super.onDraw(canvas)
                    if (isSelected) {
                        canvas.drawRect(0f, height - indicatorHeight, width.toFloat(), height.toFloat(), indicatorPaint)
                    }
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
        val prev = selectedTabPosition
        selectedTabPosition = index
        val toUpdate = if (prev in 0 until strip.childCount) intArrayOf(prev, index) else (0 until strip.childCount).toList().toIntArray()
        for (i in toUpdate) {
            val tab = strip.getChildAt(i) as TextView
            tab.isSelected = i == index
            tab.setTextColor(if (tab.isSelected) ui.p.ink else ui.p.muted)
            tab.typeface = if (tab.isSelected) Typeface.DEFAULT_BOLD else Typeface.DEFAULT
            tab.background = if (tab.isSelected) ui.surface(ui.p.paper, 5) else ui.feedback()
        }
        post {
            val child = strip.getChildAt(index) ?: return@post
            child.requestRectangleOnScreen(android.graphics.Rect(0, 0, child.width, height), true)
        }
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

internal class IndexedSheet(
    val rtl: Boolean,
    val cells: MutableMap<Int, MutableMap<Int, SliceCell>>,
    val usedCols: MutableSet<Int>,
    val widths: Map<Int, Int>,
    val heights: Map<Int, Int>,
    val minRows: Int = 200,
) {
    companion object {
        fun fromJson(sheet: JSONObject): IndexedSheet {
            val rtl = sheet.optBoolean("rtl")
            val cells = mutableMapOf<Int, MutableMap<Int, SliceCell>>()
            val usedCols = mutableSetOf<Int>()
            val data = sheet.getJSONArray("cells")
            for (i in 0 until data.length()) {
                val c = data.getJSONArray(i)
                val r = c.getInt(0)
                val col = c.getInt(1)
                cells.getOrPut(r) { mutableMapOf() }[col] = SliceCell(r, col, c.getString(2), c.getInt(3))
                usedCols.add(col)
            }
            val widths = parseDimMap(sheet.optJSONObject("widths"))
            val heights = parseDimMap(sheet.optJSONObject("heights"))
            return IndexedSheet(rtl, cells, usedCols, widths, heights, 200)
        }

        fun fromSlice(slice: SheetSliceData): IndexedSheet {
            val minRows = maxOf(slice.loadedRows, minOf(150, maxOf(slice.totalRows, 40)))
            return IndexedSheet(slice.rtl, slice.cells, slice.usedCols, slice.widths, slice.heights, minRows)
        }

        private fun parseDimMap(obj: JSONObject?): Map<Int, Int> {
            if (obj == null) return emptyMap()
            val out = HashMap<Int, Int>(obj.length())
            val keys = obj.keys()
            while (keys.hasNext()) {
                val k = keys.next()
                val idx = k.toIntOrNull() ?: continue
                val v = obj.optInt(k, -1)
                if (v > 0) out[idx] = v
            }
            return out
        }
    }
}

internal class WorkbookGrid(
    context: Context,
    private val indexed: IndexedSheet,
    private val styles: JSONArray,
    private val show: (String, String) -> Unit,
    private val onNearBottom: (() -> Unit)? = null,
) : StudioUi(context) {

    constructor(
        context: Context,
        sheet: JSONObject,
        styles: JSONArray,
        show: (String, String) -> Unit,
    ) : this(context, IndexedSheet.fromJson(sheet), styles, show, null)

    private val rtl = indexed.rtl
    private val cells = indexed.cells
    private val widths = indexed.widths
    private val heights = indexed.heights
    private var rows: List<Int>
    private var columns: List<Int>
    private var edges: IntArray
    private var gutter: Int
    private val solid = ctx.getColor(R.color.solid)
    private val onAccent = ctx.getColor(R.color.on_accent)
    private val markedBg = ColorUtils.blendARGB(p.canvas, solid, .16f)
    private val rangeHighlightColor = ColorUtils.setAlphaComponent(solid, 33)
    private val oneDp = dp(1)
    private val twoDp = dp(2)
    private val density = ctx.resources.displayMetrics.density
    private val dashedEffect = DashPathEffect(floatArrayOf(4 * density, 3 * density), 0f)
    private val sharedBorderPaint = Paint().apply { color = p.ink }
    private val sharedHeadingPaint = Paint(Paint.ANTI_ALIAS_FLAG)
    private val cornerPath = Path()

    private var activeRow = 0
    private var activeColumn = 0
    private var zoom = 1f
    private fun scaled(size: Int) = (dp(size) * zoom).roundToInt()
    private var initialLayout = true
    private var pendingScroll: Int? = null
    private var tableContainer: View? = null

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
                factor = (factor * detector.scaleFactor).coerceIn(.7f / zoom, 2f / zoom)
                // Smooth live visual scale feedback while pinching.
                tableContainer?.let { table ->
                    table.pivotX = scrollX + focusX
                    table.pivotY = focusY
                    table.scaleX = factor
                    table.scaleY = factor
                }
                return true
            }
            override fun onScaleEnd(detector: ScaleGestureDetector) {
                tableContainer?.let { table ->
                    table.scaleX = 1f
                    table.scaleY = 1f
                }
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

        override fun onSizeChanged(w: Int, h: Int, oldw: Int, oldh: Int) {
            super.onSizeChanged(w, h, oldw, oldh)
            if (w > 0) {
                val start = pendingScroll?.coerceIn(0, maxOf(0, tableWidth - w))
                    ?: if (initialLayout && rtl) maxOf(0, tableWidth - w) else scrollX
                update(start, w)
            }
        }

        override fun onLayout(changed: Boolean, l: Int, t: Int, r: Int, b: Int) {
            super.onLayout(changed, l, t, r, b)
            if (rtl && initialLayout) scrollTo(tableWidth, 0)
            pendingScroll?.let { scrollTo(it, 0) }
            pendingScroll = null
            initialLayout = false
            val w = r - l
            if (w > 0) update(scrollX, w)
        }
    }

    private val list = ListView(ctx)
    private val header = FrameLayout(ctx)
    private var visible = IntRange.EMPTY
    private var lastViewportWidth = 0
    private val cellPool = ArrayDeque<WorkbookCell>()
    private val colHeaderPool = ArrayDeque<HeadingView>()
    private val headerHolder = RowHolder(header, -1)
    private val clickCell = View.OnClickListener { v ->
        when (v) {
            is WorkbookCell -> select(v.cellRow, v.cellCol)
            is HeadingView -> select(v.headingRow, v.headingCol)
        }
    }

    private inner class RowHolder(val line: FrameLayout, var row: Int) {
        val activeCells = HashMap<Int, WorkbookCell>()
        val activeColHeaders = HashMap<Int, HeadingView>()
        val rowHeader: HeadingView = HeadingView(ctx).apply {
            setOnClickListener(clickCell)
        }
        var headerAttached = false
    }

    init {
        rows = workbookAxis(cells.keys, indexed.minRows)
        gutter = dp(maxOf(52, (rows.lastOrNull()?.plus(1) ?: 1).toString().length * 8 + 14))
        columns = workbookAxis(indexed.usedCols, 26).let { if (rtl) it.reversed() else it }
        edges = IntArray(columns.size + 1)
        measureColumns()
    }

    fun refreshFromSlice(slice: SheetSliceData) {
        val oldCount = rows.size
        val minRows = maxOf(slice.loadedRows, minOf(150, maxOf(slice.totalRows, 40)))
        rows = workbookAxis(cells.keys, minRows)
        val newGutter = dp(maxOf(52, (rows.lastOrNull()?.plus(1) ?: 1).toString().length * 8 + 14))
        val newCols = workbookAxis(indexed.usedCols, 26).let { if (rtl) it.reversed() else it }
        val colsChanged = newCols.size != columns.size || newGutter != gutter
        if (colsChanged) {
            gutter = newGutter
            columns = newCols
            edges = IntArray(columns.size + 1)
            measureColumns()
            tableContainer?.let { table ->
                table.minimumWidth = tableWidth
                table.layoutParams = table.layoutParams?.apply { width = tableWidth }
            }
            visible = IntRange.EMPTY
        }
        if (rows.size != oldCount || colsChanged) {
            (list.adapter as? BaseAdapter)?.notifyDataSetChanged()
            update()
        }
    }

    private fun measureColumns() {
        edges[0] = if (rtl) 0 else gutter
        for ((i, col) in columns.withIndex()) {
            val width = widths[col] ?: 104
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
        update(start.coerceIn(0, maxOf(0, tableWidth - scroll.width)), scroll.width)
    }

    fun render(): View {
        show("A1", cells[0]?.get(0)?.text.orEmpty())
        val total = tableWidth
        val table = column().apply {
            minimumWidth = total
            setBackgroundColor(ColorUtils.blendARGB(p.paper, ColorUtils.compositeColors(p.line, p.paper), .82f))
            addView(header, FULL, dp(26))
            fill(list)
        }
        tableContainer = table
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
                val line = (recycled as? FrameLayout) ?: FrameLayout(ctx).also { it.tag = RowHolder(it, row) }
                val holder = line.tag as RowHolder
                val height = heights[row] ?: 26
                val targetHeight = scaled(height.coerceIn(16, 600))
                val lp = line.layoutParams as? AbsListView.LayoutParams
                if (lp == null || lp.height != targetHeight) {
                    line.layoutParams = AbsListView.LayoutParams(FULL, targetHeight)
                }
                holder.row = row
                bindRow(holder, row)
                return line
            }
        }
        if (onNearBottom != null) {
            list.setOnScrollListener(object : AbsListView.OnScrollListener {
                override fun onScrollStateChanged(view: AbsListView?, scrollState: Int) {}
                override fun onScroll(view: AbsListView?, firstVisibleItem: Int, visibleItemCount: Int, totalItemCount: Int) {
                    if (totalItemCount > 0 && firstVisibleItem + visibleItemCount >= totalItemCount - 30) {
                        onNearBottom.invoke()
                    }
                }
            })
        }
        scroll.setOnScrollChangeListener { _, _, _, _, _ -> update() }
        return scroll
    }

    private fun computeRange(start: Int, viewport: Int): IntRange {
        val w = if (viewport > 0) viewport else ctx.resources.displayMetrics.widthPixels
        val end = start + w
        val first = edges.binarySearch(start).let { if (it < 0) -it - 2 else it }
        val last = edges.binarySearch(end).let { if (it < 0) -it - 2 else it }
        return maxOf(0, first)..minOf(columns.lastIndex, last)
    }

    // Recycle vertically through ListView and materialize only the columns
    // intersecting the viewport, reusing pooled cells without removeAllViews().
    private fun update(start: Int = scroll.scrollX, viewport: Int = scroll.width) {
        val w = if (viewport > 0) viewport else lastViewportWidth
        if (w <= 0) return
        lastViewportWidth = w
        val end = start + w
        val range = computeRange(start, w)
        val changed = range != visible
        visible = range
        val gutterTx = (if (rtl) minOf(end, edges.last() + gutter) - gutter else start).toFloat()

        if (changed) bindHeader(gutterTx) else headerHolder.rowHeader.translationX = gutterTx
        for (i in 0 until list.childCount) {
            val line = list.getChildAt(i) as FrameLayout
            val holder = line.tag as? RowHolder ?: continue
            if (changed) bindRow(holder, holder.row, gutterTx)
            else holder.rowHeader.translationX = gutterTx
        }
    }

    private fun refreshSelectionInPlace() {
        val start = scroll.scrollX
        val w = if (scroll.width > 0) scroll.width else lastViewportWidth
        val end = start + w
        val gutterTx = (if (rtl) minOf(end, edges.last() + gutter) - gutter else start).toFloat()
        bindHeader(gutterTx)
        for (i in 0 until list.childCount) {
            val line = list.getChildAt(i) as FrameLayout
            val holder = line.tag as? RowHolder ?: continue
            bindRow(holder, holder.row, gutterTx)
        }
    }

    private fun bindHeader(gutterTx: Float) {
        val range = if (visible.isEmpty() && lastViewportWidth > 0) computeRange(scroll.scrollX, lastViewportWidth) else visible
        // Recycle column headers outside visible range
        val iter = headerHolder.activeColHeaders.entries.iterator()
        while (iter.hasNext()) {
            val entry = iter.next()
            if (entry.key !in range) {
                header.removeView(entry.value)
                colHeaderPool.addLast(entry.value)
                iter.remove()
            }
        }
        for (i in range) {
            val col = columns[i]
            val view = headerHolder.activeColHeaders[i] ?: (colHeaderPool.removeFirstOrNull() ?: HeadingView(ctx).apply {
                setOnClickListener(clickCell)
            }).also {
                headerHolder.activeColHeaders[i] = it
                header.addView(it, 0, cellParams(edges[i], edges[i + 1] - edges[i]))
            }
            updateParams(view, edges[i], edges[i + 1] - edges[i])
            bindHeading(view, workbookColumn(col), -1, col)
        }
        if (!headerHolder.headerAttached) {
            headerHolder.headerAttached = true
            header.addView(headerHolder.rowHeader, cellParams(0, gutter))
        } else {
            updateParams(headerHolder.rowHeader, 0, gutter)
            headerHolder.rowHeader.bringToFront()
        }
        bindHeading(headerHolder.rowHeader, "", -1, -1)
        headerHolder.rowHeader.translationX = gutterTx
    }

    private fun bindRow(holder: RowHolder, row: Int, gutterTx: Float = currentGutterTx()) {
        val line = holder.line
        val range = if (visible.isEmpty()) {
            val w = if (scroll.width > 0) scroll.width else ctx.resources.displayMetrics.widthPixels
            val start = if (initialLayout && rtl) maxOf(0, tableWidth - w) else scroll.scrollX
            computeRange(start, w)
        } else visible

        // Recycle cells outside visible range
        val iter = holder.activeCells.entries.iterator()
        while (iter.hasNext()) {
            val entry = iter.next()
            if (entry.key !in range) {
                line.removeView(entry.value)
                cellPool.addLast(entry.value)
                iter.remove()
            }
        }

        val rowMap = cells[row]
        for (i in range) {
            val col = columns[i]
            val cell = rowMap?.get(col)
            val view = holder.activeCells[i] ?: (cellPool.removeFirstOrNull() ?: WorkbookCell(ctx, sharedBorderPaint, dashedEffect).apply {
                setOnClickListener(clickCell)
            }).also {
                holder.activeCells[i] = it
                line.addView(it, 0, cellParams(edges[i], edges[i + 1] - edges[i]))
            }
            updateParams(view, edges[i], edges[i + 1] - edges[i])
            view.cellRow = row
            view.cellCol = col
            bindCellContent(view, row, col, cell)
        }

        if (!holder.headerAttached) {
            holder.headerAttached = true
            line.addView(holder.rowHeader, cellParams(0, gutter))
        } else {
            updateParams(holder.rowHeader, 0, gutter)
            holder.rowHeader.bringToFront()
        }
        bindHeading(holder.rowHeader, (row + 1).toString(), row, -1)
        holder.rowHeader.translationX = gutterTx
    }

    private fun currentGutterTx(): Float {
        val w = if (scroll.width > 0) scroll.width else lastViewportWidth
        return (if (rtl) minOf(scroll.scrollX + w - gutter, edges.last()) else scroll.scrollX).toFloat()
    }

    private fun cellParams(x: Int, width: Int) = FrameLayout.LayoutParams((width - oneDp).coerceAtLeast(0), FULL).apply {
        leftMargin = x + if (rtl) oneDp else 0
        bottomMargin = oneDp
    }

    private fun updateParams(view: View, x: Int, width: Int) {
        val lp = view.layoutParams as? FrameLayout.LayoutParams ?: return
        val targetW = (width - oneDp).coerceAtLeast(0)
        val targetLeft = x + if (rtl) oneDp else 0
        if (lp.width != targetW || lp.leftMargin != targetLeft || lp.bottomMargin != oneDp) {
            lp.width = targetW
            lp.leftMargin = targetLeft
            lp.bottomMargin = oneDp
            view.layoutParams = lp
        }
    }

    private fun bindCellContent(view: WorkbookCell, row: Int, col: Int, cell: SliceCell?) {
        val address = workbookColumn(col) + (row + 1)
        val selected = (activeRow == row || activeRow < 0) && (activeColumn == col || activeColumn < 0)
        view.isSelected = selected
        if (selected) {
            val isRange = activeRow < 0 || activeColumn < 0
            view.setSelectionStyle(isRange, solid, rangeHighlightColor)
        } else {
            view.clearSelectionStyle()
        }

        if (cell == null) {
            if (view.text.isNotEmpty()) view.text = ""
            view.border = ""
            view.setBackgroundColor(p.paper)
            view.contentDescription = address
            return
        }

        val content = cell.text
        val style = if (cell.styleIndex in 0 until styles.length()) styles.getJSONObject(cell.styleIndex) else null
        view.contentDescription = "$address, $content"
        view.border = style?.optString("border").orEmpty()
        view.text = content
        view.textSize = 13f * zoom
        view.includeFontPadding = false
        view.fontFeatureSettings = "tnum"
        view.textDirection = View.TEXT_DIRECTION_FIRST_STRONG
        val wrap = style?.optBoolean("wrap") == true
        val pad = if (wrap) scaled(3) else 0
        val padX = scaled(6)
        if (view.paddingLeft != padX || view.paddingTop != pad) {
            view.setPadding(padX, pad, padX, pad)
        }
        val fill = parseHexColor(style?.optString("fill"), p.paper)
        val ink = if (ColorUtils.calculateContrast(p.ink, fill) >= 4.5) p.ink
        else if (Color.luminance(fill) > .18f) Color.BLACK else Color.WHITE
        view.setTextColor(parseHexColor(style?.optString("color"), if (content in workbookErrors) p.danger else ink))
        view.setBackgroundColor(fill)
        val tfStyle = (if (style?.optBoolean("bold") == true) Typeface.BOLD else 0) or
            (if (style?.optBoolean("italic") == true) Typeface.ITALIC else 0)
        view.setTypeface(Typeface.DEFAULT, tfStyle)
        view.paint.isUnderlineText = style?.optBoolean("underline") == true
        view.gravity = (if (wrap) Gravity.TOP else Gravity.CENTER_VERTICAL) or when (style?.optString("align")) {
            "center" -> Gravity.CENTER_HORIZONTAL
            "left" -> Gravity.LEFT
            "right" -> Gravity.RIGHT
            else -> if (rtl) Gravity.RIGHT else Gravity.LEFT
        }
        if (!wrap) {
            view.maxLines = 1
            view.ellipsize = TextUtils.TruncateAt.END
        } else {
            view.maxLines = Int.MAX_VALUE
            view.ellipsize = null
        }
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
        show(address, cells[row]?.get(col)?.text.orEmpty())
        refreshSelectionInPlace()
    }

    private fun bindHeading(view: HeadingView, label: String, row: Int, col: Int) {
        val corner = row < 0 && col < 0
        val marked = !corner && if (row < 0) activeColumn < 0 || activeColumn == col else activeRow < 0 || activeRow == row
        val whole = marked && if (row < 0) activeRow < 0 else activeColumn < 0
        view.headingRow = row
        view.headingCol = col
        view.isCorner = corner
        view.isMarked = marked
        view.text = label
        view.isSelected = marked
        view.typeface = if (marked) Typeface.DEFAULT_BOLD else Typeface.DEFAULT
        view.setTextColor(when { whole -> onAccent; marked -> p.ink; else -> p.muted })
        view.setBackgroundColor(when { whole -> p.accent; marked -> markedBg; else -> p.canvas })
        view.contentDescription = when { corner -> "Select all"; row < 0 -> "Column $label"; else -> "Row $label" }
        view.invalidate()
    }

    private inner class HeadingView(ctx: Context) : TextView(ctx) {
        var headingRow = -1
        var headingCol = -1
        var isCorner = false
        var isMarked = false

        init {
            gravity = Gravity.CENTER
            includeFontPadding = false
            textSize = 11f
        }

        override fun onDraw(canvas: Canvas) {
            super.onDraw(canvas)
            val w = width.toFloat()
            val h = height.toFloat()
            if (isCorner) {
                sharedHeadingPaint.color = p.quiet
                val x = if (rtl) dp(5).toFloat() else w - dp(5)
                cornerPath.reset()
                cornerPath.moveTo(x, h - dp(15))
                cornerPath.lineTo(x, h - dp(5))
                cornerPath.lineTo(x + (if (rtl) dp(10) else -dp(10)), h - dp(5))
                cornerPath.close()
                canvas.drawPath(cornerPath, sharedHeadingPaint)
            } else if (isMarked) {
                sharedHeadingPaint.color = solid
                val size = twoDp.toFloat()
                if (headingRow < 0) canvas.drawRect(0f, h - size, w, h, sharedHeadingPaint)
                else if (rtl) canvas.drawRect(0f, 0f, size, h, sharedHeadingPaint)
                else canvas.drawRect(w - size, 0f, w, h, sharedHeadingPaint)
            }
        }
    }
}

private fun parseHexColor(raw: String?, fallback: Int): Int {
    if (raw == null || raw.length != 7 || raw[0] != '#') return fallback
    return raw.substring(1).toIntOrNull(16)?.or(Color.BLACK) ?: fallback
}

private val workbookErrors = setOf("#DIV/0!", "#N/A", "#NAME?", "#REF!", "#VALUE!", "#NUM!", "#CYCLE!", "#ERROR!")

private class WorkbookCell(
    ctx: Context,
    private val sharedPaint: Paint,
    private val dashedEffect: DashPathEffect,
) : TextView(ctx) {
    var cellRow = 0
    var cellCol = 0
    var border: String = ""
        set(value) {
            if (field != value) {
                field = value
                invalidate()
            }
        }
    private var selectionMode = 0 // 0=none, 1=activeCell, 2=range
    private var selectionColor = 0
    private var rangeColor = 0
    private val unit = resources.displayMetrics.density
    private val selStroke = unit * 2f

    fun setSelectionStyle(isRange: Boolean, activeColor: Int, rangeTint: Int) {
        val nextMode = if (isRange) 2 else 1
        if (selectionMode != nextMode || selectionColor != activeColor || rangeColor != rangeTint) {
            selectionMode = nextMode
            selectionColor = activeColor
            rangeColor = rangeTint
            invalidate()
        }
    }

    fun clearSelectionStyle() {
        if (selectionMode != 0) {
            selectionMode = 0
            invalidate()
        }
    }

    override fun onDraw(canvas: Canvas) {
        super.onDraw(canvas)
        val w = width.toFloat()
        val h = height.toFloat()
        if (border.length == 4) {
            sharedPaint.style = Paint.Style.STROKE
            for (side in 0 until 4) {
                val kind = border[side]
                if (kind == '0') continue
                sharedPaint.strokeWidth = unit * (if (kind == '2') 2f else 1f)
                sharedPaint.pathEffect = if (kind == '3') dashedEffect else null
                val inset = sharedPaint.strokeWidth / 2f
                when (side) {
                    0 -> canvas.drawLine(0f, inset, w, inset, sharedPaint)
                    1 -> canvas.drawLine(w - inset, 0f, w - inset, h, sharedPaint)
                    2 -> canvas.drawLine(0f, h - inset, w, h - inset, sharedPaint)
                    3 -> canvas.drawLine(inset, 0f, inset, h, sharedPaint)
                }
            }
            sharedPaint.pathEffect = null
        }
        if (selectionMode == 2) {
            val prev = sharedPaint.color
            sharedPaint.style = Paint.Style.FILL
            sharedPaint.color = rangeColor
            canvas.drawRect(0f, 0f, w, h, sharedPaint)
            sharedPaint.color = prev
        } else if (selectionMode == 1) {
            val prev = sharedPaint.color
            sharedPaint.style = Paint.Style.STROKE
            sharedPaint.strokeWidth = selStroke
            sharedPaint.color = selectionColor
            val half = selStroke / 2f
            canvas.drawRect(half, half, w - half, h - half, sharedPaint)
            sharedPaint.color = prev
        }
    }
}
