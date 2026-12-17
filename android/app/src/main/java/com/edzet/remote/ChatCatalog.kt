package com.edzet.remote

internal fun effortLabel(level: String) = when (level) {
    "xhigh" -> "Extra"
    else -> level.replaceFirstChar { it.uppercase() }
}

private val levels = listOf("low", "medium", "high", "extra", "max")
private val suffix = Regex("""^(.+?)[-_](low|medium|high|extra|xhigh|max)$""", RegexOption.IGNORE_CASE)
private val labelSuffix = Regex("""\s*(?:\(|[-–—]\s*|\b)(low|medium|high|extra\s*high|extra|xhigh|max)\)?$""", RegexOption.IGNORE_CASE)
private fun normalize(level: String) = when (val token = level.lowercase().replace(" ", "")) {
    "xhigh", "extrahigh" -> "extra"
    else -> token
}

internal fun List<ChatChoice>.defaultChoice() =
    find { it.available && it.defaultProvider } ?: find { it.available }

internal data class ChatOption(
    val provider: ChatChoice, val model: ChatModel,
    val variants: Map<String, ChatModel> = emptyMap(), val pick: String = "",
) {
    val key = provider.id + ":" + model.id
    val fit = when {
        model.rank == "best" -> "Best Dhivehi"
        model.rank == "cheapest" -> "Cheapest good"
        model.dhivehi -> "Dhivehi"
        else -> ""
    }
    val ids = variants.values.joinToString(" · ") { it.id }.ifEmpty { model.id }
    private val words = "${provider.id} ${provider.label} ${model.id} ${model.label} $ids $fit $pick " +
        (if (fit.isEmpty()) "" else "dhivehi thaana ") + variants.values.joinToString(" ") { it.label }

    fun matches(terms: List<String>) = terms.all { words.contains(it, ignoreCase = true) }
    fun represents(id: String) = model.id == id || variants.values.any { it.id == id }
    fun selected(settings: ChatSettings) = provider.id == settings.harness && represents(settings.model)
    fun level(settings: ChatSettings) = variants.entries.find { it.value.id == settings.model }?.key ?: settings.effort
    fun displayLabel(level: String) = variants[level]?.label ?: model.label
    fun preferred(current: ChatSettings, remembered: String? = null): String {
        val savedVariant = variants.entries.find { it.value.saved }?.key
        return when {
            pick == "Best Dhivehi" && "low" in model.efforts -> "low"
            selected(current) && level(current) in model.efforts -> level(current)
            remembered != null && remembered in model.efforts -> remembered
            savedVariant != null -> savedVariant
            model.savedEffort in model.efforts -> model.savedEffort
            else -> model.preferredEffort(current, provider.id)
        }
    }
    fun choice(effort: String): ChatSettings {
        require(provider.available && (if (model.efforts.isEmpty()) effort.isEmpty() else effort in model.efforts))
        val variant = variants[effort]
        return ChatSettings(provider.id, variant?.id ?: model.id, if (variant == null) effort else "", explicit = true)
    }
}

private val gemini = Regex("""\bgemini\b""")
private val claude = Regex("""\bclaude\b""")

