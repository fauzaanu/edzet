package com.edzet.remote

import android.content.Context
import android.view.View
import android.widget.EditText
import android.widget.LinearLayout
import android.widget.ListView
import android.widget.TextView
import androidx.core.view.descendants
import org.junit.Test

class ComponentShot_ShellTest {
    private val files = listOf(
        Document("brief", "Fieldwork brief", "note", "Planning", metric = "1,248 words"),
        Document("deck", "Reef survey highlights", "presentation", "Presentations", metric = "14 slides"),
        Document("budget", "Expedition budget", "spreadsheet", "Operations", metric = "3 sheets"),
        Document("map", "Sampling sites", "canvas", "Fieldwork"),
        Document("notes", "ދިވެހި ނޯޓްތައް — 2026", "note", "Fieldwork"),
        Document("log", "Dive log", "spreadsheet", "Fieldwork"),
        Document("review", "Research review", "presentation", "Presentations"),
    )
    private val project = Project("reef", "Reef survey", files.take(3))

    private fun launcher(ctx: Context, current: Project = project, online: Boolean = true) =
        WorkspaceLauncherView(ctx, current, online, onSwitch = {}, onConnection = {}, onOpen = {}, onCreate = {})

    @Test fun launcher() {
        ComponentShotHelper.captureBothThemes("shell-launcher", 412, 892) { ctx, _ ->
            with(StudioUi(ctx)) {
                column().apply {
                    fill(launcher(ctx))
                    val nav = StudioNavBar(ctx, Tab.WORKSPACE, runningAgents = 2) {}
                    addView(nav)
                    nav.setImeVisible(true)
                    check(nav.visibility == View.GONE)
                    nav.setImeVisible(false)
                    addOnLayoutChangeListener { _, _, _, _, _, _, _, _, _ ->
                        check(nav.height == dp(64) && nav.bottom == height)
                        check(nav.getChildAt(Tab.WORKSPACE.ordinal).isSelected)
                        check(nav.descendants.filterIsInstance<TextView>().any { it.text == "2" && it.width > 0 })
                    }
                }
            }
        }
    }

    @Test fun reconnecting() {
        ComponentShotHelper.captureBothThemes("shell-reconnecting", 412, 892) { ctx, _ ->
            with(StudioUi(ctx)) {
                column().apply {
                    val banner = ReconnectBannerView(ctx, expired = true, onRetry = {}, onScan = {})
                    addView(banner, FULL, WRAP)
                    fill(launcher(ctx, Project("lagoon", "Lagoon study", emptyList()), online = false))
                    addView(StudioNavBar(ctx, Tab.WORKSPACE) {})
                    addOnLayoutChangeListener { _, _, _, _, _, _, _, _, _ ->
                        check(banner.height == dp(44))
                        check(banner.descendants.filterIsInstance<TextView>().any { it.text == "Scan QR" && it.width > 0 })
                        check(descendants.filterIsInstance<TextView>().single { it.text == "New document" }.width < width / 2)
                    }
                }
            }
        }
    }

    @Test fun rail() {
        ComponentShotHelper.captureBothThemes("shell-rail", 800, 640) { ctx, _ ->
            with(StudioUi(ctx)) {
                row().apply {
                    val nav = StudioNavBar(ctx, Tab.WORKSPACE, runningAgents = 2) {}
                    nav.setImeVisible(true)
                    addView(nav)
                    addView(launcher(ctx, project.copy(files = files)), LinearLayout.LayoutParams(0, FULL, 1f))
                    addOnLayoutChangeListener { _, _, _, _, _, _, _, _, _ ->
                        check(nav.visibility == View.VISIBLE && nav.width == dp(72) && nav.height == height)
                        check(nav.orientation == LinearLayout.VERTICAL)
                    }
                }
            }
        }
    }

    @Test fun switcher() {
        ComponentShotHelper.captureBothThemes("shell-switcher", 412, 640) { ctx, _ ->
            val switcher = QuickSwitcherView(ctx, project.copy(files = files), listOf("brief", "deck"),
                onFile = {}, onChat = {}, onProject = {})
            val list = switcher.descendants.filterIsInstance<ListView>().single()
            val search = switcher.descendants.filterIsInstance<EditText>().single()
            switcher.setChats(listOf(ChatThread("draft", "Review the brief", ChatSettings("codex"))))
            switcher.setProjects(listOf(DesktopProject(project.id, project.name, files.size, active = true)))
            switcher.select(QuickSwitcherView.Section.CHATS)
            check(list.count == 1)
            switcher.select(QuickSwitcherView.Section.PROJECTS)
            check(list.count == 1)
            switcher.select(QuickSwitcherView.Section.FILES)
            search.setText("budget")
            check(list.count == 1)
            check(switcher.descendants.single { it.contentDescription == "Clear search" }.performClick())
            check(search.text.isEmpty() && list.count == files.size)
            switcher.select(QuickSwitcherView.Section.RECENT)
            BottomSheetHost(ctx).body("Quick switcher", switcher) {}.apply {
                addOnLayoutChangeListener { _, _, _, _, _, _, _, _, _ ->
                    check(list.childCount >= 3 && list.height > 0)
                }
            }
        }
    }
}
