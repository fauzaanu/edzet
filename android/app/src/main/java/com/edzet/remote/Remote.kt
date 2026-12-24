package com.edzet.remote

import android.os.Handler
import android.os.Looper
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import okio.ByteString
import okio.ByteString.Companion.toByteString
import org.json.JSONArray
import org.json.JSONObject

internal data class Document(
    val id: String, val title: String, val kind: String,
    val folder: String = "", val updatedAt: String = "",
    val metric: String = "", val language: String = "", val chats: Int = 0, val design: Boolean = false,
    val version: Int = 0, val folderId: String = "",
)
internal data class Project(val id: String, val name: String, val files: List<Document>, val chats: Int = 0,
    val folders: Map<String, String> = emptyMap(), val folderVersions: Map<String, Int> = emptyMap(),
    val activeId: String = "", val noProject: Boolean = false,
) {
    val chatCount get() = chats
}

internal data class DesktopProject(
    val id: String,
    val name: String,
    val documents: Int = 0,
    val active: Boolean = false,
)

internal data class Reply(val json: JSONObject, val binary: ByteArray? = null)

internal val CLIENT_CAPS = listOf("gzip", "bin", "mux", "pages_v2", "wb_v2", "chat_delta", "browser_v2", "projects", "canvas_v1", "push", "parity_v1")

internal enum class TransportKind(val label: String) {
    LOCAL_WIFI("Local Wi-Fi"),
    CLOUDFLARE_QUICK("Cloudflare Quick Tunnel"),
    SECURE_TUNNEL("Cloudflare / Secure Tunnel");

    companion object {
        fun hostFromOrigin(origin: String): String {
            val trimmed = origin.trim()
            val afterScheme = trimmed.substringAfter("://", "")
            if (afterScheme.isEmpty()) return ""
            val authority = afterScheme.substringBefore('/').substringBefore('?').substringBefore('#')
            val hostPort = authority.substringAfterLast('@')
            return if (hostPort.startsWith("[")) {
                hostPort.substringAfter('[').substringBefore(']')
            } else {
                hostPort.substringBefore(':')
            }.trim().lowercase()
        }

        fun fromOrigin(origin: String): TransportKind {
            val trimmed = origin.trim().lowercase()
            if (trimmed.startsWith("ws://") || trimmed.startsWith("http://")) return LOCAL_WIFI
            val host = hostFromOrigin(trimmed)
            if (host == "trycloudflare.com" || host.endsWith(".trycloudflare.com")) return CLOUDFLARE_QUICK
            return if (trimmed.startsWith("wss://") || trimmed.startsWith("https://")) SECURE_TUNNEL else LOCAL_WIFI
        }
    }
}

internal fun JSONObject.project(): Project {
    val noProject = optBoolean("noProject", false)
    val files = optJSONArray("files")
    val folders = optJSONArray("folders")
    val names = linkedMapOf<String, String>()
    val versions = mutableMapOf<String, Int>()
    if (folders != null) for (i in 0 until folders.length()) {
        val folder = folders.getJSONObject(i)
        val id = folder.getString("id")
        names[id] = folder.getString("name")
        versions[id] = folder.getInt("version")
    }
    val fileList = if (files != null) List(files.length()) {
        val file = files.getJSONObject(it)
        Document(file.getString("id"), file.getString("title"), file.getString("kind"),
            file.optString("folder"), file.optString("updatedAt"), file.optString("metric"),
            file.optString("language"), file.optInt("chats"), file.optBoolean("design"),
            file.optInt("version"), file.optString("folderId"))
    } else emptyList()
    return Project(
        id = optString("projectId"),
        name = optString("projectName"),
        files = fileList,
        chats = optInt("chats"),
        folders = names,
        folderVersions = versions,
        activeId = optString("activeId"),
        noProject = noProject,
    )
}

internal fun JSONObject.desktopProjects(): List<DesktopProject> {
    val arr = optJSONArray("projects") ?: return emptyList()
    return List(arr.length()) { i ->
        val item = arr.getJSONObject(i)
        DesktopProject(
            id = item.getString("id"),
            name = item.optString("name"),
            documents = item.optInt("documents"),
            active = item.optBoolean("active"),
        )
    }
}

internal val PROJECT_AGNOSTIC_OPS = setOf("list", "projects", "switchProject", "usage")

internal fun buildRemoteRequestFields(
    op: String,
    project: Project,
    file: Document?,
    fields: Map<String, Any>,
): Map<String, Any> {
    val out = linkedMapOf<String, Any>("op" to op)
    if (op !in PROJECT_AGNOSTIC_OPS) {
        out["projectId"] = project.id
    }
    for ((key, value) in fields) {
        out[key] = value
    }
    if (file != null) {
        out["projectId"] = project.id
        out["documentId"] = file.id
    }
    return out
}

