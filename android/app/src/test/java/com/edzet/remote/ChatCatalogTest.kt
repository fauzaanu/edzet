package com.edzet.remote

import org.junit.Assert.*
import org.junit.Test

class ChatCatalogTest {
    private val plugin = ChatChoice("openrouter", "OpenRouter", source = "plugin")
    private val local = ChatChoice("local", "Local")
    private val default = ChatModel("", "Default", emptyList())
    private fun ChatCatalog.all(query: String = "", provider: ChatChoice? = null) =
        search(query, ChatFilter.All, provider, emptySet())

    @Test fun everyPageIsSearchableWithExactIdsAndProviderIdentity() {
        val catalog = ChatCatalog(listOf(local, plugin))
        val rows = List(4097) { ChatModel("Vendor/Family-$it:free", "Family $it", listOf("low", "xhigh")) }
        var cursor = ""
        val pages = (listOf(default) + rows).chunked(128)
        pages.forEachIndexed { i, page ->
            assertEquals(plugin to cursor, catalog.request(plugin))
            val after = if (i == pages.lastIndex) "" else "opaque-$i"
            catalog.append(plugin, cursor, page, after)
            cursor = after
        }
        assertEquals(local to "", catalog.request(null))
        catalog.append(local, "", listOf(default, rows.last()), "")
        assertNull(catalog.request(null))
        assertEquals(4100, catalog.all().size)
        val last = catalog.all("OPENrouter family 4096").single()
        assertEquals("Family 4096", last.model.label)
        assertEquals(mapOf("harness" to "openrouter", "model" to "Vendor/Family-4096:free", "effort" to "xhigh"),
            last.choice("xhigh").fields())
        assertEquals(2, catalog.all("vendor/family-4096:free").size)
        assertEquals(local, catalog.all("4096", local).single().provider)
        assertEquals(mapOf("harness" to "openrouter", "model" to "", "effort" to ""),
            catalog.all("Default", plugin).single().choice("").fields())
    }

    @Test fun groupedVariantsAcrossPagesUseRawIdsAndOnePin() {
        val catalog = ChatCatalog(listOf(plugin))
        catalog.append(plugin, "", listOf(ChatModel("vendor/gemini-hydrogen_HIGH", "Gemini Hydrogen (High)",
            emptyList(), "vendor/gemini-hydrogen", "high", true, "best")), "next")
        catalog.append(plugin, "next", listOf(ChatModel("vendor/gemini-hydrogen-low", "Gemini Hydrogen Low",
            emptyList()), ChatModel("vendor/gemini-hydrogen-xhigh", "Gemini Hydrogen Extra High", emptyList())), "")
        val option = catalog.all("hydrogen_HIGH", plugin).single()
        assertEquals("Gemini Hydrogen", option.model.label)
        assertEquals(listOf("low", "high", "extra"), option.model.efforts)
        assertEquals("openrouter:vendor/gemini-hydrogen", option.key)
        assertEquals(option, catalog.search("thaana", ChatFilter.Pinned, null, setOf(option.key)).single())
        val choice = option.choice("high")
        assertEquals("vendor/gemini-hydrogen_HIGH", choice.model)
        assertEquals("", choice.fields()["effort"])
        assertEquals("high", option.level(choice))
        assertTrue(option.selected(choice))
        assertFalse(option.selected(choice.copy(harness = "local")))
        assertEquals("vendor/gemini-hydrogen-xhigh", option.choice("extra").model)
    }

    @Test fun emptyUnavailableAndLateProvidersAreDistinctAndStalePagesAreIgnored() {
        val unavailable = plugin.copy(available = false, reason = "Set up on desktop")
        val empty = ChatCatalog(emptyList())
        assertNull(empty.request(null))
        assertTrue(empty.all().isEmpty())
        val catalog = empty.refreshed(listOf(unavailable, local))
        assertEquals(local to "", catalog.request(unavailable))
        catalog.append(local, "", emptyList(), "")
        assertTrue(local in catalog.failed)
        assertNull(catalog.request(null))
        val setup = catalog.all(provider = unavailable).single()
        assertFalse(setup.provider.available)
        assertThrows(IllegalArgumentException::class.java) { setup.choice("") }
        val live = catalog.refreshed(listOf(plugin, local))
        live.append(plugin, "", listOf(default), "next")
        live.append(plugin, "", listOf(ChatModel("stale", "Stale", emptyList())), "")
        assertTrue(live.all("stale").isEmpty())
        live.append(plugin, "next", listOf(default), "next")
        assertTrue(plugin in live.failed)
        live.append(local, "", null, "")
        assertNull(live.request(null))
        assertTrue(local in live.failed)
    }

