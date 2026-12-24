package com.edzet.remote

import android.os.ParcelFileDescriptor
import java.util.Base64
import org.json.JSONObject

internal val Document.paged get() = kind != "browser" && kind != "presentation" && kind != "spreadsheet" && kind != "canvas"

// PdfRenderer needs random access. A memory file avoids even temporary
// filesystem writes. Older Android versions use a read-only proxy descriptor.
private val pdfHandler by lazy {
    android.os.Handler(android.os.HandlerThread("Edzet PDF").apply { start() }.looper)
}

internal fun memoryPdf(context: android.content.Context, bytes: ByteArray): ParcelFileDescriptor {
    require(bytes.size >= 5 && bytes.copyOfRange(0, 5).decodeToString() == "%PDF-")
    if (android.os.Build.VERSION.SDK_INT >= 30) {
        val fd = android.system.Os.memfd_create("Edzet", 0)
        try {
            var pos = 0
            while (pos < bytes.size) {
                val written = android.system.Os.write(fd, bytes, pos, bytes.size - pos)
                check(written > 0)
                pos += written
            }
            android.system.Os.lseek(fd, 0, android.system.OsConstants.SEEK_SET)
            return ParcelFileDescriptor.dup(fd)
        } finally { android.system.Os.close(fd) }
    }
    return context.getSystemService(android.os.storage.StorageManager::class.java).openProxyFileDescriptor(
        ParcelFileDescriptor.MODE_READ_ONLY, object : android.os.ProxyFileDescriptorCallback() {
            override fun onRelease() = Unit
            override fun onGetSize() = bytes.size.toLong()
            override fun onRead(offset: Long, size: Int, data: ByteArray): Int {
                if (offset !in 0L until bytes.size.toLong()) return 0
                val count = minOf(size, bytes.size - offset.toInt())
                bytes.copyInto(data, 0, offset.toInt(), offset.toInt() + count)
                return count
            }
        }, pdfHandler)
}

internal class PageDownload(
    private val context: android.content.Context, private val project: String, private val document: String,
) : AutoCloseable {
    var offset = 0
        private set
    var version = 0
        private set
    var totalSize = 0
        private set
    private var buffer: ByteArray? = null

    fun append(reply: JSONObject, binary: ByteArray? = null): ParcelFileDescriptor? {
        require(reply.getString("format") == "pdf" && reply.getString("projectId") == project &&
            reply.getString("documentId") == document && reply.getLong("offset") == offset.toLong())
        val total = reply.getLong("size")
        val revision = reply.getLong("version")
        require(total in 1..(32L shl 20) && revision in 1..Int.MAX_VALUE.toLong())
        val bytes = binary ?: Base64.getDecoder().decode(reply.getString("data"))
        val maxChunk = if (binary != null) 850L shl 10 else 512L shl 10
        require(bytes.size.toLong() == minOf(maxChunk, total - offset))
        if (offset == 0) {
            require(bytes.take(5).toByteArray().decodeToString() == "%PDF-")
            totalSize = total.toInt()
            version = revision.toInt()
            buffer = ByteArray(totalSize)
        }
        require(total == totalSize.toLong() && revision == version.toLong())
        val data = checkNotNull(buffer)
        bytes.copyInto(data, offset)
        offset += bytes.size
        if (offset < totalSize) return null
        buffer = null
        return memoryPdf(context, data)
    }

    override fun close() { buffer = null }
}
