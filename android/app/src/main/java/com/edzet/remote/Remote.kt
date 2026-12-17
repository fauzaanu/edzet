package com.edzet.remote

import android.os.Handler
import android.os.Looper
import java.util.concurrent.TimeUnit
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import okio.ByteString
import okio.ByteString.Companion.toByteString
import org.json.JSONObject

internal data class Document(
    val id: String, val title: String, val kind: String,
    val folder: String = "", val updatedAt: String = "",
    val metric: String = "", val language: String = "", val chats: Int = 0, val design: Boolean = false,
    val version: Int = 0, val folderId: String = "",
)
internal data class Project(val id: String, val name: String, val files: List<Document>, val chats: Int = 0,
    val folders: Map<String, String> = emptyMap(), val folderVersions: Map<String, Int> = emptyMap(),
    val activeId: String = "",
) {
    val chatCount get() = chats
}

internal fun JSONObject.project(): Project {
    val files = getJSONArray("files")
    val folders = optJSONArray("folders")
    val names = linkedMapOf<String, String>()
    val versions = mutableMapOf<String, Int>()
    if (folders != null) for (i in 0 until folders.length()) {
        val folder = folders.getJSONObject(i)
        val id = folder.getString("id")
        names[id] = folder.getString("name")
        versions[id] = folder.getInt("version")
    }
    return Project(getString("projectId"), getString("projectName"), List(files.length()) {
        val file = files.getJSONObject(it)
        Document(file.getString("id"), file.getString("title"), file.getString("kind"),
            file.optString("folder"), file.optString("updatedAt"), file.optString("metric"),
            file.optString("language"), file.optInt("chats"), file.optBoolean("design"),
            file.optInt("version"), file.optString("folderId"))
    }, optInt("chats"), names, versions)
}

// Serialize requests and completion on the main thread. The OkHttp reader
// authenticates and decodes replies before handing them to the activity.
internal class Remote(invitation: Invitation, private val lost: () -> Unit) {
    companion object {
        private val client = OkHttpClient.Builder()
            .followRedirects(false)
            .retryOnConnectionFailure(false)
            .minWebSocketMessageToCompress(Long.MAX_VALUE)
            .pingInterval(20, TimeUnit.SECONDS)
            .build()
    }

    // A LAN connection must go straight to the scanned IP, even when the
    // device has an HTTP proxy. All messages still use the encrypted channel.
    val relay = invitation.endpoint.startsWith("wss://")
    private val transport = if (!relay)
        client.newBuilder().proxy(java.net.Proxy.NO_PROXY).build() else client

    private val main = Handler(Looper.getMainLooper())
    private val channel = Channel(invitation.key)
    private val request = Request.Builder().url(invitation.endpoint).header("X-Edzet-Room", channel.room).build()
    private var socket: WebSocket? = null
    private var pending: ((JSONObject) -> Unit)? = null
    val busy get() = pending != null
    private val timeout = Runnable { fail() }

    // Only one command may be on the wire. Defer UI work until the current
    // reply (including any continuation it starts) has been handled.
    private val waiting = ArrayDeque<() -> Unit>()

    fun whenIdle(work: () -> Unit) {
        if (socket == null) return
        if (busy) waiting.addLast(work) else work()
    }

    fun start(onList: (JSONObject) -> Unit) {
        pending = onList
        main.postDelayed(timeout, 20_000)
        socket = transport.newWebSocket(request, object : WebSocketListener() {
            private var first = true

            override fun onOpen(webSocket: WebSocket, response: Response) {
                if (!webSocket.send(channel.challenge.toByteString())) main.post { fail() }
            }

            override fun onMessage(webSocket: WebSocket, bytes: ByteString) {
                try {
                    require(bytes.size <= MAX_MESSAGE + 16)
                    if (first) {
                        first = false
                        channel.handshake(bytes.toByteArray())
                        check(webSocket.send(channel.seal("""{"op":"list"}""".toByteArray()).toByteString()))
                    } else {
                        val reply = JSONObject(channel.open(bytes.toByteArray()).decodeToString())
                        main.post { receive(reply) }
                    }
                } catch (_: Exception) {
                    main.post { fail() }
                }
            }

            override fun onMessage(webSocket: WebSocket, text: String) { main.post { fail() } }
            override fun onClosing(webSocket: WebSocket, code: Int, reason: String) { main.post { fail() } }
            override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) { main.post { fail() } }
        })
    }

    fun send(op: String, project: Project, file: Document?, offset: Int = 0, version: Int = 0, fields: Map<String, String> = emptyMap(), done: (JSONObject) -> Unit) {
        if (socket == null) return
        if (busy) {
            val snapshot = fields.toMap()
            return whenIdle { send(op, project, file, offset, version, snapshot, done) }
        }
        val message = JSONObject().put("op", op)
        if (op != "list") {
            message.put("projectId", project.id)
            for ((key, value) in fields) {
                if (op == "chatUpload" && key == "offset") message.put(key, value.toInt())
                else message.put(key, value)
            }
        }
        if (file != null) message.put("projectId", project.id).put("documentId", file.id)
        if (op == "chunk") message.put("offset", offset)
        if (version != 0) message.put("version", version)
        pending = done
        main.postDelayed(timeout, if (op == "pages" || op == "design" || op == "chatSettings") 50_000 else 20_000)
        if (socket?.send(channel.seal(message.toString().toByteArray()).toByteString()) != true) fail()
    }

    private fun receive(reply: JSONObject) {
        main.removeCallbacks(timeout)
        val done = pending ?: return fail()
        pending = null
        try {
            done(reply)
            while (!busy && waiting.isNotEmpty()) waiting.removeFirst().invoke()
        } catch (_: org.json.JSONException) {
            fail()
        }
    }

    private fun fail() {
        if (socket == null) return
        close()
        lost()
    }

    fun close() {
        main.removeCallbacks(timeout)
        pending = null
        waiting.clear()
        socket?.cancel()
        socket = null
    }
}
