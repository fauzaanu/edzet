package com.edzet.remote

import android.content.Context
import android.view.View
import android.view.ViewGroup
import android.widget.BaseAdapter
import android.graphics.Color
import android.graphics.Typeface
import android.graphics.drawable.ColorDrawable
import android.view.Gravity
import android.view.KeyEvent
import android.widget.TextView
import android.widget.EditText
import android.widget.HorizontalScrollView
import android.widget.LinearLayout
import android.widget.ListView
import androidx.core.widget.doAfterTextChanged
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
    initialCatalog: ChatCatalog? = null,
    private val choose: (ChatOption, String) -> Unit,
) : StudioUi(context) {
    var catalog = initialCatalog?.refreshed(providers) ?: ChatCatalog(providers)
        private set
    var preferred = providers.find { it.id == current.harness }
        private set
    private val prefs = ctx.getSharedPreferences("edzet_chat_models", Context.MODE_PRIVATE)
    private val pins = prefs.getStringSet("pins", emptySet()).orEmpty().toMutableSet()
    private val unpinned = prefs.getStringSet("unpinned", emptySet()).orEmpty().toMutableSet()
    private val expanded = mutableSetOf<String>()
    private var filter = ChatFilter.All
    private var provider: ChatChoice? = null
    private val concepts = row()
    private val brands = row()
    private val thinking = row()
    private val list = ListView(ctx).apply {
        divider = ColorDrawable(Color.TRANSPARENT)
        dividerHeight = dp(UI_ROW_GAP_COMPACT)
        setPadding(dp(8), 0, dp(8), dp(8))
        clipToPadding = false
        minimumHeight = dp(80)
        selector = feedback()
    }
    private val wide get() = ctx.resources.configuration.screenWidthDp > 386
    private val clear = icon(R.drawable.project_card_x, p.muted, 48, pad = 16).apply {
        contentDescription = "Clear search"
        foreground = feedback()
        setOnClickListener { reset() }
    }
    private val refreshButton = action("Refresh").apply {
        val mark = ctx.getDrawable(R.drawable.ic_refresh)!!.mutate()
        mark.setTint(p.muted)
        mark.setBounds(0, 0, dp(13), dp(13))
        setCompoundDrawables(mark, null, null, null)
        compoundDrawablePadding = dp(6)
        setOnClickListener { onRefresh?.invoke() }
    }
    var onRefresh: (() -> Unit)? = null
    private var refreshing = false
    private var refreshFailed = false
    private data class Item(
        val section: String, val source: ChatChoice? = null, val option: ChatOption? = null,
        val more: Int = 0, val note: String? = null, val reset: Boolean = false,
    ) {
        val enabled get() = more > 0 || option?.provider?.available == true
    }
    private var items = emptyList<Item>()
    private var highlight = -1
    private val highlightBg = surface(p.tint, 8)
    private val adapter = object : BaseAdapter() {
        override fun getCount() = items.size
        override fun getItem(position: Int) = items[position]
        override fun getItemId(position: Int) = position.toLong()
        override fun areAllItemsEnabled() = false
        override fun isEnabled(position: Int) = getItem(position).enabled
        override fun getViewTypeCount() = 5
        override fun getItemViewType(position: Int): Int {
            val item = getItem(position)
            return when {
                item.note != null -> 0
                item.more > 0 -> 1
                item.option != null -> if (item.option.pick.isNotEmpty()) 2 else 3
                else -> 4
            }
        }
        override fun getView(position: Int, convertView: View?, parent: ViewGroup): View {
            val item = getItem(position)
            val view = when (getItemViewType(position)) {
                0 -> bindNote(convertView, item)
                1 -> bindMore(convertView, item)
                2 -> bindPickRow(convertView, item.option!!)
                3 -> bindModelRow(convertView, item.option!!, item.source == null)
                else -> bindHeader(convertView, item, position > 0)
            }
            view.tag = item
            view.background = if (position == highlight) highlightBg else null
            return view
        }
    }

    private fun bindNote(recycled: View?, item: Item): View {
        val box = (recycled as? LinearLayout) ?: column().apply {
            addView(text("", TypeScale.BodySmall, p.muted, 3))
            space(6)
            addView(action("Show all").apply {
                minHeight = dp(48)
                background = surface(p.container, 7)
                setOnClickListener { reset() }
            }, WRAP, WRAP)
        }
        if (item.reset) {
            box.gravity = Gravity.CENTER_HORIZONTAL
            box.inset(12, 20, 20)
        } else {
            box.gravity = Gravity.START
            box.inset(10, 6, 6)
        }
        val msg = box.getChildAt(0) as TextView
        msg.text = item.note
        msg.textSize = if (item.reset) EdzetUi.FS_13 else TypeScale.BodySmall.size
        msg.textAlignment = if (item.reset) View.TEXT_ALIGNMENT_CENTER else View.TEXT_ALIGNMENT_TEXT_START
        val vis = if (item.reset) View.VISIBLE else View.GONE
        box.getChildAt(1).visibility = vis
        box.getChildAt(2).visibility = vis
        return box
    }

    private fun bindMore(recycled: View?, item: Item): View {
        val label = (recycled as? TextView) ?: caption("", EdzetUi.FS_12).apply {
            setPadding(dp(9), 0, 0, 0)
            minHeight = dp(48)
        }
        label.text = "${item.more} more models"
        return label
    }

    private fun bindHeader(recycled: View?, item: Item, divider: Boolean): View {
        val box = (recycled as? LinearLayout) ?: column().apply {
            space(4)
            rule()
            addView(row().apply {
                minimumHeight = dp(48)
                setPadding(dp(9), 0, dp(6), 0)
                addView(android.widget.FrameLayout(ctx), WRAP, WRAP)
                gap(7)
                fill(caption("", weight = 600).apply { isAccessibilityHeading = true })
                addView(caption("", EdzetUi.FS_11, p.muted, 500).apply { maxWidth = dp(160) })
            })
        }
        val divVis = if (divider) View.VISIBLE else View.GONE
        box.getChildAt(0).visibility = divVis
        box.getChildAt(1).visibility = divVis
        val strip = box.getChildAt(2) as LinearLayout
        val iconSlot = strip.getChildAt(0) as android.widget.FrameLayout
        val gapView = strip.getChildAt(1)
        val titleView = strip.getChildAt(2) as TextView
        val metaView = strip.getChildAt(3) as TextView
        val source = item.source
        iconSlot.removeAllViews()
        if (source != null) {
            iconSlot.addView(providerIcon(source.id, 14, source.available, source.source))
            iconSlot.visibility = View.VISIBLE
            gapView.visibility = View.VISIBLE
        } else {
            iconSlot.visibility = View.GONE
            gapView.visibility = View.GONE
        }
        titleView.text = item.section
        if (source != null) {
            if (source.available) {
                val left = source.quotaLeft
                if (left != null) {
                    metaView.visibility = View.VISIBLE
                    metaView.text = "$left% left"
                    metaView.setTextColor(when {
                        left <= 5 -> p.danger
                        left <= 20 -> p.warning
                        else -> p.muted
                    })
                } else metaView.visibility = View.GONE
            } else {
                metaView.visibility = View.VISIBLE
                metaView.text = source.reason.ifBlank { "Set up on desktop" }
                metaView.setTextColor(p.muted)
            }
        } else {
            metaView.visibility = View.GONE
        }
        return box
    }

    private inner class ModelRowView(ctx: Context) : LinearLayout(ctx) {
        val providerSlot = android.widget.FrameLayout(ctx)
        val providerGap = View(ctx)
        val label = caption("", EdzetUi.FS_13, p.ink)
        val badgeGap = View(ctx)
        val badgeIcon = icon(R.drawable.picker_languages, p.muted, 12)
        val badgeRankGap = View(ctx)
        val badgeRankText = caption("", color = p.ink)
        val badge = row().apply {
            addView(badgeIcon)
            addView(badgeRankGap, dp(3), 1)
            addView(badgeRankText)
        }
        val rankBg = surface(p.container, 6)
        val pin = icon(R.drawable.picker_pin, p.quiet, 48, pad = 16).apply {
            addOnLayoutChangeListener { view, _, _, _, _, _, _, _, _ ->
                val bounds = android.graphics.Rect()
                view.getHitRect(bounds)
                bounds.inset(-dp(8), 0)
                (view.parent as View).touchDelegate = android.view.TouchDelegate(bounds, view)
            }
            foreground = feedback()
        }
        val check = icon(R.drawable.ic_check, p.accent, 16, pad = 1).apply {
            contentDescription = "In use"
        }
        var currentOption: ChatOption? = null
        var currentProviderKey: String = ""

        init {
            gravity = Gravity.CENTER_VERTICAL
            isBaselineAligned = false
            minimumHeight = dp(48)
            setPadding(dp(9), 0, dp(6), 0)
            addView(providerSlot, WRAP, WRAP)
            addView(providerGap, dp(8), 1)
            val middle = object : LinearLayout(ctx) {
                init { gravity = Gravity.CENTER_VERTICAL }
                override fun onMeasure(widthMeasureSpec: Int, heightMeasureSpec: Int) {
                    super.onMeasure(widthMeasureSpec, heightMeasureSpec)
                    val natural = kotlin.math.ceil(label.paint.measureText(label.text.toString())).toInt() + dp(2)
                    if (label.measuredWidth > natural) label.measure(
                        MeasureSpec.makeMeasureSpec(natural, MeasureSpec.EXACTLY),
                        MeasureSpec.makeMeasureSpec(label.measuredHeight, MeasureSpec.EXACTLY))
                }
            }.apply {
                addView(label, LinearLayout.LayoutParams(0, WRAP, 1f))
                addView(badgeGap, dp(8), 1)
                addView(badge)
            }
            fill(middle)
            pin.setOnClickListener {
                val opt = currentOption ?: return@setOnClickListener
                val pinned = opt.pinned(pins, unpinned)
                if (pinned) {
                    pins.remove(opt.key)
                    unpinned.add(opt.key)
                } else {
                    pins.add(opt.key)
                    unpinned.remove(opt.key)
                }
                prefs.edit().putStringSet("pins", pins.toSet())
                    .putStringSet("unpinned", unpinned.toSet()).apply()
                render()
            }
            addView(pin)
            addView(View(ctx), dp(4), 1)
            addView(check)
        }
    }

    private fun bindPickRow(recycled: View?, option: ChatOption): View {
        return modelRow(option, false)
    }

    private fun bindModelRow(recycled: View?, option: ChatOption, special: Boolean): View {
        val holder = (recycled as? ModelRowView) ?: ModelRowView(ctx)
        val source = option.provider
        val model = option.model
        val selected = source.available && option.selected(current)
        holder.currentOption = option
        holder.isActivated = selected
        if (special) {
            val key = "${source.id}|${source.source}"
            if (holder.currentProviderKey != key) {
                holder.currentProviderKey = key
                holder.providerSlot.removeAllViews()
                holder.providerSlot.addView(providerIcon(source.id, source = source.source))
            }
            holder.providerSlot.visibility = View.VISIBLE
            holder.providerGap.visibility = View.VISIBLE
        } else {
            holder.providerSlot.visibility = View.GONE
            holder.providerGap.visibility = View.GONE
        }
        holder.label.text = model.label
        if (option.fit.isNotEmpty()) {
            holder.badgeGap.visibility = View.VISIBLE
            holder.badge.visibility = View.VISIBLE
            holder.badge.contentDescription = option.fit
            if (model.rank.isNotBlank()) {
                holder.badge.inset(5, 2, 2)
                holder.badge.background = holder.rankBg
                holder.badgeRankGap.visibility = View.VISIBLE
                holder.badgeRankText.visibility = View.VISIBLE
                holder.badgeRankText.text = if (model.rank == "best") "Best" else "Cheapest"
            } else {
                holder.badge.setPadding(0, 0, 0, 0)
                holder.badge.background = null
                holder.badgeRankGap.visibility = View.GONE
                holder.badgeRankText.visibility = View.GONE
            }
        } else {
            holder.badgeGap.visibility = View.GONE
            holder.badge.visibility = View.GONE
        }
        val pinned = option.pinned(pins, unpinned)
        holder.pin.setImageResource(if (pinned) R.drawable.picker_pin_filled else R.drawable.picker_pin)
        holder.pin.imageTintList = android.content.res.ColorStateList.valueOf(if (pinned) p.accent else p.quiet)
        holder.pin.isSelected = pinned
        holder.pin.contentDescription = (if (pinned) "Unpin " else "Pin ") + model.label
        holder.check.visibility = if (selected) View.VISIBLE else View.INVISIBLE
        return holder
    }

    private fun caption(value: String, size: Float = EdzetUi.FS_11, color: Int = p.muted, weight: Int = 400) =
        text(value, color = color, lines = 1).apply {
            textSize = size
            typeface = Typeface.create(Typeface.DEFAULT, weight, false)
            gravity = Gravity.CENTER_VERTICAL
            includeFontPadding = false
        }

    private fun action(title: String) = caption(title, EdzetUi.FS_12, weight = 500).apply {
        minHeight = dp(48)
        setPadding(dp(10), 0, dp(10), 0)
        foreground = feedback()
        isFocusable = true
    }

    private fun LinearLayout.rule() = addView(View(ctx).apply { setBackgroundColor(p.line) }, FULL, dp(1))
    private fun LinearLayout.gap(width: Int) = addView(View(ctx), dp(width), 1)

    private fun LinearLayout.quota(source: ChatChoice) {
        val left = source.quotaLeft ?: return
        val color = when {
            left <= 5 -> p.danger
            left <= 20 -> p.warning
            else -> p.muted
        }
        gap(6)
        addView(caption("$left% left", EdzetUi.FS_11, color, 500))
    }

    private fun header(item: Item, divider: Boolean) = column().apply {
        if (divider) {
            space(4)
            rule()
        }
        addView(row().apply {
            minimumHeight = dp(48)
            setPadding(dp(9), 0, dp(6), 0)
            val source = item.source
            if (source != null) {
                addView(providerIcon(source.id, 14, source.available, source.source))
                gap(7)
            }
            fill(caption(item.section, weight = 600).apply { isAccessibilityHeading = true })
            if (source != null) {
                if (source.available) quota(source)
                else addView(caption(source.reason.ifBlank { "Set up on desktop" }).apply { maxWidth = dp(160) })
            }
        })
    }

    private fun modelRow(option: ChatOption, special: Boolean) = row().apply {
        val source = option.provider
        val model = option.model
        val selected = source.available && option.selected(current)
        isActivated = selected
        minimumHeight = dp(48)
        setPadding(dp(9), 0, dp(6), 0)
        if (option.pick.isNotEmpty()) {
            val mark = when (option.pick) {
                "Best Dhivehi" -> R.drawable.picker_languages
                "Cheapest good" -> R.drawable.picker_coins
                else -> R.drawable.picker_gauge
            }
            addView(icon(mark, if (source.available) p.accent else p.muted, 28,
                if (source.available) p.tint else p.container, 6))
            gap(10)
            fill(column().apply {
                inset(0, 2, 2)
                addView(caption(option.pick, EdzetUi.FS_13, if (source.available) p.ink else p.muted, 550))
                val low = if (option.pick == "Best Dhivehi" && "low" in model.efforts) " · Low" else ""
                val note = if (source.available) "${source.label} · ${model.label}$low" else "Needs ${source.label}"
                addView(text(note, TypeScale.BodySmall, p.muted, 3).apply { includeFontPadding = false })
            })
            if (source.available) {
                if (ctx.resources.configuration.screenWidthDp > 406)
                    addView(providerIcon(source.id, source = source.source))
                quota(source)
            } else addView(caption("Set up on desktop"))
        } else {
            if (special) {
                addView(providerIcon(source.id, source = source.source))
                gap(8)
            }
            val label = caption(model.label, EdzetUi.FS_13, p.ink)
            // Measure the fit badge before truncating a long model name.
            fill(object : LinearLayout(ctx) {
                init { gravity = Gravity.CENTER_VERTICAL }
                override fun onMeasure(widthMeasureSpec: Int, heightMeasureSpec: Int) {
                    super.onMeasure(widthMeasureSpec, heightMeasureSpec)
                    // Leave the language tag beside short names, not beside the pin.
                    val natural = kotlin.math.ceil(label.paint.measureText(label.text.toString())).toInt() + dp(2)
                    if (label.measuredWidth > natural) label.measure(
                        MeasureSpec.makeMeasureSpec(natural, MeasureSpec.EXACTLY),
                        MeasureSpec.makeMeasureSpec(label.measuredHeight, MeasureSpec.EXACTLY))
                }
            }.apply {
                val badge = row().apply {
                    if (option.fit.isNotEmpty()) {
                        addView(icon(R.drawable.picker_languages, p.muted, 12))
                        contentDescription = option.fit
                        if (model.rank.isNotBlank()) {
                            inset(5, 2, 2)
                            background = surface(p.container, 6)
                            gap(3)
                            addView(caption(if (model.rank == "best") "Best" else "Cheapest", color = p.ink))
                        }
                    }
                }
                addView(label, LinearLayout.LayoutParams(0, WRAP, 1f))
                if (option.fit.isNotEmpty()) {
                    gap(8)
                    addView(badge)
                }
            })
            val pinned = option.pinned(pins, unpinned)
            addView(icon(if (pinned) R.drawable.picker_pin_filled else R.drawable.picker_pin,
                if (pinned) p.accent else p.quiet, 48, pad = 16).apply {
                addOnLayoutChangeListener { view, _, _, _, _, _, _, _, _ ->
                    val bounds = android.graphics.Rect()
                    view.getHitRect(bounds)
                    bounds.inset(-dp(8), 0)
                    (view.parent as View).touchDelegate = android.view.TouchDelegate(bounds, view)
                }
                isSelected = pinned
                contentDescription = (if (pinned) "Unpin " else "Pin ") + model.label
                foreground = feedback()
                setOnClickListener {
                    if (pinned) {
                        pins.remove(option.key)
                        unpinned.add(option.key)
                    } else {
                        pins.add(option.key)
                        unpinned.remove(option.key)
                    }
                    prefs.edit().putStringSet("pins", pins.toSet())
                        .putStringSet("unpinned", unpinned.toSet()).apply()
                    render()
                }
            })
        }
        gap(4)
        addView(icon(R.drawable.ic_check, p.accent, 16, pad = 1).apply {
            visibility = if (selected) View.VISIBLE else View.INVISIBLE
            contentDescription = "In use"
        })
    }

    private fun buildFilters() {
        concepts.removeAllViews()
        brands.removeAllViews()
        fun chip(mode: ChatFilter, choice: ChatChoice? = null) {
            val strip = if (choice == null) concepts else brands
            val active = filter == mode && provider == choice
            val color = if (active) p.accent else p.muted
            val name = when (choice?.id) {
                "claude" -> "Claude"
                else -> choice?.label ?: mode.name
            }
            val chip = row().apply {
                gravity = Gravity.CENTER
                minimumHeight = dp(48)
                minimumWidth = dp(48)
                isSelected = active
                isFocusable = true
                contentDescription = if (choice == null) name else "${choice.label} models"
                tooltipText = contentDescription
                foreground = feedback()
                background = when {
                    active -> surface(p.tint, 6, androidx.core.graphics.ColorUtils.setAlphaComponent(p.accent, 64))
                    choice == null -> surface(p.container, 6)
                    else -> surface(Color.TRANSPARENT, 6, p.line)
                }
                if (choice != null) {
                    addView(providerIcon(choice.id, 13, choice.available, choice.source, color))
                    if (!choice.available && !active) alpha = .65f
                    if (wide) gap(5)
                }
                if (choice == null || wide) addView(caption(name, if (wide) EdzetUi.FS_12 else EdzetUi.FS_11, color, if (active) 600 else 400))
                setOnClickListener {
                    filter = if (active) ChatFilter.All else mode
                    provider = if (active) null else choice
                    preferred = provider
                    highlight = -1
                    buildFilters()
                    render(true, search.text.isNotBlank())
                }
            }
            strip.addView(chip, LinearLayout.LayoutParams(if (choice == null) 0 else WRAP, WRAP, 1f).apply {
                if (strip.childCount > 0) leftMargin = dp(4)
            })
        }
        for (mode in ChatFilter.entries) chip(mode)
        val order = listOf("claude", "codex", "antigravity")
        for (choice in catalog.providers.sortedBy { order.indexOf(it.id).let { n -> if (n < 0) 3 else n } })
            chip(ChatFilter.All, choice)
        brands.parent?.let { (it as View).visibility = if (brands.childCount > 0) View.VISIBLE else View.GONE }
    }

    private fun preferredLevel(option: ChatOption) =
        option.preferred(current, prefs.getString("effort:${option.key}", null))

    private fun showThinking() {
        val option = items.getOrNull(highlight)?.option ?: catalog.active(current)
        thinking.removeAllViews()
        thinking.visibility = View.GONE
        if (option == null || !option.provider.available || option.model.id.isEmpty() || option.model.efforts.size < 2) return
        thinking.visibility = View.VISIBLE
        thinking.addView(caption("Thinking", EdzetUi.FS_12, p.ink, 600))
        thinking.gap(5)
        if (ctx.resources.configuration.screenWidthDp > 406) thinking.fill(caption(option.model.label, EdzetUi.FS_12))
        else thinking.addView(View(ctx), LinearLayout.LayoutParams(0, 1, 1f))
        val levels = row().apply {
            background = surface(p.container, 8, p.line)
            inset(2, 2, 2)
        }
        val level = preferredLevel(option.copy(pick = ""))
        option.model.efforts.forEach { effort ->
            val selected = effort == level
            levels.addView(caption(effortLabel(effort), EdzetUi.FS_12, if (selected) p.ink else p.muted, 500).apply {
                minWidth = dp(48)
                minHeight = dp(48)
                val pad = dp(if (wide) 9 else 5)
                setPadding(pad, 0, pad, 0)
                isSelected = selected
                isFocusable = true
                contentDescription = "${option.model.label}, thinking ${effortLabel(effort)}"
                if (selected) background = surface(p.elevated, 6)
                foreground = feedback()
                setOnClickListener {
                    current = option.choice(effort)
                    choose(option, effort)
                    render()
                }
            })
        }
        thinking.addView(HorizontalScrollView(ctx).apply {
            isHorizontalScrollBarEnabled = false
            addView(levels)
        })
    }

    internal val panel = object : LinearLayout(ctx) {
        override fun onMeasure(widthMeasureSpec: Int, heightMeasureSpec: Int) {
            val limit = minOf(dp(570), MeasureSpec.getSize(heightMeasureSpec).takeIf { it > 0 } ?: dp(570))
            super.onMeasure(widthMeasureSpec, MeasureSpec.makeMeasureSpec(limit, MeasureSpec.AT_MOST))
        }
    }.apply {
        orientation = LinearLayout.VERTICAL
        layoutDirection = View.LAYOUT_DIRECTION_LTR
        background = surface(p.elevated, 12)
        clipToOutline = true
        accessibilityPaneTitle = "Choose what writes for you"
        addView(column().apply {
            inset(10, 10, 7)
            addView(row().apply {
                minimumHeight = dp(48)
                setPadding(dp(9), 0, 0, 0)
                background = surface(p.container, 8, p.line)
                addView(icon(R.drawable.ic_search, p.muted, 14))
                gap(8)
                fill(search.apply {
                    hint = "Search models and providers…"
                    setSingleLine()
                    inputType = android.text.InputType.TYPE_CLASS_TEXT or
                        android.text.InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS
                    textAlignment = View.TEXT_ALIGNMENT_TEXT_START
                    setPadding(0, 0, 0, 0)
                    minHeight = dp(48)
                    textSize = EdzetUi.FS_13
                    background = null
                    setOnFocusChangeListener { v, focused ->
                        (v.parent as View).background = surface(if (focused) p.paper else p.container, 8, if (focused) p.fieldLine else p.line)
                    }
                })
                addView(clear)
            })
            space(7)
            addView(concepts, FULL, WRAP)
            addView(HorizontalScrollView(ctx).apply {
                setPadding(0, dp(5), 0, 0)
                isFillViewport = true
                isHorizontalScrollBarEnabled = false
                addView(brands)
            }, FULL, WRAP)
        }, FULL, WRAP)
        rule()
        addView(list, LinearLayout.LayoutParams(FULL, WRAP, 1f))
        addView(thinking.apply {
            inset(9, 6, 6)
            gravity = Gravity.CENTER_VERTICAL
            background = android.graphics.drawable.LayerDrawable(arrayOf(
                ColorDrawable(p.line), ColorDrawable(p.elevated)
            )).apply { setLayerInset(1, 0, dp(1), 0, 0) }
        }, FULL, WRAP)
        rule()
        addView(row().apply {
            inset(6)
            setBackgroundColor(p.canvas)
            addView(refreshButton)
            addView(View(ctx), LinearLayout.LayoutParams(0, 1, 1f))
            addView(caption("AI Setup on desktop", EdzetUi.FS_12))
            gap(10)
        }, FULL, WRAP)
    }

    var trigger: View? = null
    val sheet = studioDialog(ctx).create().apply {
        setOnShowListener {
            setContentView(panel)
            window?.apply {
                setBackgroundDrawable(ColorDrawable(Color.TRANSPARENT))
                clearFlags(android.view.WindowManager.LayoutParams.FLAG_ALT_FOCUSABLE_IM)
                if (android.os.Build.VERSION.SDK_INT >= 30) {
                    setSoftInputMode(android.view.WindowManager.LayoutParams.SOFT_INPUT_STATE_ALWAYS_HIDDEN)
                } else {
                    @Suppress("DEPRECATION")
                    setSoftInputMode(android.view.WindowManager.LayoutParams.SOFT_INPUT_ADJUST_RESIZE or
                        android.view.WindowManager.LayoutParams.SOFT_INPUT_STATE_ALWAYS_HIDDEN)
                }
                setLayout(dp((ctx.resources.configuration.screenWidthDp - 16).coerceAtMost(454)), WRAP)
                setGravity(Gravity.BOTTOM)
                attributes = attributes.apply { y = dp(12) }
                trigger?.let { anchor(it, this) }
            }
        }
    }

    private fun anchor(trigger: View, window: android.view.Window) {
        val root = trigger.rootView
        val location = IntArray(2)
        trigger.getLocationInWindow(location)
        val available = location[1]
        if (available < dp(300)) return
        window.apply {
            setLayout(minOf(root.width - dp(32), dp(454)), WRAP)
            attributes = attributes.apply {
                y = (root.height - available).coerceIn(dp(12), dp(120))
                dimAmount = 0f
            }
        }
    }

    private fun activate(item: Item) {
        if (item.more > 0) {
            expanded.add(item.source!!.id)
            render()
        } else item.option?.takeIf { it.provider.available }?.let {
            choose(it, preferredLevel(it))
            sheet.dismiss()
        }
    }

    private fun reset() {
        filter = ChatFilter.All
        provider = null
        preferred = null
        highlight = -1
        buildFilters()
        search.text.clear()
        render(true)
    }

    init {
        buildFilters()
        list.adapter = adapter
        list.setOnItemClickListener { _, view, index, _ ->
            items.getOrNull(index)?.takeIf { it == view.tag && sheet.isShowing }?.let(::activate)
        }
        search.doAfterTextChanged { render(true, search.text.isNotEmpty()) }
        search.setOnKeyListener { _, key, event ->
            if (event.action != KeyEvent.ACTION_DOWN) return@setOnKeyListener false
            val choices = items.indices.filter { items[it].enabled }
            if (choices.isEmpty()) return@setOnKeyListener false
            val index = if (highlight >= 0) choices.indexOf(highlight)
                else choices.indexOfFirst { items[it].option?.selected(current) == true }
            when {
                event.isCtrlPressed && key in KeyEvent.KEYCODE_1..KeyEvent.KEYCODE_9 ->
                    choices.getOrNull(key - KeyEvent.KEYCODE_1)?.let { activate(items[it]) }
                key == KeyEvent.KEYCODE_ENTER -> activate(items[choices[index.coerceAtLeast(0)]])
                key == KeyEvent.KEYCODE_DPAD_DOWN || key == KeyEvent.KEYCODE_DPAD_UP -> {
                    val down = key == KeyEvent.KEYCODE_DPAD_DOWN
                    highlight = choices[if (index < 0 && !down) choices.lastIndex else
                        (index + if (down) 1 else -1).mod(choices.size)]
                    adapter.notifyDataSetChanged()
                    list.smoothScrollToPosition(highlight)
                    showThinking()
                }
                else -> return@setOnKeyListener false
            }
            true
        }
        render()
    }

    fun beginRefresh() {
        refreshing = true
        refreshFailed = false
        refreshButton.isEnabled = false
        refreshButton.text = "Refreshing…"
    }

    fun refresh(updated: List<ChatChoice>, settings: ChatSettings, force: Boolean = false, failed: Boolean = false) {
        current = settings
        val changed = catalog.providers != updated
        refreshFailed = failed
        refreshing = false
        catalog = if (force && !failed) ChatCatalog(updated) else catalog.refreshed(updated)
        if (changed) {
            provider = updated.find { it.id == provider?.id }
            preferred = provider
            buildFilters()
        }
        render()
    }

    fun render(reset: Boolean = false, keyboard: Boolean = false) {
        val anchor = if (reset || !list.canScrollVertically(-1)) null else items.getOrNull(list.firstVisiblePosition)
        val top = list.getChildAt(0)?.top ?: 0
        val saved = buildMap {
            for (choice in catalog.providers) prefs.getString("model:${choice.id}", null)?.let { put(choice.id, it) }
            if (current.explicit || current.model.isNotEmpty()) put(current.harness, current.model)
        }
        val query = search.text.toString().trim()
        clear.visibility = if (search.text.isEmpty()) View.GONE else View.VISIBLE
        val sections = catalog.sections(query, filter, provider, pins, saved, unpinned, current, expanded)
        val loading = catalog.request(preferred) != null
        refreshButton.isEnabled = !loading && !refreshing
        refreshButton.text = if (refreshing) "Refreshing…" else "Refresh"
        refreshButton.alpha = if (refreshButton.isEnabled) 1f else .55f
        val previous = items.getOrNull(highlight)
        items = buildList {
            if (refreshFailed) add(Item("", note = "Couldn’t refresh models."))
            for (section in sections) {
                val source = section.provider
                val head = Item(section.title, source)
                add(head)
                if (source?.available == false) continue
                section.options.forEach { add(head.copy(option = it)) }
                if (section.hidden > 0) add(head.copy(more = section.hidden))
                if (source != null && section.options.none { it.model.id.isNotEmpty() } &&
                    catalog.request(source)?.first == source) add(head.copy(note = "Finding models…"))
            }
            val failed = catalog.failed.filter { provider == null || provider == it }
            if (failed.isNotEmpty()) add(Item("", note = "Unavailable · " + failed.joinToString { it.label }))
            if (sections.isEmpty() && failed.isEmpty()) {
                val message = when {
                    loading -> "Finding models…"
                    query.isNotEmpty() -> "Nothing matches “\u2068$query\u2069”."
                    filter == ChatFilter.Pinned -> "No pinned models yet. Pin one from its row."
                    else -> "Nothing here yet. Set up an AI to see models."
                }
                add(Item("", note = message, reset = !loading && (filter != ChatFilter.All || query.isNotEmpty())))
            }
        }
        highlight = when {
            keyboard -> items.indexOfFirst { it.enabled }
            !reset && previous != null && previous in items -> items.indexOf(previous)
            query.isNotEmpty() -> items.indexOfFirst { it.enabled }
            else -> -1
        }
        adapter.notifyDataSetChanged()
        if (anchor == null) list.setSelection(0)
        else list.setSelectionFromTop(items.indexOf(anchor).takeIf { it >= 0 } ?: list.firstVisiblePosition, top)
        showThinking()
    }
}
