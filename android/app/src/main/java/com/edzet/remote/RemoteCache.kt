package com.edzet.remote

/**
 * Bounded in-memory LRU cache for decrypted remote previews, page PDFs, and
 * workbook slices. Strictly in-memory — never writes document content to disk,
 * and cleared on disconnect, project switch, or forget.
 */
internal class RemoteCache(private val maxBytes: Int = 32 shl 20) {
    data class Key(
        val projectId: String,
        val docId: String,
        val version: Int,
        val mode: String,
        val subKey: String = "",
    )

    sealed class Entry(val sizeBytes: Int) {
        class Bytes(val data: ByteArray) : Entry(data.size)
        class Json(val raw: String) : Entry(raw.length * 2)
        class PagesManifest(
            val pageCount: Int,
            val sizes: List<Pair<Int, Int>>,
            val version: Int,
        ) : Entry(64 + sizes.size * 16)
    }

    private val map = LinkedHashMap<Key, Entry>(32, 0.75f, true)
    private var usedBytes = 0

    @Synchronized
    fun get(key: Key): Entry? = map[key]

    @Synchronized
    fun getBytes(key: Key): ByteArray? = (map[key] as? Entry.Bytes)?.data

    @Synchronized
    fun getJson(key: Key): String? = (map[key] as? Entry.Json)?.raw

    @Synchronized
    fun getCanvas(projectId: String, docId: String, version: Int): String? =
        getJson(Key(projectId, docId, version, "canvas"))

    @Synchronized
    fun putCanvas(projectId: String, docId: String, version: Int, raw: String) {
        put(Key(projectId, docId, version, "canvas"), Entry.Json(raw))
    }

    @Synchronized
    fun getPagesManifest(key: Key): Entry.PagesManifest? = map[key] as? Entry.PagesManifest

    @Synchronized
    fun put(key: Key, entry: Entry) {
        if (entry.sizeBytes <= 0 || entry.sizeBytes > maxBytes / 2) return
        val previous = map.remove(key)
        if (previous != null) usedBytes -= previous.sizeBytes
        val iterator = map.entries.iterator()
        while (usedBytes + entry.sizeBytes > maxBytes && iterator.hasNext()) {
            val oldest = iterator.next()
            usedBytes -= oldest.value.sizeBytes
            iterator.remove()
        }
        if (usedBytes + entry.sizeBytes <= maxBytes) {
            map[key] = entry
            usedBytes += entry.sizeBytes
        }
    }

    @Synchronized
    fun invalidateDocument(projectId: String, docId: String) {
        val iterator = map.entries.iterator()
        while (iterator.hasNext()) {
            val entry = iterator.next()
            if (entry.key.projectId == projectId && entry.key.docId == docId) {
                usedBytes -= entry.value.sizeBytes
                iterator.remove()
            }
        }
    }

    @Synchronized
    fun invalidateProject(projectId: String) {
        val iterator = map.entries.iterator()
        while (iterator.hasNext()) {
            val entry = iterator.next()
            if (entry.key.projectId == projectId) {
                usedBytes -= entry.value.sizeBytes
                iterator.remove()
            }
        }
    }

    @Synchronized
    fun clear() {
        map.clear()
        usedBytes = 0
    }

    @Synchronized
    fun sizeBytes(): Int = usedBytes

    @Synchronized
    fun entryCount(): Int = map.size
}
