package com.edzet.remote

import android.content.Context
import android.content.res.ColorStateList
import android.view.View
import android.graphics.Color
import android.graphics.drawable.LayerDrawable
import android.graphics.drawable.StateListDrawable
import android.widget.FrameLayout
import android.widget.LinearLayout
import android.widget.ScrollView
import android.view.Gravity
import androidx.core.widget.doAfterTextChanged
import org.json.JSONArray
import org.json.JSONObject

internal class ComposerTools(ctx: Context, attach: () -> Unit, options: () -> Unit,
                             dictate: () -> Unit, cancel: () -> Unit) : StudioUi(ctx) {
    private fun action(id: Int, label: String, run: () -> Unit) = icon(id, p.muted, 16).apply {
        contentDescription = label
        tooltipText = label
        isFocusable = true
        foreground = composerFeedback()
        setPadding(dp(9), dp(16), dp(9), dp(16))
        layoutParams = LinearLayout.LayoutParams(dp(48), dp(48))
        setOnClickListener { run() }
    }

    val clip = action(R.drawable.composer_attach, "Attach files", attach)
    val settings = action(R.drawable.project_card_sliders_horizontal, "Chat options", options)
    val mic = action(R.drawable.composer_mic, "Dictate on device", dictate)
    private val status = text("", TypeScale.BodySmall, p.muted)
    private val recording = row().apply {
        visibility = View.GONE
        fill(status)
        addView(action(R.drawable.history_close, "Cancel dictation", cancel))
    }
    private val files = row()
    private val fileStatus = text("", TypeScale.BodySmall, p.danger).apply {
        visibility = View.GONE
        accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
    }
    val tray = column().apply {
        addView(android.widget.HorizontalScrollView(ctx).apply { addView(files) }, FULL, WRAP)
        addView(fileStatus, FULL, WRAP)
        addView(recording, FULL, WRAP)
    }

    fun voice(value: String) {
        status.text = value
        recording.visibility = if (value.isEmpty()) View.GONE else View.VISIBLE
        mic.setImageResource(if (value.isEmpty()) R.drawable.composer_mic else R.drawable.ic_stop)
        mic.contentDescription = if (value.isEmpty()) "Dictate on device" else "Stop dictation"
        mic.tooltipText = mic.contentDescription
    }

    fun lockFiles(sending: Boolean) {
        for (i in 0 until files.childCount) {
            (files.getChildAt(i) as LinearLayout).getChildAt(1).isEnabled = !sending
        }
    }

    fun display(draft: ComposerDraft) {
        fileStatus.text = if (draft.reading) "Reading attachments…" else draft.problem
        fileStatus.setTextColor(if (draft.reading) p.muted else p.danger)
        fileStatus.visibility = if (fileStatus.text.isEmpty()) View.GONE else View.VISIBLE
        files.removeAllViews()
        for (file in draft.files) {
            files.addView(row().apply {
                background = composerShell(p.container, p.line)
                setPadding(dp(10), 0, 0, 0)
                addView(fileLabel(file.name))
                addView(action(R.drawable.history_close, "Remove " + file.name) {
                    draft.files.remove(file)
                    draft.changed?.invoke()
                })
            })
        }
    }
}

