package com.edzet.remote

import android.content.Context
import android.view.View
import android.view.ViewGroup
import android.widget.ArrayAdapter
import android.widget.EditText
import android.widget.HorizontalScrollView
import android.widget.LinearLayout
import android.widget.ListView
import androidx.core.widget.doAfterTextChanged
import com.google.android.material.dialog.MaterialAlertDialogBuilder
import com.google.android.material.R as M
import org.json.JSONObject

internal fun JSONObject.chatModels(harness: String): List<ChatModel>? {
    if (!optBoolean("ok") || optString("harness", harness) != harness) return null
    val choices = optJSONArray("models") ?: return null
    return List(choices.length()) { index ->
        val item = choices.getJSONObject(index)
        val id = item.getString("id")
        val levels = item.optJSONArray("efforts")
        val efforts = if (levels == null) emptyList() else
            List(levels.length()) { levels.getString(it) }.filter(String::isNotBlank).distinct()
        val picks = item.optJSONArray("picks")
        ChatModel(id, item.optString("label").ifBlank { id.ifBlank { "Default" } }, efforts,
            item.optString("baseId"), item.optString("variant"), item.optBoolean("dhivehi"), item.optString("rank"),
            item.optBoolean("pinned"), item.optBoolean("saved"),
            if (picks == null) emptySet() else List(picks.length()) { picks.getString(it) }.toSet(),
            item.optString("savedEffort"))
    }
}

