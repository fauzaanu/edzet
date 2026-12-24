package com.edzet.remote

import android.content.Context
import android.view.View
import android.widget.LinearLayout
import android.widget.ScrollView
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

internal fun StudioUi.optionsPanel(names: List<String>, current: JSONObject?, save: (JSONObject) -> Unit): View {
    var auto = current?.optString("mode") == "auto"
    val selected = current?.optJSONArray("names")
    val checked = (0 until (selected?.length() ?: 0)).map { selected!!.getString(it) }.toMutableSet()
    fun toggle(label: String, on: Boolean) = androidx.appcompat.widget.AppCompatCheckBox(ctx).apply {
        text = label
        textSize = 13f
        setTextColor(p.ink)
        isChecked = on
        minHeight = dp(48)
    }
    val agents = toggle("Sub-agents", current?.optBoolean("agents", true) ?: true)
    val list = column().apply {
        if (names.isEmpty()) label("No enabled skills on desktop.", TypeScale.BodySmall, p.muted)
        for (name in names) addView(toggle(name, name in checked).apply {
            setOnCheckedChangeListener { _, enabled -> if (enabled) checked.add(name) else checked.remove(name) }
        }, FULL, WRAP)
    }
    val hint = text("", TypeScale.BodySmall, p.muted)
    val manual = StudioButton(ctx, ButtonKind.Secondary).apply { text = "Manual" }
    val automatic = StudioButton(ctx, ButtonKind.Secondary).apply { text = "Auto" }
    fun mode(value: Boolean) {
        auto = value
        manual.isSelected = !value
        automatic.isSelected = value
        manual.alpha = if (value) .55f else 1f
        automatic.alpha = if (value) 1f else .55f
        list.visibility = if (value) View.GONE else View.VISIBLE
        hint.text = if (value) "Let the AI read enabled skills on demand." else "Send only the checked skills."
    }
    manual.setOnClickListener { mode(false) }
    automatic.setOnClickListener { mode(true) }
    mode(auto)
    return ScrollView(ctx).apply {
        setBackgroundColor(p.elevated)
        addView(column().apply {
            inset(16, 16, 12)
            label("Chat options", TypeScale.TitleMedium)
            addView(agents, FULL, WRAP)
            label("Skills", TypeScale.LabelLarge)
            addView(row().apply { fill(manual); fill(automatic) }, FULL, WRAP)
            addView(hint)
            addView(list, FULL, WRAP)
            addView(button("Apply", 0) {
                save(JSONObject().put("agents", agents.isChecked).put("mode", if (auto) "auto" else "manual")
                    .put("names", if (auto) JSONObject.NULL else JSONArray(names.filter { it in checked })))
            }, FULL, WRAP)
        }, FULL, WRAP)
    }
}
