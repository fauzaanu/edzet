package com.edzet.remote

import org.junit.Assert.*
import org.junit.Test

class PickerSectionsTest {
    private val provider = ChatChoice("codex", "Codex")
    private val current = ChatSettings("codex", "model-12")
    private val catalog = ChatCatalog(listOf(provider)).apply {
        append(provider, "", listOf(ChatModel("", "Default", emptyList())) + (1..12).map {
            ChatModel("model-$it", "Model $it", emptyList(), pinned = it == 10)
        }, "")
    }

    private fun sections(query: String = "", mode: ChatFilter = ChatFilter.All, source: ChatChoice? = null,
                         expanded: Set<String> = emptySet()) =
        catalog.sections(query, mode, source, emptySet(), emptyMap(), emptySet(), current, expanded)

    @Test fun shortlistPreservesOrderAndKeepsActiveDefaultAndFavorite() {
        val sections = sections()
        assertEquals(listOf("Pinned", "Codex"), sections.map { it.title })
        assertEquals(listOf("", "model-1", "model-2", "model-3", "model-10", "model-12"),
            sections.last().options.map { it.model.id })
        assertEquals(7, sections.last().hidden)
        assertEquals(13, sections(expanded = setOf("codex")).last().options.size)
        assertEquals(13, sections(source = provider).single().options.size)
    }

    @Test fun searchDropsDuplicatePinnedSectionAndReachesHiddenModels() {
        assertEquals("Codex", sections("model-10").single().title)
        assertEquals("Pinned", sections("model-10", ChatFilter.Pinned).single().title)
        assertEquals("model-7", sections("codex 7").single().options.single().model.id)
        assertTrue(sections("7", ChatFilter.Pinned).isEmpty())
        assertEquals("model-12", catalog.active(current)?.model?.id)
    }
}
