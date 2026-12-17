package com.edzet.remote

import java.util.Base64
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertThrows
import org.junit.Test

class WorkbookDownloadTest {
    private val chunk = 512 * 1024
    private fun frame(offset: Int, bytes: ByteArray, total: Int): JSONObject =
        JSONObject().put("ok", true).put("format", "workbook").put("projectId", "p")
            .put("documentId", "d").put("version", 42).put("size", total).put("offset", offset)
            .put("data", Base64.getEncoder().encodeToString(bytes))

    @Test fun inlineReply() {
        val reply = JSONObject("""{"ok":true,"version":42,"format":"sheets","sheets":[{"name":"Data","cells":[]}],"styles":[]}""")
        assertSame(reply, WorkbookDownload("p", "d").append(reply))
    }

    @Test fun splitUtf8AndRejectReplay() {
        val prefix = """{"ok":true,"format":"sheets","version":42,"styles":[{}],"sheets":[{"name":"Sheet","cells":[[0,0,""""
        val text = "a".repeat(chunk - prefix.length - 1) + "ހ".repeat(chunk / 2)
        val data = (prefix + text + """",0]]}]}""").encodeToByteArray()
        val transfer = WorkbookDownload("p", "d")
        for (offset in listOf(0, chunk)) {
            assertNull(transfer.append(frame(offset, data.copyOfRange(offset, offset + chunk), data.size)))
            assertEquals(offset + chunk, transfer.offset)
            assertEquals(42, transfer.version)
        }
        val last = frame(2 * chunk, data.copyOfRange(2 * chunk, data.size), data.size)
        val result = transfer.append(last)!!
        assertEquals(text, result.getJSONArray("sheets").getJSONObject(0)
            .getJSONArray("cells").getJSONArray(0).getString(2))
        assertThrows(IllegalStateException::class.java) { transfer.append(last) }
    }

    @Test fun malformedOrStaleContinuationInvalidatesTransfer() {
        val first = frame(0, ByteArray(chunk), chunk * 2 + 1)
        for ((key, value) in listOf("projectId" to "wrong", "documentId" to "wrong",
            "offset" to 0, "offset" to chunk + 0.5, "version" to 43, "version" to 4294967338L,
            "format" to "sheets", "size" to chunk * 2 + 2, "data" to "AA==", "data" to "!".repeat(699052))) {
            val transfer = WorkbookDownload("p", "d")
            assertNull(transfer.append(first))
            val bad = frame(chunk, ByteArray(chunk), chunk * 2 + 1).put(key, value)
            assertThrows(Exception::class.java) { transfer.append(bad) }
            assertThrows(IllegalStateException::class.java) { transfer.append(first) }
        }
    }

    @Test fun rejectExcessiveSizeAndMismatchedPayload() {
        val transfer = WorkbookDownload("p", "d")
        assertThrows(IllegalArgumentException::class.java) {
            transfer.append(frame(0, ByteArray(chunk), (8 shl 20) + 1))
        }
        val stale = """{"ok":true,"format":"sheets","version":41}""".padEnd(chunk * 2).encodeToByteArray()
        val next = WorkbookDownload("p", "d")
        assertNull(next.append(frame(0, stale.copyOfRange(0, chunk), stale.size)))
        assertThrows(IllegalArgumentException::class.java) {
            next.append(frame(chunk, stale.copyOfRange(chunk, stale.size), stale.size))
        }
    }
}
