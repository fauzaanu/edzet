package com.edzet.remote

import android.os.Handler
import java.util.Base64
import java.util.concurrent.Executor
import org.json.JSONArray
import org.json.JSONObject
import org.json.JSONTokener

private const val WORKBOOK_CHUNK = 512 * 1024
private const val MAX_WORKBOOK = 8 * 1024 * 1024

internal data class SliceCell(
    val row: Int,
    val col: Int,
    val text: String,
    val styleIndex: Int,
)

internal class SheetSliceData(
    val index: Int,
    val name: String,
    val rtl: Boolean,
    var totalRows: Int,
    var loadedRows: Int = 0,
    var hasMore: Boolean = false,
    var loaded: Boolean = false,
    val cells: MutableMap<Int, MutableMap<Int, SliceCell>> = mutableMapOf(),
    val usedCols: MutableSet<Int> = mutableSetOf(),
    val widths: MutableMap<Int, Int> = mutableMapOf(),
    val heights: MutableMap<Int, Int> = mutableMapOf(),
)

/**
 * Pure in-memory state for progressive wb_v2 workbook slices.
 * Tracks sheet manifests, merges row slices incrementally, and caches loaded sheets.
 */
internal class WorkbookSliceState(
    val version: Int,
    val activeIndex: Int,
    val sheets: List<SheetSliceData>,
) {
    fun sheet(index: Int): SheetSliceData = sheets[index.coerceIn(sheets.indices)]

    fun isLoaded(index: Int): Boolean = index in sheets.indices && sheets[index].loaded

    fun nextRowStart(index: Int): Int = if (index in sheets.indices) sheets[index].loadedRows else 0

    fun mergeSlice(
        sheetIndex: Int,
        rowStart: Int,
        rowCount: Int,
        totalRows: Int,
        hasMore: Boolean,
        incomingCells: List<SliceCell>,
        styleOffset: Int = 0,
        incomingWidths: Map<Int, Int> = emptyMap(),
        incomingHeights: Map<Int, Int> = emptyMap(),
    ): SheetSliceData {
        require(sheetIndex in sheets.indices) { "Sheet index out of range: $sheetIndex" }
        val target = sheets[sheetIndex]
        for (cell in incomingCells) {
            val mapped = if (styleOffset == 0) cell else cell.copy(styleIndex = cell.styleIndex + styleOffset)
            target.cells.getOrPut(mapped.row) { mutableMapOf() }[mapped.col] = mapped
            target.usedCols.add(mapped.col)
        }
        target.widths.putAll(incomingWidths)
        target.heights.putAll(incomingHeights)
        val endRow = rowStart + rowCount
        if (endRow > target.loadedRows) target.loadedRows = endRow
        if (totalRows > target.totalRows) target.totalRows = totalRows
        target.hasMore = hasMore
        target.loaded = true
        return target
    }
}

internal class WorkbookSliceBundle(
    val state: WorkbookSliceState,
    val styles: JSONArray,
    val truncated: Boolean,
) {
    fun appendSliceReply(reply: JSONObject): Int {
        val sheetIndex = when {
            reply.has("sheetIndex") -> reply.optInt("sheetIndex", state.activeIndex)
            reply.opt("sheet") is Number -> reply.optInt("sheet", state.activeIndex)
            else -> state.activeIndex
        }.coerceIn(state.sheets.indices)
        val newStyles = reply.optJSONArray("styles")
        val styleOffset: Int
        if (newStyles != null && newStyles.length() > 0 && reply.optBoolean("localStyles", false)) {
            styleOffset = styles.length()
            for (i in 0 until newStyles.length()) styles.put(newStyles.getJSONObject(i))
        } else if (newStyles != null && newStyles.length() > styles.length()) {
            styleOffset = 0
            for (i in styles.length() until newStyles.length()) styles.put(newStyles.getJSONObject(i))
        } else {
            styleOffset = 0
        }
        val sliceSheetObj = reply.optJSONObject("sheet")
        val metaSheetObj = reply.optJSONArray("sheets")?.optJSONObject(sheetIndex)
        val cellsArr = sliceSheetObj?.optJSONArray("cells")
            ?: reply.optJSONArray("cells")
            ?: metaSheetObj?.optJSONArray("cells")
            ?: JSONArray()
        val parsedCells = parseSliceCells(cellsArr)
        val widths = parseIntMap(sliceSheetObj?.optJSONObject("widths") ?: reply.optJSONObject("widths") ?: metaSheetObj?.optJSONObject("widths"))
        val heights = parseIntMap(sliceSheetObj?.optJSONObject("heights") ?: reply.optJSONObject("heights") ?: metaSheetObj?.optJSONObject("heights"))
        val rowStart = reply.optInt("rowStart", 0)
        val rowCount = reply.optInt("rowCount", 150)
        val totalRows = reply.optInt("totalRows",
            metaSheetObj?.optInt("rows", metaSheetObj.optInt("rowCount", rowStart + rowCount)) ?: (rowStart + rowCount))
        val hasMore = if (reply.has("hasMore")) reply.optBoolean("hasMore") else (rowStart + rowCount < totalRows)
        state.mergeSlice(sheetIndex, rowStart, rowCount, totalRows, hasMore, parsedCells, styleOffset, widths, heights)
        return sheetIndex
    }
}