// Older desktops only send raw IDs. Group the same thinking suffixes as
// groupProviderModels, while keeping every wire value untouched.
private fun ChatChoice.group(raw: ChatModel, existing: Map<String, ChatOption>): ChatOption {
    val match = suffix.matchEntire(raw.id)
    val base = raw.baseId.ifEmpty { match?.groupValues?.get(1) ?: raw.id }
    val variant = normalize(raw.variant.ifEmpty { match?.groupValues?.get(2).orEmpty() })
    val old = existing[base]
    val variants = old?.variants.orEmpty().toMutableMap()
    var label = raw.label
    if (variant in levels) {
        variants.putIfAbsent(variant, raw)
        val end = labelSuffix.find(label)
        if (end != null && normalize(end.groupValues[1]) == variant)
            label = label.take(end.range.first).trim().ifEmpty { base }
        label = old?.model?.label ?: if (label == raw.id) base else label
    }
    val names = "$base $label".lowercase()
    val isGemini = gemini.containsMatchIn(names)
    val isClaude = id == "claude" || claude.containsMatchIn(names)
    val rank = raw.rank.ifEmpty {
        when {
            isGemini && "hydrogen" in names -> "best"
            isClaude && "haiku" in names -> "cheapest"
            else -> old?.model?.rank.orEmpty()
        }
    }
    val sorted = levels.filter { it in variants }.associateWith { variants.getValue(it) }
    val model = raw.copy(id = base, label = label,
        efforts = if (sorted.isEmpty()) raw.efforts else sorted.keys.toList(),
        dhivehi = base.isNotEmpty() && (raw.dhivehi || isGemini || isClaude || old?.model?.dhivehi == true),
        rank = rank, pinned = raw.pinned || old?.model?.pinned == true,
        saved = raw.saved || old?.model?.saved == true,
        picks = raw.picks + old?.model?.picks.orEmpty())
    return ChatOption(this, model, sorted)
}

internal enum class ChatFilter { All, Picks, Dhivehi, Pinned }

// A catalog belongs to one open sheet. Cursors are opaque and provider-specific.
internal class ChatCatalog(val providers: List<ChatChoice>) {
    private val pages = providers.filter { it.available }.associateWith { linkedMapOf<String, ChatOption>() }
    private val cursors = pages.keys.associateWith { mutableSetOf<String>() }
    private val next = pages.keys.associateWith { "" }.toMutableMap()
    val failed = mutableSetOf<ChatChoice>()

    fun refreshed(updated: List<ChatChoice>): ChatCatalog {
        val fresh = ChatCatalog(updated)
        for ((provider, rows) in pages) {
            if (provider in failed || provider in next || rows.keys.none(String::isNotEmpty)) continue
            if (provider !in fresh.pages) continue
            fresh.pages.getValue(provider).putAll(rows)
            fresh.next.remove(provider)
        }
        return fresh
    }

    fun request(preferred: ChatChoice?): Pair<ChatChoice, String>? {
        val provider = preferred?.takeIf { it in next } ?: next.keys.firstOrNull() ?: return null
        return provider to next.getValue(provider)
    }

    fun append(provider: ChatChoice, cursor: String, models: List<ChatModel>?, after: String) {
        if (next[provider] != cursor) return
        val rows = pages.getValue(provider)
        next.remove(provider)
        if (models == null || (after.isNotEmpty() && !cursors.getValue(provider).add(after))) {
            failed.add(provider)
            return
        }
        for (model in models) {
            val option = provider.group(model, rows)
            rows[option.model.id] = option
        }
        if (after.isNotEmpty()) next[provider] = after
        else if (rows.isEmpty()) failed.add(provider)
    }

    fun saved(provider: ChatChoice) = pages[provider]?.values?.find { it.model.saved }

    private fun setup(provider: ChatChoice, pick: String = "") =
        ChatOption(provider, ChatModel("", provider.label, emptyList()), pick = pick)

