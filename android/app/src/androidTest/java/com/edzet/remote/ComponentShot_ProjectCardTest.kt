package com.edzet.remote

import android.content.Context
import android.view.View
import android.widget.LinearLayout
import android.widget.TextView
import androidx.core.view.descendants
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.Test

class ComponentShot_ProjectCardTest {
    private val chess = Project(
        id = "chess",
        name = "chess openings",
        files = listOf(
            Document("deck", "The Réti Opening | Think Like a Flank Player", "presentation", metric = "11 slides"),
            Document("web", "Réti Opening Reference", "browser", chats = 1),
        ),
        chats = 1,
        activeId = "deck",
    )

    private fun card(ctx: Context, project: Project) = ProjectWorkspaceCard(
        ctx, project, onAdd = {}, onProjectMenu = {}, onOpen = {}, onFileMenu = { _, _ -> },
    )

    private fun StudioUi.screen(connected: Boolean, content: LinearLayout.() -> Unit) = column().apply {
        layoutDirection = View.LAYOUT_DIRECTION_LTR
        setBackgroundColor(p.chrome)
        addView(FilesHeaderBar(ctx, connected, onConnection = {}, onFilter = {}), FULL, dp(48))
        addView(column().apply {
            inset(12)
            addView(row().apply {
                background = surface(p.hover, 9)
                inset(11)
                addView(icon(R.drawable.ic_search, p.muted, 15))
                fill(text("Search files", TypeScale.BodySmall, p.muted, 1).apply {
                    textSize = 13f
                    setPadding(dp(8), 0, 0, 0)
                })
            }, FULL, dp(36))
            space(12)
            content()
        }, FULL, WRAP)
    }

    @Test fun active() {
        ComponentShotHelper.captureBothThemes("projectcard-active") { ctx, _ ->
            with(StudioUi(ctx)) {
                screen(connected = true) {
                    val active = card(ctx, chess)
                    addView(active)
                    val first = InactiveProjectCard(ctx, DesktopProject("launch", "Q4 Launch Deck", 7)) {}
                    addView(first)
                    addView(InactiveProjectCard(ctx, DesktopProject("dv", "ދިވެހި ލިޔުންތައް", 4)) {})
                    addOnLayoutChangeListener { _, _, _, _, _, _, _, _, _ ->
                        val pane = active.filePane
                        check(active.height < dp(230))
                        check(pane.childCount == 2)
                        check(pane.getChildAt(0).height == dp(44))
                        check(pane.getChildAt(1).top - pane.getChildAt(0).bottom == dp(4))
                        check(first.top - active.bottom == dp(10))
                        val badge = active.descendants.filterIsInstance<TextView>().single { it.text.toString() == "CO" }
                        check(badge.width == dp(38) && badge.height == dp(38))
                    }
                }
            }
        }
    }

    @Test fun recycledFileActionsFollowTheNewDocument() {
        val runner = InstrumentationRegistry.getInstrumentation()
        runner.runOnMainSync {
            var opened: Document? = null
            var menu: Document? = null
            val active = ProjectWorkspaceCard(
                runner.targetContext, chess, onAdd = {}, onProjectMenu = {},
                onOpen = { opened = it }, onFileMenu = { _, doc -> menu = doc },
            )
            active.submitRows(chess.files.map { ProjectRow.File(it) }, workingIds = setOf("deck"))
            val pane = active.filePane
            val first = pane.adapter.getView(0, null, pane)
            check(first.background != null)
            val second = pane.adapter.getView(1, first, pane) as LinearLayout
            check(second === first && second.background == null)
            check(second.descendants.none { it.contentDescription?.contains("Working") == true })
            second.getChildAt(0).performClick()
            second.getChildAt(1).performClick()
            check(opened == chess.files[1] && menu == opened)
        }
    }

    @Test fun working() {
        val notes = Document("notes", "ދިވެހި ނޯޓު · Réti Opening", "note", metric = "420 words", chats = 2)
        val study = Document("study", "Flank openings · ތަމްރީނު", "note", metric = "308 words", folderId = "practice")
        val plan = Document("plan", "ތަމްރީނުގެ ތާވަލު", "spreadsheet", metric = "2 sheets", folderId = "practice")
        val project = chess.copy(files = chess.files + listOf(notes, study, plan), chats = 3)
        val rows = listOf(
            ProjectRow.Pinned,
            ProjectRow.File(notes),
            ProjectRow.File(chess.files[1]),
            ProjectRow.File(chess.files[0]),
            ProjectRow.Folder("practice", "Practice"),
            ProjectRow.File(study),
            ProjectRow.File(plan),
        )
        ComponentShotHelper.captureBothThemes("projectcard-working") { ctx, _ ->
            with(StudioUi(ctx)) {
                screen(connected = false) {
                    val active = card(ctx, project)
                    active.submitRows(rows, workingIds = setOf("web"), showDetails = true, tabCounts = mapOf("web" to 4))
                    addView(active)
                    addOnLayoutChangeListener { _, _, _, _, _, _, _, _, _ ->
                        val pane = active.filePane
                        check(pane.childCount == rows.size)
                        check(pane.descendants.any { it.contentDescription?.contains("Working") == true })
                        check(pane.descendants.any { it.isSelected && it.contentDescription?.contains("11 slides") == true })
                        check(pane.descendants.filterIsInstance<TextView>().any {
                            it.text.toString() == notes.title && it.textDirection == View.TEXT_DIRECTION_FIRST_STRONG
                        })
                    }
                }
            }
        }
    }
}
