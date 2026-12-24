package com.edzet.remote

import android.content.Context
import android.view.View
import android.widget.FrameLayout
import android.widget.LinearLayout

internal enum class Tab(val label: String, val symbol: Int) {
    FILES("Files", R.drawable.ic_folder), WORKSPACE("Workspace", R.drawable.tree_file_text),
    CHAT("Chat", R.drawable.tree_message_square)
}

internal data class WorkspaceState(val tab: Tab = Tab.FILES, val width: Int = 360, val online: Boolean = true) {
    val rail get() = width >= 600
    val split get() = width >= 840 && tab != Tab.FILES
    fun visible(item: Tab) = item == tab || split && item != Tab.FILES
}

internal class WorkspaceShell(
    context: Context, navigate: (Tab) -> Unit, retry: () -> Unit, rescan: () -> Unit
) : StudioUi(context) {
    var state = WorkspaceState(width = ctx.resources.configuration.screenWidthDp)
        private set
    private val slots = Tab.entries.associateWith { FrameLayout(ctx) }
    private val panes = row().apply {
        slots.forEach { (tab, slot) ->
            addView(slot, LinearLayout.LayoutParams(0, FULL, if (tab == Tab.CHAT) .82f else 1f))
        }
    }

    private val nav = StudioNavBar(ctx, onNavigate = navigate)
    private val running = mutableSetOf<String>()
    private val banner = ReconnectBannerView(ctx, false, retry, rescan).apply { visibility = View.GONE }
    val view = column().apply {
        layoutDirection = View.LAYOUT_DIRECTION_LTR
        setBackgroundColor(p.chrome)
        addView(banner, FULL, WRAP)
        fill(LinearLayout(ctx).apply {
            addView(panes)
            addView(nav)
        })
    }
    init { resize(state.width) }

    fun setRunningAgents(count: Int) = nav.setRunningAgents(count)
    fun setImeVisible(visible: Boolean) = nav.setImeVisible(visible)

    fun updateRuns(event: RemotePush) {
        if (event.resync) {
            running.clear()
            setRunningAgents(0)
        }
        val data = event.data
        val (key, active) = when (event.topic) {
            Topic.CHAT -> {
                val id = data.optString("threadId")
                if (id.isBlank() || !data.has("running")) return
                "chat:$id" to data.optBoolean("running")
            }
            Topic.SUBAGENT -> {
                val task = AgentTask.parse(data.optJSONObject("task") ?: return)
                if (task.id.isBlank()) return
                "agent:${task.id}" to task.running
            }
            else -> return
        }
        val changed = if (active) running.add(key) else running.remove(key)
        if (changed) setRunningAgents(running.size)
    }

    fun mountLauncher(
        project: Project, recent: List<String>, online: Boolean,
        onOpenFile: (Document) -> Unit, onCreateFile: (String) -> Unit,
        onSwitchProject: () -> Unit, onConnection: () -> Unit,
    ) {
        mount(Tab.WORKSPACE, WorkspaceLauncherView(ctx, project, online,
            onSwitchProject, onConnection, onOpenFile, onCreateFile, recent))
    }

    fun resize(width: Int) {
        state = state.copy(width = width)
        val host = panes.parent as LinearLayout
        host.orientation = if (state.rail) LinearLayout.HORIZONTAL else LinearLayout.VERTICAL
        nav.resize(width)
        if (state.rail) panes.bringToFront() else nav.bringToFront()
        panes.layoutParams = if (state.rail) LinearLayout.LayoutParams(0, FULL, 1f)
            else LinearLayout.LayoutParams(FULL, 0, 1f)
        select(state.tab)
    }
    fun mount(tab: Tab, content: View) {
        val slot = slots.getValue(tab)
        if (slot.getChildAt(0) === content) return
        slot.removeAllViews()
        slot.addView(content, FULL, FULL)
        slot.visibility = if (state.visible(tab)) View.VISIBLE else View.GONE
    }
    fun select(tab: Tab) {
        state = state.copy(tab = tab)
        slots.forEach { (item, slot) ->
            slot.visibility = if (state.visible(item) && slot.childCount > 0) View.VISIBLE else View.GONE
        }
        nav.select(tab)
    }
    fun connected(value: Boolean, expired: Boolean = false) {
        state = state.copy(online = value)
        banner.visibility = if (value) View.GONE else View.VISIBLE
        banner.setExpired(expired)
        if (!value) {
            running.clear()
            setRunningAgents(0)
        }
    }
}