internal fun buildRemoteRequestJson(
    op: String,
    project: Project,
    file: Document?,
    fields: Map<String, Any>,
): JSONObject {
    val message = JSONObject()
    for ((key, value) in buildRemoteRequestFields(op, project, file, fields)) {
        message.put(key, value)
    }
    return message
}

/**
 * Timestamp-based token-bucket pacer for relay frames (8 MiB/s bytes, 64 fps).
 * Returns 0ms under normal internet RTTs and only throttles sustained bursts.
 */
internal class RelayPacer(
    private val bytesPerSec: Double = 8.0 * 1024.0 * 1024.0,
    private val maxByteBurst: Double = 1024.0 * 1024.0,
    private val framesPerSec: Double = 64.0,
    private val maxFrameBurst: Double = 8.0,
    private val clockNanos: () -> Long = System::nanoTime,
) {
    private var byteTokens = maxByteBurst
    private var frameTokens = maxFrameBurst
    private var lastNanos = clockNanos()

    fun delayMsFor(bytes: Int): Long {
        val now = clockNanos()
        val elapsedSec = ((now - lastNanos).coerceAtLeast(0L)) / 1_000_000_000.0
        lastNanos = now
        byteTokens = minOf(maxByteBurst, byteTokens + elapsedSec * bytesPerSec)
        frameTokens = minOf(maxFrameBurst, frameTokens + elapsedSec * framesPerSec)

        val needBytes = bytes.coerceAtLeast(1).toDouble()
        val byteWaitSec = if (byteTokens >= needBytes) 0.0 else (needBytes - byteTokens) / bytesPerSec
        val frameWaitSec = if (frameTokens >= 1.0) 0.0 else (1.0 - frameTokens) / framesPerSec
        val waitSec = maxOf(byteWaitSec, frameWaitSec)

        byteTokens -= needBytes
        frameTokens -= 1.0
        return if (waitSec <= 0.0) 0L else kotlin.math.ceil(waitSec * 1000.0).toLong()
    }
}

// Serialize state transitions on the main thread, while JSON serialization,
// gzip, AES-GCM sealing, and decryption run off the main thread.
internal class Remote(invitation: Invitation, private val fastLan: Boolean = false, private val lost: () -> Unit) {
    companion object {
        private const val MAX_INFLIGHT = 8
        private val client = OkHttpClient.Builder()
            .followRedirects(false)
            .retryOnConnectionFailure(false)
            .minWebSocketMessageToCompress(Long.MAX_VALUE)
            .connectTimeout(4, TimeUnit.SECONDS)
            .readTimeout(12, TimeUnit.SECONDS)
            .writeTimeout(12, TimeUnit.SECONDS)
            .pingInterval(10, TimeUnit.SECONDS)
            .build()
    }

    private class PendingCall(
        val rid: Long,
        val done: (Reply) -> Unit,
        val timeout: Runnable,
    )

    // A LAN connection must go straight to the scanned IP, even when the
    // device has an HTTP proxy. All messages still use the encrypted channel.
    val transportKind = TransportKind.fromOrigin(invitation.endpoint)
    var relay = transportKind == TransportKind.SECURE_TUNNEL
        private set
    var listener: ((RemotePush) -> Unit)? = null
    private val pushes = PushDecoder()
    private val transport = if (!relay)
        client.newBuilder().apply {
            if (transportKind == TransportKind.LOCAL_WIFI) proxy(java.net.Proxy.NO_PROXY)
            if (fastLan) connectTimeout(850, TimeUnit.MILLISECONDS)
        }.build() else client

    private val main = Handler(Looper.getMainLooper())
    private val sendExecutor = Executors.newSingleThreadExecutor()
    @Volatile private var pacer = if (relay) RelayPacer() else null
    private val channel = Channel(invitation.key)
    private val request = Request.Builder().url(invitation.endpoint).header("X-Edzet-Room", channel.room).build()
    @Volatile private var socket: WebSocket? = null
    @Volatile private var closed = false

    private var legacyPending: ((Reply) -> Unit)? = null
    // A legacy reply has no rid. Keep its slot occupied until the late
    // response arrives so it can never acknowledge a different command.
    private val legacyDrainTimeout = Runnable { fail() }
    private var handshaking = true
    private val legacyTimeout = Runnable {
        if (handshaking) fail() else {
            val expired = legacyPending
            legacyPending = { main.removeCallbacks(legacyDrainTimeout) }
            main.postDelayed(legacyDrainTimeout, 20_000)
            expired?.invoke(timeoutReply())
        }
    }

    private var nextRid = 1L
    private val inflight = linkedMapOf<Long, PendingCall>()
    private val queuedRids = mutableSetOf<Long>()
    private val cancelledQueued = mutableSetOf<Long>()

    @Volatile
    var caps: Set<String> = emptySet()
        private set

