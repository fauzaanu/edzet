package com.edzet.remote

import android.content.ContentResolver
import android.net.Uri
import android.provider.OpenableColumns
import org.json.JSONArray
import org.json.JSONObject

internal const val MAX_FILES_BYTES = 8 * 1024 * 1024
internal class DraftFile(val name: String, val bytes: ByteArray)

internal class ComposerDraft {
    val files = mutableListOf<DraftFile>()
    var options: JSONObject? = null
    var reading = false
    var problem = ""
    var changed: (() -> Unit)? = null
}

internal fun readDraftFiles(resolver: ContentResolver, uris: List<Uri>, remaining: Int): List<DraftFile> {
    var budget = remaining
    return uris.map { uri ->
        require(uri.scheme == ContentResolver.SCHEME_CONTENT)
        val name = resolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use {
            require(it.moveToFirst())
            it.getString(it.getColumnIndexOrThrow(OpenableColumns.DISPLAY_NAME))
        } ?: error("Missing filename")
        require(name.isNotBlank() && name.encodeToByteArray().size <= 200 &&
            name.none { it in "/\\:" || it.isISOControl() || it.category == CharCategory.FORMAT })
        val bytes = java.io.ByteArrayOutputStream()
        requireNotNull(resolver.openInputStream(uri)).use { input ->
            val block = ByteArray(32768)
            while (true) {
                val count = input.read(block)
                if (count < 0) break
                require(count > 0 && count <= budget)
                budget -= count
                bytes.write(block, 0, count)
            }
        }
        require(bytes.size() > 0)
        DraftFile(name, bytes.toByteArray())
    }
}

internal fun List<DraftFile>.manifest() = JSONArray().also { list ->
    for (file in this) list.put(JSONObject().put("name", file.name).put("size", file.bytes.size))
}.toString()
