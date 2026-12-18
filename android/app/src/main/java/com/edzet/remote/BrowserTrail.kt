package com.edzet.remote

import android.content.Context
import android.graphics.Rect
import android.graphics.Typeface
import android.graphics.drawable.InsetDrawable
import android.text.TextDirectionHeuristics
import android.view.Gravity
import android.view.View
import android.view.inputmethod.EditorInfo
import android.widget.EditText
import android.widget.LinearLayout
import android.widget.ScrollView
import androidx.core.graphics.ColorUtils
import androidx.core.view.doOnLayout
import androidx.core.widget.doAfterTextChanged
import org.json.JSONArray

internal fun browserTrail(context: Context, nodes: JSONArray): View = BrowserTrail(context, nodes).view

/** Saved, filtered page titles only. The one-based parent can refer to a later page. */
private class BrowserTrail(context: Context, nodes: JSONArray) : StudioUi(context) {
    private val pages = List(nodes.length()) { nodes.getJSONObject(it) }
    private val children = pages.indices.groupBy { pages[it].optInt("parent") - 1 }
    private val folded = mutableSetOf<Int>()
    private val active = pages.indexOfFirst { it.optBoolean("active") }
    private val stacks = column()
    private val scroll = ScrollView(ctx).apply { addView(stacks, FULL, WRAP) }
    private val action = icon(R.drawable.project_card_x, p.muted, 48, pad = 17).apply {
        foreground = feedback()
    }
    private val debounce = Runnable { render() }
    private val search = EditText(ctx).apply {
        hint = "Search pages"
        setHintTextColor(p.muted)
        setTextColor(p.ink)
        textSize = 12f
        textDirection = View.TEXT_DIRECTION_FIRST_STRONG
        background = null
        setPadding(dp(6), 0, 0, 0)
        setSingleLine()
        imeOptions = EditorInfo.IME_ACTION_DONE or EditorInfo.IME_FLAG_NO_PERSONALIZED_LEARNING
        importantForAutofill = View.IMPORTANT_FOR_AUTOFILL_NO
        minimumHeight = dp(48)
        doAfterTextChanged {
            removeCallbacks(debounce)
            if (isAttachedToWindow && !it.isNullOrEmpty()) postDelayed(debounce, 150)
            else render()
        }
    }
    private val filter = row().apply {
        addView(icon(R.drawable.ic_search, p.muted, 13))
        fill(search)
        addView(action)
        fun outline(focused: Boolean) {
            background = InsetDrawable(surface(p.container, 16, if (focused) p.focusRing else 0), 0, dp(9), 0, dp(9))
            setPadding(dp(10), 0, dp(2), 0)
        }
        outline(false)
        search.setOnFocusChangeListener { _, focused -> outline(focused) }
    }
    val view = column().apply {
        label("Browser Trail", TypeScale.LabelLarge, p.muted).setPadding(dp(4), dp(4), 0, 0)
        addView(filter, FULL, WRAP)
        fill(scroll)
        render()
    }

