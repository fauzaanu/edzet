package com.edzet.remote

import android.os.ParcelFileDescriptor
import java.io.File
import java.util.Base64
import org.json.JSONObject

internal val Document.paged get() = kind != "browser" && kind != "presentation" && kind != "spreadsheet"

// Unlink before writing a single byte. Only the descriptor handed to
// PdfRenderer can outlive the download, including on process death.
internal class PageDownload(
    private val cache: File, private val project: String, private val document: String,
) : AutoCloseable {
    var offset = 0
        private set
    var version = 0
        private set
    private var size = 0
    private var output: ParcelFileDescriptor.AutoCloseOutputStream? = null
    private var input: ParcelFileDescriptor? = null

    fun append(reply: JSONObject): ParcelFileDescriptor? {
        require(reply.getString("format") == "pdf" && reply.getString("projectId") == project &&
            reply.getString("documentId") == document && reply.getLong("offset") == offset.toLong())
        val total = reply.getLong("size")
        val revision = reply.getLong("version")
        require(total in 1..(32L shl 20) && revision in 1..Int.MAX_VALUE.toLong())
        val bytes = Base64.getDecoder().decode(reply.getString("data"))
        require(bytes.size.toLong() == minOf(512L shl 10, total - offset))
        if (offset == 0) {
            require(bytes.take(5).toByteArray().decodeToString() == "%PDF-")
            size = total.toInt()
            version = revision.toInt()
            val file = File.createTempFile("edzet-", ".pdf", cache)
            try {
                input = ParcelFileDescriptor.open(file, ParcelFileDescriptor.MODE_READ_ONLY)
                output = ParcelFileDescriptor.AutoCloseOutputStream(
                    ParcelFileDescriptor.open(file, ParcelFileDescriptor.MODE_WRITE_ONLY))
            } finally {
                check(file.delete())
            }
        }
        require(total == size.toLong() && revision == version.toLong())
        output!!.write(bytes)
        offset += bytes.size
        if (offset < size) return null
        output!!.close()
        output = null
        return input.also { input = null }
    }

    override fun close() {
        runCatching { output?.close() }
        runCatching { input?.close() }
        input = null
        output = null
    }
}
