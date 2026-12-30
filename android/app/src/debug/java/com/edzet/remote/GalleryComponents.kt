package com.edzet.remote

import android.content.Context
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.widget.CheckBox
import android.widget.LinearLayout
import androidx.appcompat.app.AppCompatDelegate
import androidx.core.view.descendants
import org.json.JSONArray
import org.json.JSONObject

/** The activity and the review exporter share one inventory and the same view factories. */
internal enum class GalleryComponent(
    val label: String,
    val source: String = "StudioUi.kt",
    val isBlock: Boolean = false,
) {
    Button("Buttons"),
    IconButton("Toolbar actions", "ui/ChatKitViews.kt"),
    Input("Text fields"),
    SearchInput("Search"),
    SegmentedControl("Segmented controls", "ui/SegmentedControl.kt"),
    Checkbox("Checkboxes", "ComposerTools.kt"),
    Switch("Switches", "ui/StudioSwitch.kt"),
    ListRow("List rows", "ui/ShellNavViews.kt"),
    PanelHeader("Toolbar and sheet header", "ui/BottomSheetViews.kt"),
    Section("Cards and surfaces"),
    DropdownMenu("Menu rows"),
    Modal("Dialog"),
    Badge("Connection badges", "ui/ShellNavViews.kt"),
    Banner("Status banners"),
    EmptyState("Empty collection"),
    Typography("Type scale", "StudioType.kt"),
    ChatOptions("Chat options", "ComposerTools.kt", isBlock = true),
    UsagePanel("Usage", "ui/UsageFooterView.kt", isBlock = true),
    ProjectsExplorer("Projects", "ui/ProjectWorkspaceCard.kt", isBlock = true),
    AiChatPanel("AI chat", "ui/ChatKitViews.kt", isBlock = true),
    SubagentsPanel("Sub-agents", "ui/SubagentViews.kt", isBlock = true),
    BrowserPanel("Browser", "ui/BrowserChromeView.kt", isBlock = true),
    RevisionHistory("Revision history", "ui/ShellNavViews.kt", isBlock = true),
    WorkspaceChrome("Workspace chrome", "ui/ReaderChromeViews.kt", isBlock = true),
}

private const val DHIVEHI = "ދިވެހި ލިޔުން"

internal class GalleryComponents(context: Context, private val bilingual: Boolean) : StudioUi(context) {
    private val title = if (bilingual) "$DHIVEHI · Field notes" else "Field notes"
    private val skills = listOf("Copy editing", if (bilingual) DHIVEHI else "Writing", "Citations",
        "Translation", "Layout", "Summaries")
    private val current = JSONObject().put("names", JSONArray(skills.take(2)))

    fun dialog() = studioDialog(ctx).setTitle("Rename document")
        .setView(fieldPanel(field("Document title").apply { setText(title) }))
        .setNegativeButton("Cancel", null).setPositiveButton("Save", null).create().apply {
            delegate.localNightMode = if (p.dark) AppCompatDelegate.MODE_NIGHT_YES
                else AppCompatDelegate.MODE_NIGHT_NO
        }

    fun sample(component: GalleryComponent): View = when (component) {
        GalleryComponent.Button -> buttons()
        GalleryComponent.IconButton -> toolbar("").apply {
            action(R.drawable.ic_search, "Search") {}
            action(R.drawable.ic_history, "History") {}
            action(R.drawable.ic_new_chat, "New chat") {}
            addView(chatIcon(R.drawable.composer_attach, "Attach file") {})
            addView(chatIcon(R.drawable.composer_mic, "Dictate") {})
        }
        GalleryComponent.Input -> column().apply {
            addView(field("Document title"), FULL, WRAP)
            addView(field("Name").apply { setText(title) }, FULL, WRAP)
            addView(field("Read only").apply { isEnabled = false }, FULL, WRAP)
        }
        GalleryComponent.SearchInput -> row().apply {
            inset(12)
            background = surface(p.container, EdzetUi.UI_RADIUS)
            addView(icon(R.drawable.ic_search, p.muted, 18))
            fill(studioInput("Search documents", singleLine = true).apply {
                setPaddingRelative(dp(EdzetUi.UI_SPACING), 0, 0, 0)
            })
        }
        GalleryComponent.SegmentedControl -> column().apply {
            val modes = listOf(ChatOptionsCopy.manual, ChatOptionsCopy.auto)
            addView(segmentedControl("Mode", modes, 0) {}, WRAP, WRAP)
            addView(segmentedControl("View", listOf("List", "Grid", "Map"), 1) {}, WRAP, WRAP)
            addView(segmentedControl("Disabled", modes, 1, enabled = false) {}, WRAP, WRAP)
        }
        GalleryComponent.Checkbox -> column().apply {
            // Isolate the real skill controls, including their compound drawables and RTL behavior.
            val panel = optionsPanel(skills.take(3), current) {}
            for (box in panel.descendants.filterIsInstance<CheckBox>().toList()) {
                (box.parent as ViewGroup).removeView(box)
                addView(box, rowParams(UI_ROW_GAP_COMPACT))
            }
        }
        GalleryComponent.Switch -> column().apply {
            addView(studioSwitch("Show previews", true), rowParams(UI_ROW_GAP_COMPACT))
            addView(studioSwitch("Show hidden files", false), rowParams(UI_ROW_GAP_COMPACT))
        }
        GalleryComponent.ListRow -> listRows()
        GalleryComponent.PanelHeader -> column().apply {
            addView(toolbar(title) {}.apply { action(R.drawable.ic_search, "Search") {} }, FULL, WRAP)
            space(12)
            addView(BottomSheetHost(ctx).body("Recent files", text(title)) {}, FULL, WRAP)
        }
        GalleryComponent.Section -> card(column().apply {
            inset(16, 14, 14)
            label(title, TypeScale.TitleMedium)
            label("Document", TypeScale.BodySmall, p.muted)
            space(12)
            addView(divider())
            space(12)
            label("Last edited", TypeScale.LabelLarge, p.muted)
            label("Today at 09:30")
        })
        GalleryComponent.DropdownMenu -> menu()
        GalleryComponent.Modal -> button("Rename document", R.drawable.menus_pencil) { dialog().show() }
        GalleryComponent.Badge -> row().apply {
            addView(ConnectionChip(ctx, true) {})
            spaced(ConnectionChip(ctx, false) {})
        }
        GalleryComponent.Banner -> column().apply {
            addView(banner("Changes saved", R.drawable.ic_check, p.success, R.color.success_tint))
            space(8)
            addView(banner("Couldn’t save changes", R.drawable.ic_error, p.danger, R.color.danger_tint))
        }
        GalleryComponent.EmptyState -> column().apply {
            inset(12, 16, 16)
            gravity = Gravity.CENTER_HORIZONTAL
            addView(icon(R.drawable.ic_folder, p.muted, 28))
            space(8)
            addView(text("No documents yet", TypeScale.TitleMedium), WRAP, WRAP)
            addView(text("Create a document to get started.", TypeScale.BodySmall, p.muted), WRAP, WRAP)
        }
        GalleryComponent.Typography -> column().apply {
            for (style in TypeScale.entries) {
                if (childCount > 0) space(12)
                label("${style.name}  ·  ${style.size.toInt()} sp", TypeScale.LabelLarge, p.muted)
                label(title, style)
            }
        }
        GalleryComponent.ChatOptions -> chatOptions()
        GalleryComponent.UsagePanel -> usagePanel()
        GalleryComponent.ProjectsExplorer -> projectsExplorer(if (bilingual) DHIVEHI else "Survey draft")
        GalleryComponent.AiChatPanel -> aiChatPanel(title)
        GalleryComponent.SubagentsPanel -> subagentsPanel()
        GalleryComponent.BrowserPanel -> browserPanel()
        GalleryComponent.RevisionHistory -> revisionHistory()
        GalleryComponent.WorkspaceChrome -> workspaceChrome()
    }

