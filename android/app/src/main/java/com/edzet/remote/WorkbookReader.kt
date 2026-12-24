package com.edzet.remote

import android.content.Context
import android.view.Gravity
import android.view.View
import android.widget.FrameLayout
import org.json.JSONArray
import org.json.JSONObject

// Older bounded previews carry inline styles instead of a workbook style table.
internal fun workbookPreviewView(context: Context, reply: JSONObject): View {
    if (reply.has("styles")) return workbookView(context, reply)
    val styles = JSONArray()
    val sheets = JSONArray()
    val source = reply.optJSONArray("sheets") ?: JSONArray()
    for (i in 0 until source.length()) {
        val sheet = source.getJSONObject(i)
        val cells = JSONArray()
        val rows = sheet.optJSONArray("rows") ?: JSONArray()
        for (r in 0 until rows.length()) {
            val row = rows.getJSONArray(r)
            for (c in 0 until row.length()) {
                val style = row.getJSONObject(c)
                val value = style.optString("text")
                cells.put(JSONArray().put(r).put(c).put(value).put(styles.length()))
                styles.put(if (style.optString("align").isEmpty() && value.toDoubleOrNull() != null)
                    JSONObject(style.toString()).put("align", "right") else style)
            }
        }
        sheets.put(JSONObject().put("name", sheet.optString("name")).put("rtl", sheet.optBoolean("rtl")).put("cells", cells))
    }
    return workbookView(context, JSONObject().put("sheets", sheets).put("styles", styles)
        .put("active", reply.optInt("active")).put("truncated", reply.optBoolean("truncated")))
}

internal fun workbookView(context: Context, reply: JSONObject): View = with(StudioUi(context)) {
    val sheets = reply.optJSONArray("sheets")
    val styles = reply.optJSONArray("styles")
    if (sheets == null || sheets.length() == 0 || styles == null) {
        return text("No saved content", color = p.muted).apply { setBackgroundColor(p.canvas) }
    }
    val cachedViews = HashMap<Int, Pair<View, Pair<String, String>>>()
    buildWorkbookChrome(
        sheetNames = List(sheets.length()) { sheets.getJSONObject(it).getString("name") },
        activeIndex = reply.optInt("active").coerceIn(0, sheets.length() - 1),
        truncated = reply.optBoolean("truncated"),
        mountSheet = { index, panel, showFormula ->
            panel.removeAllViews()
            val cached = cachedViews[index]
            if (cached != null) {
                panel.addView(cached.first, FULL, FULL)
                showFormula(cached.second.first, cached.second.second)
            } else {
                var lastFormula = "A1" to ""
                val gridView = WorkbookGrid(context, sheets.getJSONObject(index), styles) { name, content ->
                    lastFormula = name to content
                    cachedViews[index]?.let { cachedViews[index] = it.first to lastFormula }
                    showFormula(name, content)
                }.render()
                cachedViews[index] = gridView to lastFormula
                panel.addView(gridView, FULL, FULL)
            }
        },
    )
}

internal fun workbookSliceView(
    context: Context,
    bundle: WorkbookSliceBundle,
    fetchSlice: (sheetIndex: Int, rowStart: Int, rowCount: Int, done: (JSONObject?) -> Unit) -> Unit,
): View = with(StudioUi(context)) {
    val state = bundle.state
    if (state.sheets.isEmpty()) {
        return text("No saved content", color = p.muted).apply { setBackgroundColor(p.canvas) }
    }
    val cachedGrids = HashMap<Int, Triple<WorkbookGrid, View, Pair<String, String>>>()
    val loadingMore = HashSet<Int>()
    var currentTab = -1

    fun mountLoaded(index: Int, panel: FrameLayout, showFormula: (String, String) -> Unit) {
        panel.removeAllViews()
        val cached = cachedGrids[index]
        if (cached != null) {
            panel.addView(cached.second, FULL, FULL)
            showFormula(cached.third.first, cached.third.second)
            return
        }
        val slice = state.sheet(index)
        var lastFormula = "A1" to ""
        lateinit var grid: WorkbookGrid
        grid = WorkbookGrid(
            context = context,
            indexed = IndexedSheet.fromSlice(slice),
            styles = bundle.styles,
            show = { name, content ->
                lastFormula = name to content
                cachedGrids[index]?.let { cachedGrids[index] = Triple(it.first, it.second, lastFormula) }
                showFormula(name, content)
            },
            onNearBottom = {
                val s = state.sheet(index)
                if (s.hasMore && loadingMore.add(index)) {
                    fetchSlice(index, s.loadedRows, 150) { reply ->
                        loadingMore.remove(index)
                        if (reply != null && reply.optBoolean("ok")) {
                            bundle.appendSliceReply(reply)
                            grid.refreshFromSlice(state.sheet(index))
                        }
                    }
                }
            },
        )
        val view = grid.render()
        cachedGrids[index] = Triple(grid, view, lastFormula)
        panel.addView(view, FULL, FULL)
    }

    buildWorkbookChrome(
        sheetNames = state.sheets.map { it.name },
        activeIndex = state.activeIndex.coerceIn(0, state.sheets.lastIndex),
        truncated = bundle.truncated,
        mountSheet = { index, panel, showFormula ->
            currentTab = index
            if (state.isLoaded(index)) {
                mountLoaded(index, panel, showFormula)
            } else {
                panel.removeAllViews()
                panel.addView(column().apply {
                    gravity = Gravity.CENTER
                    progress()
                    addView(text("Loading ${state.sheet(index).name}…", TypeScale.BodySmall, p.muted).apply {
                        gravity = Gravity.CENTER
                        setPadding(dp(16), dp(12), dp(16), dp(12))
                    }, FULL, WRAP)
                }, FULL, FULL)
                fetchSlice(index, 0, 150) { reply ->
                    if (reply != null && reply.optBoolean("ok")) {
                        bundle.appendSliceReply(reply)
                        if (currentTab == index) mountLoaded(index, panel, showFormula)
                    } else if (currentTab == index) {
                        panel.removeAllViews()
                        panel.addView(text("Couldn’t load this sheet.", TypeScale.BodySmall, p.muted).apply {
                            gravity = Gravity.CENTER
                        }, FULL, FULL)
                    }
                }
            }
        },
    )
}

private fun StudioUi.buildWorkbookChrome(
    sheetNames: List<String>,
    activeIndex: Int,
    truncated: Boolean,
    mountSheet: (Int, FrameLayout, (String, String) -> Unit) -> Unit,
): View {
    val panel = FrameLayout(ctx)
    val formula = WorkbookHeaderBarView(ctx)
    var selected = activeIndex
    fun select(index: Int) {
        selected = index
        formula.showFormula("", "")
        mountSheet(index, panel) { cell, content ->
            if (selected == index) formula.showFormula(cell, content)
        }
    }
    lateinit var tabs: WorkbookSheetTabsView
    tabs = WorkbookSheetTabsView(ctx, sheetNames, activeIndex, ::select, onSheetList = {
        androidx.appcompat.app.AlertDialog.Builder(ctx)
            .setTitle("All sheets")
            .setSingleChoiceItems(sheetNames.toTypedArray(), selected) { dialog, index ->
                dialog.dismiss()
                tabs.select(index)
            }.show()
    })
    select(activeIndex)
    return column().apply {
        layoutDirection = View.LAYOUT_DIRECTION_LTR
        setBackgroundColor(p.canvas)
        if (truncated) label("Showing part of this file", color = p.muted)
        addView(formula, FULL, WRAP)
        fill(panel)
        addView(tabs, FULL, WRAP)
    }
}
