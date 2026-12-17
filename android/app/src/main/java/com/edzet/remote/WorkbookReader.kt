package com.edzet.remote

import android.content.Context
import android.graphics.Typeface
import android.text.TextUtils
import android.view.Gravity
import android.view.View
import android.widget.FrameLayout
import android.widget.HorizontalScrollView
import android.widget.LinearLayout
import android.widget.TextView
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
    val panel = FrameLayout(context)
    fun label(size: Float) = TextView(context).apply {
        textSize = size
        setTextColor(p.ink)
        gravity = Gravity.CENTER
        includeFontPadding = false
        maxLines = 1
        textDirection = View.TEXT_DIRECTION_FIRST_STRONG
    }
    val address = label(12f).apply {
        typeface = Typeface.create(Typeface.MONOSPACE, Typeface.BOLD)
        setAutoSizeTextTypeUniformWithConfiguration(8, 12, 1, android.util.TypedValue.COMPLEX_UNIT_SP)
    }
    val value = label(13f).apply {
        typeface = Typeface.MONOSPACE
        setPadding(dp(12), 0, dp(12), 0)
        setTextIsSelectable(true)
        gravity = Gravity.CENTER_VERTICAL or Gravity.START
    }
    val scroller = HorizontalScrollView(context).apply {
        isHorizontalScrollBarEnabled = false
        addView(value, WRAP, FULL)
    }
    val formula = row().apply {
        setBackgroundColor(p.paper)
        addView(address, dp(88), FULL)
        addView(View(ctx).apply { setBackgroundColor(p.bezel) }, dp(1), dp(18))
        addView(label(14f).apply {
            text = "fx"
            typeface = Typeface.create(Typeface.SERIF, Typeface.BOLD_ITALIC)
            setTextColor(p.muted)
        }, dp(38), FULL)
        addView(View(ctx).apply { setBackgroundColor(p.bezel) }, dp(1), dp(18))
        addView(scroller, LinearLayout.LayoutParams(0, FULL, 1f))
    }
    val readout = label(11f).apply {
        ellipsize = TextUtils.TruncateAt.END
        maxWidth = dp(128)
        setPadding(dp(6), 0, dp(6), 0)
        typeface = Typeface.DEFAULT_BOLD
    }
    val ref = label(11f).apply { setTextColor(p.muted) }
    val divider = View(ctx).apply { setBackgroundColor(p.line) }
    val tabs = SheetTabs(context, List(sheets.length()) { sheets.getJSONObject(it).getString("name") }) { index ->
        panel.removeAllViews()
        panel.addView(WorkbookGrid(context, sheets.getJSONObject(index), styles) { name, content ->
            address.text = name
            value.text = content
            scroller.scrollTo(0, 0)
            ref.text = if (content.isEmpty()) "" else "$name  "
            divider.visibility = if (content.isEmpty()) View.GONE else View.VISIBLE
            readout.text = content
        }.render(), FULL, FULL)
    }
    tabs.select(reply.optInt("active").coerceIn(0, sheets.length() - 1))
    column().apply {
        layoutDirection = View.LAYOUT_DIRECTION_LTR
        setBackgroundColor(p.canvas)
        if (reply.optBoolean("truncated")) label("Showing part of this file", color = p.muted)
        addView(formula, FULL, dp(32))
        addView(View(ctx).apply { setBackgroundColor(p.line) }, FULL, dp(1))
        fill(panel)
        addView(View(ctx).apply { setBackgroundColor(p.line) }, FULL, dp(1))
        addView(row().apply {
            addView(tabs, LinearLayout.LayoutParams(0, FULL, 1f))
            addView(ref)
            addView(divider, dp(1), dp(14))
            addView(readout)
        }, FULL, dp(27))
    }
}
