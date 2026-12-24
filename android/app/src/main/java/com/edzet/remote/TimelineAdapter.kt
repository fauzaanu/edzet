package com.edzet.remote

import android.content.Context
import android.view.View
import android.view.ViewGroup
import android.widget.FrameLayout
import android.widget.TextView
import androidx.core.view.doOnNextLayout
import androidx.recyclerview.widget.LinearLayoutManager
import androidx.recyclerview.widget.RecyclerView
import java.util.concurrent.Executors

internal class TimelineRow(val key: String, val content: Any, val bind: () -> View)

internal class TimelineAdapter(context: Context) :
    RecyclerView.Adapter<TimelineAdapter.Holder>() {
    private var rows = emptyList<TimelineRow>()
    val hasLive get() = rows.any { it.key == "live" }
    override fun getItemCount() = rows.size

    class Holder(val box: FrameLayout) : RecyclerView.ViewHolder(box)

    private val ui = StudioUi(context)
    val list = RecyclerView(context).apply {
        layoutManager = LinearLayoutManager(context)
        itemAnimator = null
        setPadding(ui.dp(16), ui.dp(8), ui.dp(16), ui.dp(20))
        clipToPadding = false
        adapter = this@TimelineAdapter
    }

    override fun onCreateViewHolder(parent: ViewGroup, viewType: Int) =
        Holder(FrameLayout(parent.context).apply {
            layoutParams = RecyclerView.LayoutParams(FULL, WRAP)
            setPadding(0, ui.dp(10), 0, ui.dp(10))
        })

    override fun onBindViewHolder(holder: Holder, position: Int) {
        holder.box.removeAllViews()
        val view = rows[position].bind()
        (view.parent as? ViewGroup)?.removeView(view)
        holder.box.addView(view, FULL, WRAP)
    }

    fun latest() {
        if (itemCount == 0) return
        list.scrollToPosition(itemCount - 1)
        list.doOnNextLayout {
            if (list.scrollState == RecyclerView.SCROLL_STATE_IDLE && list.canScrollVertically(1))
                list.scrollBy(0, list.computeVerticalScrollRange())
        }
    }

    fun replace(rows: List<TimelineRow>, follow: Boolean = !list.canScrollVertically(1)) {
        // Preserve unchanged holders (including selected text). Normal streaming
        // changes only the live TextView and bypasses this path entirely.
        val previous = this.rows
        fun same(a: TimelineRow, b: TimelineRow) = a.key == b.key && a.content == b.content
        val limit = minOf(previous.size, rows.size)
        var head = 0
        while (head < limit && same(previous[head], rows[head])) head++
        var tail = 0
        while (tail < limit - head && same(previous[previous.lastIndex - tail], rows[rows.lastIndex - tail])) tail++
        this.rows = rows
        val removed = previous.size - head - tail
        val inserted = rows.size - head - tail
        if (removed > 0) notifyItemRangeRemoved(head, removed)
        if (inserted > 0) notifyItemRangeInserted(head, inserted)
        if (follow && (removed > 0 || inserted > 0)) latest()
    }
}

// Keep one formatting job and only the most recent pending snapshot. A slow
// render cannot grow a queue of obsolete prefixes or overwrite a new thread.
internal class LiveMarkdown(private val ui: StudioUi, private val view: TextView, private val updated: () -> Unit) {
    private var waiting: String? = null
    private var working = false
    private var generation = 0
    private val main = android.os.Handler(android.os.Looper.getMainLooper())
    fun reset() {
        generation++
        waiting = null
        view.text = ""
    }
    fun offer(text: String) {
        if (working) {
            waiting = text
            return
        }
        working = true
        val token = generation
        worker.execute {
            val styled = runCatching { ui.transcriptMarkdown(text) }.getOrDefault(text)
            main.post {
                if (token == generation) {
                    view.text = styled
                    updated()
                }
                working = false
                val next = waiting
                waiting = null
                if (next != null) offer(next)
            }
        }
    }
    companion object { private val worker = Executors.newSingleThreadExecutor() }
}