internal class ChatPicker(
    context: Context,
    providers: List<ChatChoice>,
    private var current: ChatSettings,
    private val search: EditText,
    private val choose: (ChatOption) -> Unit,
) : StudioUi(context) {
    var catalog = ChatCatalog(providers)
        private set
    var preferred = providers.find { it.id == current.harness }
        private set
    private val prefs = ctx.getSharedPreferences("edzet_chat_models", Context.MODE_PRIVATE)
    private val pins = prefs.getStringSet("pins", emptySet()).orEmpty().toMutableSet()
    private val unpinned = prefs.getStringSet("unpinned", emptySet()).orEmpty().toMutableSet()
    private val filters = row()
    private val status = text("", color = p.muted, lines = 2)
    private val list = ListView(ctx)
    private var filter = ChatFilter.All
    private var provider: ChatChoice? = null
    private var visible = emptyList<ChatOption>()
    private val adapter = object : ArrayAdapter<ChatOption>(ctx, android.R.layout.simple_list_item_1) {
        override fun areAllItemsEnabled() = false
        override fun isEnabled(position: Int) = getItem(position).provider.available
        override fun getCount() = visible.size
        override fun getItem(position: Int) = visible[position]
        override fun getView(position: Int, convertView: View?, parent: ViewGroup): View {
            val option = getItem(position)
            val selected = option.provider.available && option.selected(current)
            val pinned = option.key in pins || (option.model.pinned && option.key !in unpinned)
            return row().apply {
                tag = option
                if (selected) setBackgroundColor(p.tint)
                fill(column().apply {
                    inset(8, 10, 10)
                    if (option.pick.isNotEmpty()) label(option.pick, M.style.TextAppearance_Material3_LabelLarge, p.accent)
                    label(option.model.label, M.style.TextAppearance_Material3_TitleMedium,
                        if (selected) p.accent else p.ink)
                    if (!option.provider.available) {
                        label(option.provider.reason.ifBlank { "Set up on desktop" }, color = p.muted)
                    } else {
                        val quota = option.provider.quotaLeft?.let { "$it% left" }.orEmpty()
                        label(listOf(option.provider.label, quota, option.fit.takeIf { option.pick.isEmpty() }.orEmpty(),
                            if (selected) "Selected" else "").filter(String::isNotEmpty).joinToString(" · "), color = p.muted)
                        if (option.ids.isNotEmpty() && option.ids != option.model.label)
                            label(option.ids, M.style.TextAppearance_Material3_BodySmall, p.muted)
                    }
                })
                if (!option.provider.available) return@apply
                addView(icon(R.drawable.project_card_pin, if (pinned) p.accent else p.muted, 48,
                    if (pinned) p.tint else null, 14).apply {
                    contentDescription = (if (pinned) "Unpin " else "Pin ") + option.model.label
                    setOnClickListener {
                        if (pinned) {
                            pins.remove(option.key)
                            if (option.model.pinned) unpinned.add(option.key)
                        } else {
                            pins.add(option.key)
                            unpinned.remove(option.key)
                        }
                        prefs.edit().putStringSet("pins", pins.toSet())
                            .putStringSet("unpinned", unpinned.toSet()).apply()
                        render()
                    }
                    isFocusable = false
                })
            }
        }
    }

    val sheet = MaterialAlertDialogBuilder(ctx).setTitle("Models")
        .setNegativeButton("Close", null)
        .setView(column().apply {
            inset(16)
            search.setSingleLine()
            addView(search, FULL, WRAP)
            addView(HorizontalScrollView(ctx).apply { addView(filters) }, FULL, WRAP)
            addView(status, FULL, WRAP)
            addView(list, LinearLayout.LayoutParams(FULL, dp(340), 1f))
        }).create()

    private fun buildFilters() {
        filters.removeAllViews()
        fun chip(title: String, mode: ChatFilter, choice: ChatChoice? = null) {
            val chip = button(title, 0, M.attr.materialButtonOutlinedStyle) {
                filter = mode
                provider = choice
                preferred = choice
                render(true)
            }.apply {
                minWidth = 0
                setPadding(dp(12), 0, dp(12), 0)
                isCheckable = true
            }
            filters.addView(chip, LinearLayout.LayoutParams(WRAP, WRAP).apply { marginEnd = dp(6) })
        }
        for (mode in ChatFilter.entries) chip(mode.name, mode)
        for (choice in catalog.providers) chip(choice.label, ChatFilter.All, choice)
    }

    fun refresh(updated: List<ChatChoice>, settings: ChatSettings) {
        current = settings
        val changed = catalog.providers != updated
        catalog = catalog.refreshed(updated)
        if (changed) {
            provider = updated.find { it.id == provider?.id }
            preferred = provider
            buildFilters()
        }
        render()
    }

    init {
        buildFilters()
        list.adapter = adapter
        list.setOnItemClickListener { _, view, index, _ ->
            val option = visible.getOrNull(index) ?: return@setOnItemClickListener
            if (sheet.isShowing && view.tag == option && option.provider.available) choose(option)
        }
        search.doAfterTextChanged { render(true) }
        render()
    }

    fun render(reset: Boolean = false) {
        val active = provider?.let { ChatFilter.entries.size + catalog.providers.indexOf(it) } ?: filter.ordinal
        for (index in 0 until filters.childCount) {
            val chip = filters.getChildAt(index) as com.google.android.material.button.MaterialButton
            chip.isChecked = index == active
            chip.setTextColor(if (chip.isChecked) p.accent else p.ink)
            chip.backgroundTintList = android.content.res.ColorStateList.valueOf(
                if (chip.isChecked) p.tint else android.graphics.Color.TRANSPARENT)
        }
        val anchor = if (reset || !list.canScrollVertically(-1)) null else visible.getOrNull(list.firstVisiblePosition)
        val top = list.getChildAt(0)?.top ?: 0
        val saved = buildMap {
            for (choice in catalog.providers) prefs.getString("model:${choice.id}", null)?.let { put(choice.id, it) }
            if (current.explicit || current.model.isNotEmpty()) put(current.harness, current.model)
        }
        visible = catalog.search(search.text.toString(), filter, provider, pins, saved, unpinned)
        adapter.notifyDataSetChanged()
        if (anchor == null) list.setSelection(0)
        else list.setSelectionFromTop(visible.indexOf(anchor).coerceAtLeast(0), top)
        val loading = catalog.request(preferred)?.first
        val failed = catalog.failed.filter { provider == null || it == provider }
        status.text = when {
            loading != null && (provider == null || provider == loading) -> "Loading ${loading.label}…"
            failed.isNotEmpty() -> "Unavailable · " + failed.joinToString { it.label }
            visible.isNotEmpty() -> ""
            catalog.providers.none { it.available } -> "No providers available on desktop"
            search.text.isNotBlank() -> "No matching models"
            filter == ChatFilter.Pinned -> "Pin a model to find it here."
            filter == ChatFilter.Picks -> "No recommended models available"
            else -> "No models available"
        }
        status.visibility = if (status.text.isBlank()) View.GONE else View.VISIBLE
    }
}
