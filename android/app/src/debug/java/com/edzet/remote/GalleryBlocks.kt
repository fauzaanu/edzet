package com.edzet.remote

import android.view.View
import android.widget.LinearLayout
import android.widget.RadioGroup
import androidx.core.view.children
import java.time.Instant

internal fun StudioUi.usagePanel() = UsageFooterView(ctx) {}.apply {
    val now = Instant.parse("2026-04-03T10:00:00Z")
    val providers = listOf(
        UsageEntryModel("codex", "Codex", true, quota = listOf(
            UsageWindowModel("Weekly", 85, resetAt = "2026-04-09T17:00:00Z"),
        )),
        UsageEntryModel("antigravity", "Antigravity", true, quota = listOf(
            UsageWindowModel("5-hour", 100, "Gemini Models", "2026-04-03T14:47:00Z"),
            UsageWindowModel("Weekly", 3, "Gemini Models", "2026-04-08T01:00:00Z"),
            UsageWindowModel("5-hour", 100, "Claude & GPT", "2026-04-03T14:47:00Z"),
            UsageWindowModel("Weekly", 99, "Claude & GPT", "2026-04-07T09:00:00Z"),
        )),
    )
    render(providers, now.toEpochMilli())
    setExpanded(true)
    // The native footer owns the meters and countdowns. Add the catalog's plan and hide
    // controls to its tagged provider sections only in this debug example.
    for (entry in providers) {
        val section = findViewWithTag<LinearLayout>(entry)
        val heading = section.getChildAt(0) as LinearLayout
        val pro = entry.harness == "codex"
        heading.addView(text(if (pro) "Pro Lite" else "Local CLI", TypeScale.LabelLarge,
            if (pro) p.accent else p.muted).apply {
            background = surface(if (pro) p.accentTint else p.paper, EdzetUi.UI_RADIUS)
            setPadding(dp(8), dp(3), dp(8), dp(3))
        })
        heading.addView(actionIcon(R.drawable.ic_eye_off, "Hide ${entry.name}", 48) {
            section.visibility = View.GONE
        })
    }
}

internal fun StudioUi.projectsExplorer(draftTitle: String) = column().apply {
    val notes = Document("notes", "Field notes", "note", metric = "420 words")
    val draft = Document("draft", draftTitle, "note", metric = "308 words", folderId = "drafts")
    val deck = Document("deck", "Morning crossing", "presentation", metric = "11 slides", folderId = "drafts")
    val plan = Document("plan", "Survey schedule", "spreadsheet", metric = "2 sheets")
    val project = Project("coast", "Coastal survey", listOf(notes, draft, deck, plan), chats = 2,
        folders = mapOf("drafts" to "Drafts"), activeId = notes.id)
    addView(FilesHeaderBar(ctx, true, onConnection = {}, onSearch = {}, onFilter = {}), FULL, dp(48))
    addView(column().apply {
        inset(12, 4, 12)
        addView(ProjectWorkspaceCard(ctx, project, onAdd = {}, onProjectMenu = {}, onOpen = {},
            onFileMenu = { _, _ -> }).apply {
            submitRows(listOf(ProjectRow.File(notes), ProjectRow.File(plan), ProjectRow.Folder("drafts", "Drafts"),
                ProjectRow.File(draft), ProjectRow.File(deck)), showDetails = true)
        })
        addView(InactiveProjectCard(ctx, DesktopProject("launch", "Q4 Launch Deck", 7)) {})
        addView(InactiveProjectCard(ctx, DesktopProject("personal", "Personal", 4)) {})
    }, FULL, WRAP)
}

internal fun StudioUi.aiChatPanel(title: String) = column().apply {
    val codex = ChatChoice("codex", "Codex")
    addView(ChatTopHeaderView(ctx, "Chat", title, true, 1, codex.id,
        onSwitch = {}, onAgents = {}, onFollow = {}, onHistory = {}, onNewChat = {}), FULL, WRAP)
    addView(column().apply {
        inset(16, 16, 4)
        addView(transcriptBubble("Check the survey totals and update the summary."))
        space(14)
        addView(transcriptIdentity("codex", "GPT-5", codex), FULL, WRAP)
        addView(CompactToolGroupView(ctx, CompactGroup(
            ChatActivity("thought", "Thought", "done", "", true, 8),
            listOf(ChatActivity("read", "Read file", "done", ""),
                ChatActivity("edit", "Edit files", "running", "")),
        ), expanded = true), FULL, WRAP)
        space(8)
        addView(transcriptReply("The totals match. I’m adding the final count to the summary."), FULL, WRAP)
        space(16)
        addView(ActiveRunActionsView(ctx, {}, {}).apply { bind(true, true) }, FULL, WRAP)
    }, FULL, WRAP)
    addView(composerPanel(
        composerField().apply { setText("Keep it under 100 words.") },
        View(ctx).apply { visibility = View.GONE }, View(ctx).apply { visibility = View.GONE },
        ChatModelButton(ctx).apply { selection(codex, "GPT-5", "Low") },
        ComposerAction(ctx).apply { update(true, false, false, true) },
        ComposerTools(ctx, {}, {}, {}, {}),
    ), FULL, WRAP)
}

