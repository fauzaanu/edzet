package com.edzet.remote

import android.os.Handler
import android.os.Looper
import androidx.lifecycle.ViewModel

// Activity recreation may retain the destination, but never persist chat text
// to the saved instance bundle or replay a command on the new connection.
internal class StudioSession : ViewModel() {
    var screen: Screen? = null
    var picking: ComposerDraft? = null

    // Hoisted session state survives transient backgrounding (file picker,
    // permission dialogs, quick app switches) via a 20s grace timer.
    var pairing: Pairing? = null
    var remote: Remote? = null
    var project: Project? = null
    var projectRev: String = ""
    var supportsDocState: Boolean = true
    val cache = RemoteCache()
    var cachedCatalogProjectId: String = ""
    var cachedCatalog: ChatCatalog? = null

    private val handler = Handler(Looper.getMainLooper())
    private var graceTask: Runnable? = null
    var onGraceExpire: (() -> Unit)? = null

    class Screen(
        val pairing: ByteArray, val projectId: String, val documentId: String?,
        val mode: String?, val chat: ChatSnapshot?, val tab: Tab,
    )

    fun scheduleGraceDisconnect(delayMs: Long = 20_000L) {
        cancelGraceDisconnect()
        val task = Runnable {
            graceTask = null
            clearSession()
            onGraceExpire?.invoke()
        }
        graceTask = task
        handler.postDelayed(task, delayMs)
    }

    fun cancelGraceDisconnect() {
        graceTask?.let { handler.removeCallbacks(it) }
        graceTask = null
    }

    fun clearCaches() {
        cache.clear()
        cachedCatalog = null
        cachedCatalogProjectId = ""
        projectRev = ""
    }

    fun clearSession() {
        cancelGraceDisconnect()
        remote?.close()
        remote = null
        project = null
        pairing?.erase()
        pairing = null
        supportsDocState = true
        clearCaches()
    }

    override fun onCleared() {
        clearSession()
        super.onCleared()
    }
}