    @Test fun picksUseQuotaAndRememberTheModelWhileUnknownQuotaIsNotZero() {
        val first = local.copy(quotaLeft = 5)
        val second = plugin.copy(quotaLeft = 87)
        val third = ChatChoice("claude", "Claude Code")
        val catalog = ChatCatalog(listOf(first, second, third))
        val best = ChatModel("gemini-hydrogen", "Gemini Hydrogen", listOf("low", "high"))
        val ordinary = ChatModel("other", "Other", emptyList())
        catalog.append(first, "", listOf(default, best, ChatModel("claude-haiku", "Claude Haiku", emptyList())), "")
        catalog.append(second, "", listOf(default, best, ordinary), "")
        catalog.append(third, "", listOf(default, ChatModel("haiku", "Haiku", emptyList())), "")
        val picks = catalog.search("", ChatFilter.Picks, null, emptySet(), mapOf(second.id to ordinary.id))
        assertEquals(listOf("Best Dhivehi", "Cheapest good", "Most quota left"), picks.map { it.pick })
        assertEquals(listOf(second, third, second), picks.map { it.provider })
        assertEquals(ordinary.id, picks.last().model.id)
        assertEquals(4, catalog.search("", ChatFilter.Dhivehi, null, emptySet()).size)
        assertThrows(IllegalArgumentException::class.java) { picks.first().choice("max") }
    }

    @Test fun desktopDefaultsAndEffortsRespectThreadAndUserOverrides() {
        val desktop = plugin.copy(defaultProvider = true)
        assertEquals(desktop, listOf(local, desktop).defaultChoice())
        assertEquals(local, listOf(local, desktop.copy(available = false)).defaultChoice())
        val catalog = ChatCatalog(listOf(local, desktop))
        val saved = ChatModel("vendor/foo", "Foo", listOf("low", "medium", "high"), saved = true,
            savedEffort = "medium", pinned = true)
        catalog.append(desktop, "", listOf(default), "next")
        catalog.append(desktop, "next", listOf(saved), "")
        val option = catalog.saved(desktop)!!
        assertEquals("medium", option.preferred(ChatSettings(desktop.id)))
        assertEquals("high", option.preferred(ChatSettings(desktop.id), "high"))
        assertEquals("low", option.preferred(ChatSettings(desktop.id, saved.id, "low"), "high"))
        assertEquals("low", option.copy(model = saved.copy(savedEffort = "max")).preferred(ChatSettings(desktop.id)))
        assertEquals(listOf(option), catalog.search("", ChatFilter.Pinned, null, emptySet()))
        assertTrue(catalog.search("", ChatFilter.Pinned, null, emptySet(), unpinned = setOf(option.key)).isEmpty())
    }

    @Test fun savedVariantAndDesktopPicksAreResolvedAcrossPages() {
        val catalog = ChatCatalog(listOf(local, plugin))
        catalog.append(local, "", listOf(ChatModel("gemini-hydrogen", "Gemini Hydrogen", emptyList())), "")
        catalog.append(plugin, "", listOf(default, ChatModel("family-low", "Family Low", emptyList(),
            baseId = "family", variant = "low", pinned = true, picks = setOf("best"))), "more")
        catalog.append(plugin, "more", listOf(ChatModel("family-max", "Family Max", emptyList(),
            baseId = "family", variant = "max", saved = true, picks = setOf("quota"))), "")
        val saved = catalog.saved(plugin)!!
        val current = ChatSettings(plugin.id)
        assertEquals("family-max", saved.choice(saved.preferred(current)).model)
        assertEquals("", saved.choice("max").effort)
        val picks = catalog.search("", ChatFilter.Picks, null, emptySet())
        assertEquals(listOf("Best Dhivehi", "Most quota left"), picks.map { it.pick })
        assertEquals("family-low", picks.first().choice(picks.first().preferred(current)).model)
        assertEquals("family-max", picks.last().choice(picks.last().preferred(current)).model)
        assertEquals(saved.key, catalog.search("", ChatFilter.Pinned, null, emptySet()).single().key)
    }
}