internal fun parseWorkbookSliceBundle(reply: JSONObject): WorkbookSliceBundle {
    val sheetsArr = reply.getJSONArray("sheets")
    require(sheetsArr.length() in 1..200)
    val styles = reply.optJSONArray("styles") ?: JSONArray()
    val version = reply.optInt("version", 0)
    val active = (if (reply.has("activeSheet")) reply.optInt("activeSheet", 0) else reply.optInt("active", 0))
        .coerceIn(0, sheetsArr.length() - 1)
    val sheetList = List(sheetsArr.length()) { i ->
        val obj = sheetsArr.getJSONObject(i)
        SheetSliceData(
            index = i,
            name = obj.optString("name", "Sheet ${i + 1}"),
            rtl = obj.optBoolean("rtl"),
            totalRows = obj.optInt("rows", obj.optInt("rowCount", obj.optInt("totalRows", 0))),
        )
    }
    val state = WorkbookSliceState(version, active, sheetList)
    val bundle = WorkbookSliceBundle(state, styles, reply.optBoolean("truncated"))
    bundle.appendSliceReply(reply)
    return bundle
}

private fun parseSliceCells(cells: JSONArray): List<SliceCell> {
    val out = ArrayList<SliceCell>(cells.length())
    for (i in 0 until cells.length()) {
        val cell = cells.getJSONArray(i)
        if (cell.length() >= 4) {
            val r = cell.getInt(0)
            val c = cell.getInt(1)
            if (r in 0 until 1048576 && c in 0 until 16384) {
                out.add(SliceCell(r, c, cell.getString(2), cell.getInt(3)))
            }
        }
    }
    return out
}

private fun parseIntMap(obj: JSONObject?): Map<Int, Int> {
    if (obj == null) return emptyMap()
    val out = HashMap<Int, Int>(obj.length())
    val keys = obj.keys()
    while (keys.hasNext()) {
        val k = keys.next()
        val idx = k.toIntOrNull() ?: continue
        out[idx] = obj.optInt(k, -1).takeIf { it > 0 } ?: continue
    }
    return out
}

// Keep the bytes in memory only. The encrypted channel authenticates each
// frame. A new preview always starts with an empty accumulator.
internal class WorkbookDownload(private val project: String, private val document: String) {
    var offset = 0
        private set
    var version = 0
        private set
    var totalSize = 0
        private set
    private var buffer: ByteArray? = null
    private var finished = false

    fun append(reply: JSONObject, binary: ByteArray? = null): JSONObject? {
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
            if (offset == 0) {
                version = revision
                totalSize = size
            }
            require(revision == version && (offset == 0 || size == buffer?.size))
            val maxChunk = if (binary != null) 850 * 1024 else WORKBOOK_CHUNK
            val count = minOf(maxChunk, size - offset)
            val bytes = if (binary != null) {
                require(binary.size == count)
                binary
            } else {
                val data = reply.get("data") as String
                require(data.length == (count + 2) / 3 * 4)
                Base64.getDecoder().decode(data).also { require(it.size == count) }
            }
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
    active: () -> Boolean, progress: (String) -> Unit = {}, done: (JSONObject) -> Unit,
) {
    val transfer = WorkbookDownload(project.id, doc.id)
    fun request() {
        if (!active()) return
        if (link.busy) return done(JSONObject())
        val fields = mutableMapOf<String, Any>()
        val op = if (transfer.offset == 0) "workbook" else "chunk"
        if (op == "chunk") {
            fields["offset"] = transfer.offset
            fields["version"] = transfer.version
        }
        link.sendRich(op, project, doc, fields = fields) { reply ->
            if (!active()) return@sendRich
            if (!reply.json.optBoolean("ok")) return@sendRich done(reply.json)
            worker.execute {
                val result = try { transfer.append(reply.json, reply.binary) } catch (_: Exception) { JSONObject() }
                main.post {
                    if (!active()) return@post
                    if (result != null) done(result)
                    else {
                        if (transfer.totalSize > 0) {
                            val mbDone = transfer.offset / (1024f * 1024f)
                            val mbTotal = transfer.totalSize / (1024f * 1024f)
                            progress(String.format("Downloading %.1f / %.1f MiB", mbDone, mbTotal))
                        }
                        request()
                    }
                }
            }
        }
    }
    request()
}