internal fun StudioUi.optionsPanel(
    names: List<String>,
    current: JSONObject?,
    close: () -> Unit = {},
    save: (JSONObject) -> Unit,
): LinearLayout {
    val copy = ChatOptionsCopy
    val gap = EdzetUi.UI_SPACING
    var auto = current?.optString("mode") == "auto"
    var agents = current?.optBoolean("agents", true) ?: true
    val selected = current?.optJSONArray("names")
    val checked = (0 until (selected?.length() ?: 0)).map { selected!!.getString(it) }.toMutableSet()
    val manualHint = text(copy.manualHint, TypeScale.BodySmall, p.muted)
    val autoHint = text(copy.autoHint, TypeScale.BodySmall, p.muted)
    val hint = FrameLayout(ctx).apply {
        addView(manualHint, FrameLayout.LayoutParams(FULL, WRAP, Gravity.CENTER_VERTICAL or Gravity.START))
        addView(autoHint, FrameLayout.LayoutParams(FULL, WRAP, Gravity.CENTER_VERTICAL or Gravity.START))
    }
    val search = field(copy.filter).apply {
        isSingleLine = true
        compoundDrawablePadding = dp(gap)
        setCompoundDrawablesRelative(ctx.getDrawable(R.drawable.ic_search)!!.mutate().apply {
            setTint(p.muted)
            setBounds(0, 0, dp(15), dp(15))
        }, null, null, null)
        visibility = if (names.size > copy.filterThreshold) View.VISIBLE else View.GONE
    }
    val list = column()
    val rowTextColors = ColorStateList(
        arrayOf(intArrayOf(-android.R.attr.state_enabled), intArrayOf()),
        intArrayOf(p.muted, p.ink),
    )
    var syncing = false
    val rows = names.map { name ->
        androidx.appcompat.widget.AppCompatCheckBox(ctx).apply {
            text = name
            textSize = EdzetUi.FS_13
            setTextColor(rowTextColors)
            userText()
            isChecked = name in checked
            minHeight = dp(48)
            buttonDrawable = null
            background = feedback()
            setPaddingRelative(dp(gap), 0, dp(gap), 0)
            compoundDrawablePadding = dp(gap)
            val activeMark = ctx.getDrawable(R.drawable.ic_check)!!.mutate().apply { setTint(p.accent) }
            val mutedMark = ctx.getDrawable(R.drawable.ic_check)!!.mutate().apply { setTint(p.quiet) }
            fun box(border: Int = p.fieldLine) = surface(Color.TRANSPARENT, EdzetUi.RADIUS_PAPER, border)
            val indicator = StateListDrawable().apply {
                addState(intArrayOf(-android.R.attr.state_enabled, android.R.attr.state_checked), LayerDrawable(arrayOf(box(p.line), mutedMark)))
                addState(intArrayOf(-android.R.attr.state_enabled), box(p.line))
                addState(intArrayOf(android.R.attr.state_checked), LayerDrawable(arrayOf(box(), activeMark)))
                addState(intArrayOf(), box())
                setBounds(0, 0, dp(16), dp(16))
            }
            setCompoundDrawablesRelative(indicator, null, null, null)
            setOnCheckedChangeListener { _, enabled ->
                if (!syncing && !auto) {
                    if (enabled) checked.add(name) else checked.remove(name)
                }
            }
        }
    }
    val quickButtons = listOf(copy.all to true, copy.none to false).map { (label, enabled) ->
        button(label, 0, ButtonKind.Quiet) {
            if (auto) return@button
            for (row in rows) row.isChecked = enabled
        }
    }
    val quick = row().apply {
        for (btn in quickButtons) addView(btn)
    }
    var lastQuery: String? = null
    fun refresh() {
        manualHint.visibility = if (auto) View.INVISIBLE else View.VISIBLE
        manualHint.importantForAccessibility =
            if (auto) View.IMPORTANT_FOR_ACCESSIBILITY_NO else View.IMPORTANT_FOR_ACCESSIBILITY_AUTO
        autoHint.visibility = if (auto) View.VISIBLE else View.INVISIBLE
        autoHint.importantForAccessibility =
            if (auto) View.IMPORTANT_FOR_ACCESSIBILITY_AUTO else View.IMPORTANT_FOR_ACCESSIBILITY_NO
        for (btn in quickButtons) btn.isEnabled = !auto && rows.isNotEmpty()
        syncing = true
        for (row in rows) {
            row.isEnabled = !auto
            row.isChecked = if (auto) true else (row.text.toString() in checked)
        }
        syncing = false
        val query = search.text.toString().trim()
        if (query != lastQuery) {
            lastQuery = query
            list.removeAllViews()
            for (row in rows) {
                if (!row.text.contains(query, ignoreCase = true)) continue
                list.addView(row, list.rowParams(UI_ROW_GAP_COMPACT))
            }
            if (list.childCount == 0) {
                list.label(if (names.isEmpty()) copy.empty else copy.noMatch, TypeScale.BodySmall, p.muted).apply {
                    gravity = Gravity.CENTER
                    setPaddingRelative(0, dp(2 * gap), 0, dp(2 * gap))
                    accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
                }
            }
        }
    }
    search.doAfterTextChanged { refresh() }
    refresh()
    fun heading(title: String) = text(title, TypeScale.TitleMedium).apply {
        textSize = EdzetUi.FS_13
        isAccessibilityHeading = true
    }
    return column().apply {
        layoutDirection = View.LAYOUT_DIRECTION_LTR
        accessibilityPaneTitle = copy.title
        background = surface(p.elevated, EdzetUi.RADIUS_MODAL)
        addView(row().apply {
            inset(2 * gap)
            fill(text(copy.title, TypeScale.TitleMedium).apply { isAccessibilityHeading = true })
            addView(historyAction(R.drawable.history_close, "Close", close))
        }, FULL, WRAP)
        addView(ScrollView(ctx).apply {
            addView(column().apply {
                inset(2 * gap, 0, 2 * gap)
                addView(row().apply {
                    fill(heading(copy.skills))
                    addView(segmentedControl(copy.mode, listOf(copy.manual, copy.auto), if (auto) 1 else 0) {
                        auto = it == 1
                        refresh()
                    })
                }, FULL, WRAP)
                addView(row().apply { fill(hint); addView(quick) }, FULL, WRAP)
                addView(search, FULL, WRAP)
                addView(list, FULL, WRAP)
                space(gap)
                addView(divider())
                addView(row().apply {
                    fill(heading(copy.agents))
                    addView(segmentedControl(copy.agents, listOf(copy.on, copy.off), if (agents) 0 else 1) {
                        agents = it == 0
                    })
                }, FULL, WRAP)
                label(copy.agentsHint, TypeScale.BodySmall, p.muted)
            }, FULL, WRAP)
        }, LinearLayout.LayoutParams(FULL, WRAP, 1f))
        addView(divider())
        addView(row().apply {
            gravity = Gravity.END
            inset(2 * gap, gap / 2, gap / 2)
            addView(button(copy.done, 0) {
                save(JSONObject().put("agents", agents).put("mode", if (auto) "auto" else "manual")
                    .put("names", if (auto) JSONObject.NULL else JSONArray(names.filter { it in checked })))
            })
        }, FULL, WRAP)
    }
}