    fun supports(cap: String): Boolean = cap in caps

    val busy get() = if (supports("mux")) inflight.size >= MAX_INFLIGHT else legacyPending != null

    // In non-mux mode, only one command may be on the wire. In mux mode,
    // defer only if the concurrency window is full.
    private val waiting = ArrayDeque<() -> Unit>()

    fun whenIdle(work: () -> Unit) {
        if (socket == null || closed) return
        if (busy) waiting.addLast(work) else work()
    }

    fun start(onList: (JSONObject) -> Unit) {
        var retriedLegacy = false
        lateinit var handleInitialList: (Reply) -> Unit
        handleInitialList = { reply ->
            val json = reply.json
            if (!json.optBoolean("ok") && json.optString("error") == "invalid" && !retriedLegacy) {
                // Legacy v1 desktop with DisallowUnknownFields rejected "caps" on list.
                retriedLegacy = true
                legacyPending = handleInitialList
                main.postDelayed(legacyTimeout, 20_000)
                enqueueFrame(JSONObject().put("op", "list"), null, allowGzip = false)
            } else {
                val advertised = json.optJSONArray("caps")
                if (advertised != null) {
                    val set = linkedSetOf<String>()
                    for (i in 0 until advertised.length()) {
                        val cap = advertised.optString(i)
                        if (cap.isNotEmpty()) set.add(cap)
                    }
                    caps = set
                }
                if (json.optString("mode").startsWith("cloudflare_")) {
                    relay = false
                    pacer = null
                }
                handshaking = false
                onList(json)
            }
        }
        legacyPending = handleInitialList
        main.postDelayed(legacyTimeout, if (fastLan) 1800 else 12000)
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
                        val listReq = JSONObject().put("op", "list").put("caps", JSONArray(CLIENT_CAPS))
                        enqueueFrame(listReq, null, allowGzip = false)
                    } else {
                        val plain = channel.open(bytes.toByteArray())
                        val envelope = decodeEnvelope(plain)
                        val json = JSONObject(envelope.json.decodeToString())
                        val reply = Reply(json, envelope.binary)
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

    fun send(
        op: String,
        project: Project,
        file: Document?,
        offset: Int = 0,
        version: Int = 0,
        fields: Map<String, String> = emptyMap(),
        done: (JSONObject) -> Unit,
    ): Long {
        val typed = mutableMapOf<String, Any>()
        if (op != "list") {
            for ((key, value) in fields) {
                if (op == "chatUpload" && key == "offset") typed[key] = value.toInt()
                else typed[key] = value
            }
        } else {
            for ((key, value) in fields) typed[key] = value
        }
        if (op == "chunk") typed["offset"] = offset
        if (version != 0) typed["version"] = version
        return sendRich(op, project, file, typed, null, null) { reply -> done(reply.json) }
    }

    fun sendRich(
        op: String,
        project: Project,
        file: Document? = null,
        fields: Map<String, Any> = emptyMap(),
        binary: ByteArray? = null,
        timeoutMs: Long? = null,
        done: (Reply) -> Unit,
    ): Long {
        if (socket == null || closed) return 0L
        val mux = supports("mux")
        if (!mux && busy) {
            val snapshot = fields.toMap()
            whenIdle { sendRich(op, project, file, snapshot, binary, timeoutMs, done) }
            return 0L
        }
        if (mux && busy) {
            val rid = nextRid++
            val snapshot = fields.toMap()
            queuedRids.add(rid)
            whenIdle {
                queuedRids.remove(rid)
                if (cancelledQueued.remove(rid)) return@whenIdle
                sendRichNow(rid, op, project, file, snapshot, binary, timeoutMs, done)
            }
            return rid
        }

        val rid = if (mux) nextRid++ else 0L
        return sendRichNow(rid, op, project, file, fields, binary, timeoutMs, done)
    }

    private fun sendRichNow(
        rid: Long,
        op: String,
        project: Project,
        file: Document?,
        fields: Map<String, Any>,
        binary: ByteArray?,
        timeoutMs: Long?,
        done: (Reply) -> Unit,
    ): Long {
        if (socket == null || closed) return 0L
        val mux = supports("mux")
        if (busy) {
            val snapshot = fields.toMap()
            if (rid > 0L) queuedRids.add(rid)
            whenIdle {
                if (rid > 0L) queuedRids.remove(rid)
                if (rid > 0L && cancelledQueued.remove(rid)) return@whenIdle
                sendRichNow(rid, op, project, file, snapshot, binary, timeoutMs, done)
            }
            return rid
        }

        val message = buildRemoteRequestJson(op, project, file, fields)

        val effectiveTimeout = timeoutMs ?: when (op) {
            "pages", "design", "pagesStart", "page", "chatSettings" -> 50_000L
            else -> 20_000L
        }

        if (mux && rid > 0L) {
            message.put("rid", rid)
            val timer = Runnable {
                expireRequest(inflight, rid, ::cancel) { it.done(timeoutReply()) }
            }
            inflight[rid] = PendingCall(rid, done, timer)
            main.postDelayed(timer, effectiveTimeout)
        } else {
            legacyPending = done
            main.postDelayed(legacyTimeout, effectiveTimeout)
        }

        enqueueFrame(message, binary, allowGzip = supports("gzip"))
        return rid
    }

    fun cancel(requestId: Long) {
        if (requestId <= 0L || closed) return
        val removed = inflight.remove(requestId)
        if (removed != null) {
            main.removeCallbacks(removed.timeout)
            if (supports("mux") && socket != null) {
                val msg = JSONObject().put("op", "cancel").put("rid", requestId)
                enqueueFrame(msg, null, allowGzip = false)
            }
        } else if (supports("mux") && requestId in queuedRids) {
            cancelledQueued.add(requestId)
        }
        drainWaiting()
    }

    private fun enqueueFrame(message: JSONObject, binary: ByteArray?, allowGzip: Boolean) {
        if (closed) return
        try {
            sendExecutor.execute {
                if (closed) return@execute
                val ws = socket ?: return@execute
                try {
                    val jsonBytes = message.toString().toByteArray(Charsets.UTF_8)
                    val payload = if (binary != null && supports("bin")) {
                        encodeBinaryEnvelope(jsonBytes, binary, allowGzip = allowGzip)
                    } else {
                        encodeJsonEnvelope(jsonBytes, allowGzip = allowGzip)
                    }
                    pacer?.let {
                        val waitMs = it.delayMsFor(payload.size + 16)
                        if (waitMs > 0L) Thread.sleep(waitMs)
                    }
                    if (closed) return@execute
                    val sealed = channel.seal(payload).toByteString()
                    if (!ws.send(sealed)) main.post { fail() }
                } catch (_: Exception) {
                    main.post { fail() }
                }
            }
        } catch (_: java.util.concurrent.RejectedExecutionException) {
            // Executor already shut down during close().
        }
    }

    private fun receive(reply: Reply) {
        if (closed) return
        val rid = reply.json.optLong("rid", 0L)
        if (rid == 0L && reply.json.has("push")) {
            if (supports("push")) pushes.decode(reply.json)?.let { listener?.invoke(it) }
            return
        }
        if (rid > 0L && supports("mux")) {
            val call = inflight.remove(rid) ?: return // Cancelled or already discarded
            main.removeCallbacks(call.timeout)
            try {
                call.done(reply)
                drainWaiting()
            } catch (_: org.json.JSONException) {
                fail()
            }
            return
        }
        main.removeCallbacks(legacyTimeout)
        val done = legacyPending ?: return fail()
        legacyPending = null
        try {
            done(reply)
            drainWaiting()
        } catch (_: org.json.JSONException) {
            fail()
        }
    }

    private fun drainWaiting() {
        while (!busy && waiting.isNotEmpty() && !closed) {
            waiting.removeFirst().invoke()
        }
    }

    private fun fail() {
        if (socket == null && closed) return
        close()
        lost()
    }

    fun close() {
        main.removeCallbacks(legacyDrainTimeout)
        listener = null
        closed = true
        main.removeCallbacks(legacyTimeout)
        legacyPending = null
        for (call in inflight.values) main.removeCallbacks(call.timeout)
        inflight.clear()
        queuedRids.clear()
        cancelledQueued.clear()
        waiting.clear()
        socket?.cancel()
        socket = null
        sendExecutor.shutdownNow()
    }
}

internal fun timeoutReply() = Reply(JSONObject().put("ok", false).put("error", "timeout"))

internal enum class Topic { CHAT, SUBAGENT, SCHEDULE, SIDEBAR, FOLLOW, PROJECT }
internal class RemotePush(val topic: Topic, val data: JSONObject, val seq: Long, val ts: Long, val resync: Boolean)

internal class PushDecoder {
    private var last = 0L
    fun decode(frame: JSONObject): RemotePush? {
        if (frame.optLong("rid") != 0L) return null
        val topic = Topic.entries.find { it.name.lowercase() == frame.optString("push") } ?: return null
        val data = frame.optJSONObject("data") ?: return null
        val seq = frame.optLong("seq")
        if (seq > 0 && seq <= last) return null
        val gap = last > 0 && seq > last + 1
        if (seq > 0) last = seq
        return RemotePush(topic, data, seq, frame.optLong("ts"), gap || frame.optBoolean("resync"))
    }
}

internal fun <T : Any> expireRequest(inflight: Map<Long, T>, rid: Long, cancel: (Long) -> Unit, deliver: (T) -> Unit) {
    val call = inflight[rid] ?: return
    cancel(rid)
    deliver(call)
}
