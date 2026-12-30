package com.edzet.remote

import android.graphics.Bitmap
import android.util.Base64
import android.util.LruCache
import java.nio.ByteBuffer
import org.json.JSONObject

internal data class SidebarFile(
    val active: Boolean, val updatedAt: String, val save: String, val startedAt: Long?, val checks: Int?, val icons: List<String>,
)

private val faviconCache = LruCache<String, Bitmap>(64)

internal fun Project.sidebar(reply: JSONObject): Map<String, SidebarFile> {
    if (!reply.optBoolean("ok") || reply.optString("projectId") != id) return emptyMap()
    val rows = reply.optJSONArray("rows") ?: return emptyMap()
    val known = files.associateBy { it.id }
    return buildMap {
        for (i in 0 until rows.length()) {
            val row = rows.optJSONObject(i) ?: continue
            val file = known[row.optString("id")] ?: continue
            val version = row.optInt("version", -1)
            if (version < file.version) continue
            val save = when (row.optString("save")) {
                "failed" -> "Not saved"
                "dirty" -> "Unsaved"
                "saving" -> "Saving…"
                "conflict" -> "Conflict"
                else -> ""
            }
            val icons = row.optJSONArray("icons")
            val images = if (icons != null && file.fileType == ProjectFileType.WEB)
                (0 until minOf(3, icons.length())).map { icons.optString(it) }.filter { it.length == 1368 }
            else emptyList()
            put(file.id, SidebarFile(row.optBoolean("active"), row.optString("updatedAt"), save,
                row.optLong("working").takeIf { it > 0 },
                row.optInt("checks", -1).takeIf { version == file.version && it in 0..1_000_000 }, images))
        }
    }
}

internal fun sidebarIcon(value: String): Bitmap? {
    if (value.length != 1368) return null
    faviconCache.get(value)?.takeIf { !it.isRecycled }?.let { return it }
    val bytes = try { Base64.decode(value, Base64.NO_WRAP) } catch (_: IllegalArgumentException) { return null }
    if (bytes.size != 1024) return null
    // The wire format is RGBA. Move each pixel's trailing alpha byte to the front for Android ARGB.
    val rgba = ByteBuffer.wrap(bytes)
    val pixels = IntArray(256) { rgba.int.rotateRight(8) }
    val bitmap = Bitmap.createBitmap(pixels, 16, 16, Bitmap.Config.ARGB_8888)
    faviconCache.put(value, bitmap)
    return bitmap
}
