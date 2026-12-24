package com.edzet.remote

import android.content.Context
import androidx.appcompat.app.AlertDialog
import org.json.JSONObject

internal fun JSONObject.objects(key: String): List<JSONObject> {
    val rows = optJSONArray(key) ?: return emptyList()
    return (0 until rows.length()).mapNotNull(rows::optJSONObject)
}

internal class QuickSwitcher(private val ctx: Context) {
    fun open(
        project: Project, remote: Remote, recent: List<String>, file: (Document) -> Unit,
        chat: (ChatThread) -> Unit, switch: (DesktopProject) -> Unit, showProjects: Boolean = false,
    ): AlertDialog {
        lateinit var dialog: AlertDialog
        val canSwitch = remote.supports("projects")
        val content = QuickSwitcherView(ctx, project, recent,
            onFile = { dialog.dismiss(); file(it) },
            onChat = { dialog.dismiss(); chat(it) },
            onProject = {
                dialog.dismiss()
                if (!it.active && it.id != project.id) switch(it)
            },
            initial = if (canSwitch && (project.noProject || showProjects)) QuickSwitcherView.Section.PROJECTS
                else QuickSwitcherView.Section.RECENT)
        dialog = SheetHost(ctx).open("Quick switcher", content)
        if (canSwitch) remote.send("projects", project, null) { reply ->
            if (dialog.isShowing) content.setProjects(reply.desktopProjects())
        } else content.setProjects(emptyList())
        if (!project.noProject) remote.send("threads", project, null, fields = mapOf("cursor" to "")) { reply ->
            if (!dialog.isShowing) return@send
            content.setChats(reply.objects("items").map { row ->
                ChatThread(row.optString("id"), row.optString("title").ifBlank { "New chat" },
                    ChatSettings(row.optString("harness"), row.optString("model"), row.optString("effort")))
            })
        } else content.setChats(emptyList())
        return dialog
    }
}
