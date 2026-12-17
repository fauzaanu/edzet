package com.edzet.remote

import android.os.Handler
import java.util.Base64
import java.util.concurrent.Executor
import org.json.JSONObject
import org.json.JSONTokener

private const val WORKBOOK_CHUNK = 512 * 1024
private const val MAX_WORKBOOK = 8 * 1024 * 1024

// Keep the bytes in memory only. The encrypted channel authenticates each
// frame. A new preview always starts with an empty accumulator.
internal class WorkbookDownload(private val project: String, private val document: String) {
    var offset = 0
        private set
    var version = 0
        private set
    private var buffer: ByteArray? = null
    private var finished = false

    fun append(reply: JSONObject): JSONObject? {
        check(!finished)
        try {
            require(reply.get("ok") == true)
            if (offset == 0 && reply.get("format") == "sheets") return checkedWorkbook(reply)
            require(reply.get("format") == "workbook" && reply.get("projectId") == project &&
                reply.get("documentId") == document && reply.get("offset") == offset)
            // Avoid JSONObject.getInt's coercion of fractional or overflowing numbers.
            val size = reply.get("size") as Int
            val revision = reply.get("version") as Int
            require(size in (1 shl 20)..MAX_WORKBOOK && revision > 0)
            if (offset == 0) version = revision
            require(revision == version && (offset == 0 || size == buffer?.size))
            val count = minOf(WORKBOOK_CHUNK, size - offset)
            val data = reply.get("data") as String
            require(data.length == (count + 2) / 3 * 4)
            val bytes = Base64.getDecoder().decode(data)
            require(bytes.size == count)
            val target = buffer ?: ByteArray(size)
            bytes.copyInto(target, offset)
            offset += count
            if (offset < size) {
                buffer = target
                return null
            }
            buffer = null
            val input = JSONTokener(target.decodeToString(throwOnInvalidSequence = true))
            val result = input.nextValue() as JSONObject
            require(input.nextClean() == '\u0000')
            require(result.get("ok") == true && result.get("format") == "sheets" &&
                result.get("version") == version)
            return checkedWorkbook(result)
        } catch (error: Exception) {
            buffer = null
            throw error
        } finally {
            finished = buffer == null
        }
    }
}

// Validate all tabs here, including cells only reached by scrolling later.
private fun checkedWorkbook(reply: JSONObject): JSONObject {
    val sheets = reply.getJSONArray("sheets")
    val styles = reply.getJSONArray("styles")
    require(sheets.length() in 1..200 && styles.length() <= 100_000)
    var remaining = 100_000
    for (i in 0 until sheets.length()) {
        val sheet = sheets.getJSONObject(i)
        require(sheet.get("name") is String)
        val cells = sheet.getJSONArray("cells")
        remaining -= cells.length()
        require(remaining >= 0)
        for (j in 0 until cells.length()) {
            val cell = cells.getJSONArray(j)
            require(cell.length() == 4 && cell.get(0) as Int in 0 until 1048576 &&
                cell.get(1) as Int in 0 until 16384 && cell.get(2) is String)
            styles.getJSONObject(cell.get(3) as Int)
        }
    }
    return reply
}

// Keep parsing off the UI thread. Each callback checks both the selected
// preview and the connection before continuing or publishing a result.
internal fun downloadWorkbook(
    link: Remote, project: Project, doc: Document, main: Handler, worker: Executor,
    active: () -> Boolean, done: (JSONObject) -> Unit,
) {
    val transfer = WorkbookDownload(project.id, doc.id)
    fun request() {
        if (!active()) return
        if (link.busy) return done(JSONObject())
        link.send(if (transfer.offset == 0) "workbook" else "chunk", project, doc,
            transfer.offset, transfer.version) { reply ->
            if (!active()) return@send
            if (!reply.optBoolean("ok")) return@send done(reply)
            worker.execute {
                val result = try { transfer.append(reply) } catch (_: Exception) { JSONObject() }
                main.post {
                    if (!active()) return@post
                    if (result != null) done(result)
                    else main.postDelayed({ request() }, if (link.relay) 100L else 0L)
                }
            }
        }
    }
    request()
}