    private fun LinearLayout.spaced(child: View) {
        addView(child, LinearLayout.LayoutParams(WRAP, WRAP).apply {
            if (childCount > 0) marginStart = dp(EdzetUi.UI_SPACING)
        })
    }

    private fun buttons() = column().apply {
        addView(row().apply {
            for (kind in ButtonKind.entries) {
                spaced(button(kind.name, 0, kind) { dialog().show() })
            }
        })
        addView(row().apply {
            addView(button("Disabled", 0, ButtonKind.Secondary) {}.apply { isEnabled = false })
            spaced(button("Active", R.drawable.ic_check, ButtonKind.Quiet) {}.apply {
                isSelected = true
                setOnClickListener { isSelected = !isSelected }
            })
        })
    }

    private fun listRows() = column().apply {
        for ((name, state) in listOf(title to "Hover", "Project brief" to "Pressed", "Archive" to "Disabled")) {
            addView(ShellRow(ctx, 56).apply {
                bind(name, state, R.drawable.tree_file_text, p.accent)
                setPaddingRelative(dp(10), 0, dp(10), 0)
                foreground = feedback()
                setOnClickListener {
                    isHovered = false
                    foreground = feedback()
                    isSelected = !isSelected
                    background = if (isSelected) surface(p.tint, EdzetUi.UI_RADIUS) else null
                }
                isEnabled = state != "Disabled"
                isHovered = state == "Hover"
                isPressed = state == "Pressed"
                // A detached RippleDrawable has no animation clock. Show its settled tint.
                if (isPressed) foreground = surface(p.pressed, EdzetUi.UI_RADIUS)
                if (!isEnabled) alpha = .5f
            }, rowParams(UI_ROW_GAP))
        }
    }

    private fun menu() = column().apply {
        background = ctx.getDrawable(R.drawable.panel)
        for (name in listOf("Rename", "Duplicate", "Move to…")) {
            addView(text(name).apply {
                setTextAppearance(R.style.EdzetMenuLabel)
                setPadding(dp(12), dp(8), dp(12), dp(8))
                foreground = feedback()
                setOnClickListener { if (name == "Rename") dialog().show() }
                isEnabled = name != "Move to…"
            }, rowParams(UI_ROW_GAP_COMPACT))
        }
    }

    private fun banner(message: String, symbol: Int, color: Int, tint: Int) = row().apply {
        background = surface(ctx.getColor(tint), EdzetUi.UI_RADIUS)
        inset(12, 10, 10)
        addView(icon(symbol, color, 18))
        fill(text(message, TypeScale.BodyMedium).apply { setPaddingRelative(dp(8), 0, 0, 0) })
    }

    private fun chatOptions() = column().apply {
        val reopen = button("Open chat options", 0, ButtonKind.Secondary) {}
        lateinit var panel: View
        fun expanded(show: Boolean) {
            panel.visibility = if (show) View.VISIBLE else View.GONE
            reopen.visibility = if (show) View.GONE else View.VISIBLE
        }
        panel = optionsPanel(skills, current, { expanded(false) }) { expanded(false) }
        reopen.setOnClickListener { expanded(true) }
        expanded(true)
        addView(panel, FULL, WRAP)
        addView(reopen)
    }
}
