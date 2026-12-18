package com.edzet.remote

import android.os.ParcelFileDescriptor
import java.io.File
import java.util.Base64
import org.json.JSONObject

internal val Document.paged get() = kind != "browser" && kind != "presentation" && kind != "spreadsheet" && kind != "canvas"

internal fun createUnlinkedPdfFd(cache: File, bytes: ByteArray): ParcelFileDescriptor {
    require(bytes.size >= 5 && bytes.copyOfRange(0, 5).decodeToString() == "%PDF-")
    val file = File.createTempFile("edzet-p-", ".pdf", cache)
    var input: ParcelFileDescriptor? = null
    var output: ParcelFileDescriptor.AutoCloseOutputStream? = null
    try {
        input = ParcelFileDescriptor.open(file, ParcelFileDescriptor.MODE_READ_ONLY)
        output = ParcelFileDescriptor.AutoCloseOutputStream(
            ParcelFileDescriptor.open(file, ParcelFileDescriptor.MODE_WRITE_ONLY)
        )
    } catch (e: Exception) {
        runCatching { output?.close() }
        runCatching { input?.close() }
        throw e
    } finally {
        check(file.delete())
    }
    try {
        output.write(bytes)
        output.close()
        return input
    } catch (e: Exception) {
        runCatching { output.close() }
        runCatching { input.close() }
        throw e
    }
}

// Unlink before writing a single byte. Only the descriptor handed to
// PdfRenderer can outlive the download, including on process death.
internal class PageDownload(
    private val cache: File, private val project: String, private val document: String,
) : AutoCloseable {
    var offset = 0
        private set
    var version = 0
        private set
    var totalSize = 0
        private set
    private var output: ParcelFileDescriptor.AutoCloseOutputStream? = null
    private var input: ParcelFileDescriptor? = null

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
            val file = File.createTempFile("edzet-", ".pdf", cache)
            try {
                input = ParcelFileDescriptor.open(file, ParcelFileDescriptor.MODE_READ_ONLY)
                output = ParcelFileDescriptor.AutoCloseOutputStream(
                    ParcelFileDescriptor.open(file, ParcelFileDescriptor.MODE_WRITE_ONLY))
            } finally {
                check(file.delete())
            }
        }
        require(total == totalSize.toLong() && revision == version.toLong())
        output!!.write(bytes)
        offset += bytes.size
        if (offset < totalSize) return null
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