internal fun StudioUi.subagentsPanel() = column().apply {
    inset(12, 12, 12)
    label("Sub-agents", TypeScale.TitleMedium)
    space(8)
    addView(SubagentGroupView(ctx, provider = {
        if (it.id == "review") ChatChoice("codex", "Codex") else ChatChoice("claude", "Claude")
    }, onInspect = {}).apply {
        bind(listOf(
            AgentTask("review", "Check totals", "running", "", "review", "GPT-5", 14000),
            AgentTask("copy", "Review Dhivehi", "done", "", "research", "Sonnet 4", 9000),
        ))
    }, FULL, WRAP)
}

private fun StudioUi.blockTabs(label: String, choices: List<String>) =
    segmentedControl(label, choices, 0) {}.apply {
        children.forEach { it.layoutParams = RadioGroup.LayoutParams(0, WRAP, 1f) }
    }

internal fun StudioUi.browserPanel() = column().apply {
    // Remote shows the active page. Use shared controls for the catalog's tab strip.
    addView(row().apply {
        inset(12, 8)
        fill(blockTabs("Browser tabs", listOf("Field notes", "Edzet")))
        addView(actionIcon(R.drawable.tree_plus, "New tab", 48) {})
        addView(actionIcon(R.drawable.history_close, "Close tab", 48) {})
    }, FULL, WRAP)
    addView(BrowserChromeView(ctx, onAction = {}, onInput = {}).apply {
        render(BrowserChromeState(expanded = true, title = "Field notes", host = "notes.example",
            canBack = true, mobileFit = true))
    }, FULL, WRAP)
}

// HistoryPanel is specific to chat threads. Compose the document timeline from StudioUi rows.
internal fun StudioUi.revisionHistory() = column().apply {
    addView(toolbar("History") {}, FULL, WRAP)
    addView(column().apply {
        inset(12, 8, 12)
        addView(row().apply {
            fill(field("Snapshot name"))
            addView(View(ctx), dp(8), 1)
            addView(button("Save", 0) {})
        }, FULL, WRAP)
        addView(blockTabs("Filter revisions", listOf("All", "AI", "Manual")), FULL, WRAP)
        space(8)
        label("Today", TypeScale.LabelLarge, p.muted)
        space(8)
        val revisions = column()
        fun revision(name: String, detail: String, ai: Boolean = false, current: Boolean = false) {
            revisions.addView(ShellRow(ctx, 56).apply {
                inset(10)
                bind(name, detail, if (ai) R.drawable.activity_sparkles else R.drawable.history_pencil,
                    if (current) p.accent else p.muted)
                isSelected = current
                if (current) background = surface(p.tint, EdzetUi.UI_RADIUS)
            }, revisions.rowParams(UI_ROW_GAP))
        }
        revision("Revised opening", "You · Just now", current = true)
        revision("Checked references", "AI · 12m ago", ai = true)
        revision("Dhivehi translation", "AI · 26m ago", ai = true)
        revision("Morning survey", "You · 1h ago")
        addView(revisions, FULL, WRAP)
    }, FULL, WRAP)
}

internal fun StudioUi.workspaceChrome() = column().apply {
    addView(toolbar("Workspace").apply {
        action(R.drawable.ic_search, "Search") {}
        action(R.drawable.ic_history, "History") {}
    }, FULL, WRAP)
    addView(ReaderTopBarView(ctx, "Field notes", ProjectFileType.DOC, {}, {}, {}, {}, {}), FULL, WRAP)
    addView(column().apply {
        inset(20, 20, 20)
        setBackgroundColor(p.paper)
        label("The morning crossing", TypeScale.TitleMedium)
        space(8)
        label("We left before the first ferry, just as the tide began to turn.")
    }, FULL, WRAP)
    addView(DocumentModeBarView(ctx, "pages", "3 / 12", {}, onPageJump = {},
        modes = listOf("pages", "design", "source")), FULL, WRAP)
    addView(StudioNavBar(ctx, Tab.WORKSPACE, runningAgents = 1) {})
}