    private fun render() {
        val query = search.text.toString().trim()
        stacks.removeAllViews()
        var current: View? = null
        val visited = mutableSetOf<Int>()
        fun group(root: Int) {
            if (query.isNotEmpty() && !pages[root].optString("title").contains(query, ignoreCase = true)) return
            val grouped = query.isEmpty() && !children[root].isNullOrEmpty()
            val stack = column().apply {
                background = surface(ColorUtils.blendARGB(p.canvas, p.container, .62f), 14, p.line)
                if (grouped) inset(4, 4, 4)
            }
            val pending = ArrayDeque<Int>()
            pending.add(root)
            while (pending.isNotEmpty()) {
                val index = pending.removeLast()
                if (!visited.add(index)) continue
                val page = pages[index]
                val title = page.optString("title").ifBlank { "Untitled page" }
                val branch = if (grouped) children[index].orEmpty() else emptyList()
                val item = pageRow(index, title, grouped, index == root, branch.size)
                if (index == active) current = item
                if (stack.childCount > 0) stack.space(3)
                stack.addView(item, FULL, WRAP)
                if (index !in folded) pending.addAll(branch.asReversed())
            }
            if (stack.childCount > 0) {
                stacks.addView(stack, FULL, WRAP)
                stacks.space(6)
            }
        }
        // Walk folded descendants too when filtering. Guard malformed cycles without recursion.
        for (i in pages.indices) {
            if (query.isNotEmpty() || pages[i].optInt("parent") - 1 !in pages.indices) group(i)
        }
        if (query.isEmpty() && folded.isEmpty()) {
            for (i in pages.indices) if (i !in visited) group(i)
        }
        if (stacks.childCount == 0) {
            stacks.label(if (query.isEmpty()) "No pages yet" else "No matches", TypeScale.BodySmall, p.muted)
                .apply {
                    gravity = Gravity.CENTER
                    textAlignment = View.TEXT_ALIGNMENT_GRAVITY
                    setPadding(0, dp(10), 0, 0)
                    accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
                }
        }
        val clear = search.text.isNotEmpty()
        action.visibility = if (clear || (active >= 0 && current == null)) View.VISIBLE else View.GONE
        action.contentDescription = if (clear) "Clear search" else "Reveal active tab"
        action.setImageResource(if (clear) R.drawable.project_card_x else R.drawable.browser_locate)
        action.setColorFilter(if (clear) p.muted else p.accent)
        action.setOnClickListener {
            if (clear) {
                search.text.clear()
                search.requestFocus()
            } else {
                var i = active
                val seen = mutableSetOf<Int>()
                while (i in pages.indices && seen.add(i)) {
                    i = pages[i].optInt("parent") - 1
                    folded.remove(i)
                }
                render()
            }
        }
        if (query.isNotEmpty()) scroll.scrollTo(0, 0)
        else current?.doOnLayout { it.requestRectangleOnScreen(Rect(0, 0, it.width, it.height), true) }
    }

    private fun pageRow(index: Int, title: String, grouped: Boolean, root: Boolean, count: Int) = row().apply {
        val selected = index == active
        val radius = if (grouped) 10 else 14
        if (selected) {
            val fill = if (p.dark) ColorUtils.blendARGB(p.canvas, p.ink, .12f) else p.elevated
            background = surface(fill, radius, ColorUtils.setAlphaComponent(p.ink, 82))
        } else if (!root) background = surface(p.canvas, radius)
        fill(column().apply {
            inset(10, 7, 7)
            label(title, lines = 2).apply {
                textSize = 13f
                includeFontPadding = false
                if (selected || (grouped && root)) typeface = Typeface.create(typeface, 600, false)
            }
            space(3)
            addView(row().apply {
                val rtl = TextDirectionHeuristics.FIRSTSTRONG_LTR.isRtl(title, 0, title.length)
                if (rtl) gravity = Gravity.END or Gravity.CENTER_VERTICAL
                addView(icon(R.drawable.tree_globe, p.muted, 13))
                val parent = pages[index].optInt("parent")
                val metadata = buildString {
                    append("Page ${index + 1}")
                    if (parent in 1..pages.size) append("  ·  From page $parent")
                    if (selected) append("  ·  Active")
                }
                addView(text(metadata, color = p.muted).apply {
                    textSize = 11f
                    includeFontPadding = false
                    setPadding(dp(5), 0, 0, 0)
                })
            }, FULL, WRAP)
        })
        if (count > 0) addView(row().apply {
            val closed = index in folded
            minimumWidth = dp(48)
            minimumHeight = dp(48)
            gravity = Gravity.CENTER
            background = InsetDrawable(surface(ColorUtils.setAlphaComponent(p.ink, 18), 12),
                0, dp(13), 0, dp(13))
            inset(6)
            foreground = feedback()
            contentDescription = (if (closed) "Expand " else "Collapse ") + title + ", $count " +
                if (count == 1) "direct child" else "direct children"
            addView(text(count.toString()).apply { textSize = 11f })
            addView(icon(R.drawable.project_card_chevron_down, p.ink, 13).apply {
                rotation = if (closed) -90f else 0f
            })
            setOnClickListener {
                if (closed) folded.remove(index) else folded.add(index)
                render()
            }
        }, LinearLayout.LayoutParams(WRAP, WRAP).apply { marginEnd = dp(6) })
    }
}
