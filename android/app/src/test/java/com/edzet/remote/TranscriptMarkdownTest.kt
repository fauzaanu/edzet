package com.edzet.remote

import java.time.Instant
import org.junit.Assert.assertEquals
import org.junit.Test

class TranscriptMarkdownTest {
    @Test fun mixedTextAndFencedCode() {
        val reply = chatMarkdown("## Notes\n> *ދިވެހި* ~~old~~\n+ file_name_here\n```\n**literal**\n```")
        assertEquals("Notes\nދިވެހި old\n• file_name_here\n**literal**", reply.text)
        assertEquals(listOf(ChatStyle.HEADING, ChatStyle.ITALIC, ChatStyle.STRIKE, ChatStyle.QUOTE,
            ChatStyle.CODE), reply.ranges.map { it.style })
        assertEquals(2, reply.ranges.first().level)
        assertEquals(1, reply.ranges.last().level)
    }

    @Test fun streamingMarkupStaysReadable() {
        for (source in listOf("In **progress", "Example\n```kt\n**literal**", "a_b_c", "~~partial")) {
            assertEquals(ChatMarkdown(source, emptyList()), chatMarkdown(source))
        }
    }

    @Test fun relativeTimeMatchesChatThresholds() {
        assertEquals("Just now", transcriptTime(Instant.EPOCH, 44_000))
        assertEquals("1m ago", transcriptTime(Instant.EPOCH, 45_000))
        assertEquals("2h ago", transcriptTime(Instant.EPOCH, 7_200_000))
        assertEquals("1d ago", transcriptTime(Instant.EPOCH, 86_400_000))
    }
}