    private fun picks(saved: Map<String, String>) = buildList {
        for ((rank, title) in listOf("best" to "Best Dhivehi", "cheapest" to "Cheapest good")) {
            val candidates = pages.values.mapNotNull { rows -> rows.values.find { it.model.rank == rank } }
            val choice = pages.values.firstNotNullOfOrNull { rows -> rows.values.find { rank in it.model.picks } }
                ?: candidates.find { (it.provider.quotaLeft ?: 100) > 5 } ?: candidates.firstOrNull()
            if (choice != null) add(choice.copy(pick = title))
            else if (next.isEmpty()) {
                val cli = if (rank == "best") "antigravity" else "claude"
                val needs = providers.filter { !it.available && (it.id == cli || it.source == "plugin") }
                if (needs.isNotEmpty()) add(setup(needs.first().copy(label = needs.joinToString(" or ") { it.label },
                    reason = ""), title))
            }
        }
        val reported = pages.keys.filter { it.quotaLeft != null }
        val quota = pages.values.firstNotNullOfOrNull { rows -> rows.values.find { "quota" in it.model.picks } }
        val provider = quota?.provider ?: reported.takeIf { it.size > 1 }?.maxBy { it.quotaLeft!! }
        if (provider != null) {
            val rows = pages.getValue(provider)
            val selected = saved[provider.id]?.let { id -> rows.values.find { it.represents(id) } }
                ?: quota ?: saved(provider) ?: rows[""]
            if (selected != null) add(selected.copy(pick = "Most quota left"))
        }
    }

    fun active(settings: ChatSettings) = pages.entries.find { it.key.id == settings.harness }
        ?.value?.values?.find { it.selected(settings) }

    fun search(query: String, filter: ChatFilter, provider: ChatChoice?, pins: Set<String>,
               saved: Map<String, String> = emptyMap(), unpinned: Set<String> = emptySet()) =
        sections(query, filter, provider, pins, saved, unpinned).flatMap { it.options }

    fun sections(query: String, filter: ChatFilter, provider: ChatChoice?, pins: Set<String>,
                 saved: Map<String, String>, unpinned: Set<String>, current: ChatSettings? = null,
                 expanded: Set<String> = emptySet()) = buildList {
        val terms = query.trim().split(Regex("""\s+""")).filter(String::isNotEmpty)
        val all = filter == ChatFilter.All && provider == null
        if (all || filter == ChatFilter.Picks) {
            val matches = picks(saved).filter { option ->
                val note = if (option.provider.available) option.provider.label + " " + option.model.label else ""
                terms.all { (option.pick + " " + note).contains(it, ignoreCase = true) }
            }
            if (matches.isNotEmpty()) add(PickerSection("For your writing", matches))
        }
        if (filter == ChatFilter.Picks) return@buildList
        if (filter == ChatFilter.Pinned || (all && terms.isEmpty())) {
            val matches = pages.values.flatMap { rows ->
                rows.values.filter { it.pinned(pins, unpinned) && it.matches(terms) }
            }
            if (matches.isNotEmpty()) add(PickerSection("Pinned", matches))
        }
        if (filter == ChatFilter.Pinned) return@buildList
        for ((source, rows) in pages) {
            if (provider != null && source != provider) continue
            val matches = rows.values.filter {
                (filter != ChatFilter.Dhivehi || it.fit.isNotEmpty()) && it.matches(terms)
            }
            if (matches.isEmpty() && (terms.isNotEmpty() || filter == ChatFilter.Dhivehi)) continue
            val shown = if (current != null && all && terms.isEmpty() && matches.size > 8 && source.id !in expanded) {
                val kept = matches.sortedBy {
                    when {
                        it.model.id.isEmpty() || it.selected(current) -> 0
                        it.model.rank.isNotEmpty() -> 1
                        it.model.dhivehi || it.pinned(pins, unpinned) -> 2
                        else -> 3
                    }
                }.take(6).map { it.key }.toSet()
                matches.filter { it.key in kept }
            } else matches
            add(PickerSection(source.label, shown, source, matches.size - shown.size))
        }
        if (filter == ChatFilter.All) for (item in providers) {
            if (item.available || (provider != null && item != provider)) continue
            val option = setup(item)
            if (option.matches(terms)) add(PickerSection(item.label, listOf(option), item))
        }
    }
}

internal fun ChatOption.pinned(pins: Set<String>, unpinned: Set<String>) =
    key in pins || (model.pinned && key !in unpinned)

internal data class PickerSection(
    val title: String, val options: List<ChatOption>, val provider: ChatChoice? = null, val hidden: Int = 0,
)
