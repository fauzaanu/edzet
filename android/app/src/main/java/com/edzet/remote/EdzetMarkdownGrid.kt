package com.edzet.remote

import android.content.Context
import android.view.View
import android.view.ViewGroup
import kotlin.math.roundToInt

// Equal-width document columns, including merged cells. Each cell sets a
// minimum for the bottom of its last row relative to the top of its first.
internal class EdzetMarkdownGrid(
    context: Context, private val columns: Int, rows: Int, private val rtl: Boolean,
    private val bordered: Boolean, line: Int,
) : ViewGroup(context) {
    private data class Cell(val view: View, val row: Int, val col: Int, val endRow: Int, val endCol: Int)
    private val cells = mutableListOf<Cell>()
    private val y = IntArray(rows + 1)
    private val hairline = resources.displayMetrics.density.roundToInt()
    private val edge = if (bordered) hairline else 0

    init { setBackgroundColor(line) }

    fun cell(view: View, row: Int, col: Int, height: Int, width: Int) {
        cells.add(Cell(view, row, col, row + height.coerceIn(1, y.lastIndex - row), col + width.coerceIn(1, columns - col)))
        addView(view)
    }

    private fun x(column: Int, width: Int) = (width - edge) * column / columns

    override fun onMeasure(widthMeasureSpec: Int, heightMeasureSpec: Int) {
        val width = resolveSize((64 * resources.displayMetrics.density * columns).roundToInt(), widthMeasureSpec)
        y.fill(edge)
        var last = 0
        for (cell in cells) {
            while (last < cell.row) {
                y[last + 1] = maxOf(y[last], y[last + 1])
                last++
            }
            val w = x(cell.endCol, width) - x(cell.col, width) - edge
            cell.view.measure(MeasureSpec.makeMeasureSpec(w.coerceAtLeast(0), MeasureSpec.EXACTLY), 0)
            y[cell.endRow] = maxOf(y[cell.endRow], y[cell.row] + cell.view.measuredHeight + hairline)
        }
        for (i in last until y.lastIndex) y[i + 1] = maxOf(y[i], y[i + 1])
        setMeasuredDimension(width, y.last())
    }

    override fun onLayout(changed: Boolean, left: Int, top: Int, right: Int, bottom: Int) {
        for (cell in cells) {
            val start = edge + x(cell.col, width)
            val end = x(cell.endCol, width)
            cell.view.layout(if (rtl) width - end else start, y[cell.row],
                if (rtl) width - start else end, y[cell.endRow] - hairline)
        }
    }
}
