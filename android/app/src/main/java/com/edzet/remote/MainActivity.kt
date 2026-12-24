package com.edzet.remote

import android.Manifest
import android.animation.ValueAnimator
import android.content.pm.PackageManager
import android.content.res.Configuration
import android.graphics.Color
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.view.View
import android.view.WindowManager
import android.view.animation.DecelerateInterpolator
import android.widget.FrameLayout
import androidx.activity.OnBackPressedCallback
import androidx.appcompat.app.AppCompatActivity
import androidx.core.view.ViewCompat
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import androidx.core.view.doOnDetach
import androidx.lifecycle.ViewModelProvider
import com.google.zxing.BarcodeFormat
import com.journeyapps.barcodescanner.BarcodeView
import com.journeyapps.barcodescanner.CameraPreview
import com.journeyapps.barcodescanner.DefaultDecoderFactory
import java.util.Base64
import java.util.concurrent.Executors
import org.json.JSONObject

private fun Pairing.identity(): ByteArray {
    val key = invitation().key
    return try { java.security.MessageDigest.getInstance("SHA-256").digest(key) }
    finally { key.fill(0) }
}

class MainActivity : AppCompatActivity() {
    private val destination by lazy { ViewModelProvider(this)[StudioSession::class.java] }
    private var documentId: String? = null
    private var previewMode: String? = null
    private val ui by lazy { Screens(this) }
    private val storage by lazy { PairingStore(applicationContext) }
    private lateinit var root: FrameLayout
    private val main = Handler(Looper.getMainLooper())
    private var generation = 0
    private var pairing: Pairing?
        get() = destination.pairing
        set(value) { destination.pairing = value }
    private var remote: Remote?
        get() = destination.remote
        set(value) { destination.remote = value }
    private var project: Project?
        get() = destination.project
        set(value) { destination.project = value }
    private var shell: WorkspaceShell? = null
    private var connectingLink: Remote? = null
    private var invite: Invitation? = null
    private val recent = ArrayDeque<String>()
    private var switcher: androidx.appcompat.app.AlertDialog? = null
    private var readerBack: (() -> Unit)? = null
    private var chatReturn = Tab.FILES
    private val networks by lazy { ConnectionController(this, main) {
        if (pairing != null && !confirming && !saving) {
            if (remote != null) lost()
            retryNow()
        }
    } }
    private var scanner: BarcodeView? = null
    private var filter = Filter()
    private var library: Library? = null
    private var download: PageDownload? = null
    private var nextRead = 0L
    private val pendingReads = mutableMapOf<Long, Pair<Long, () -> Unit>>()
    private var activePreviewRid: Long = 0L
    private var activeBrowserPanel: BrowserPanel? = null
    private var activeCanvasReader: CanvasReader? = null
    private var activeCanvasBoard: CanvasBoard? = null
    private data class CanvasReturnEntry(val doc: Document, val camera: CanvasCamera)
    private val canvasReturnStack = ArrayDeque<CanvasReturnEntry>()
    private var immersiveBrowser = false
    private var retryAtMs = 0L
    private var lastInsetLeft = 0
    private var lastInsetTop = 0
    private var lastInsetRight = 0
    private var lastInsetBottom = 0
    private var lastInsetImeBottom = 0

    private val documents = registerForActivityResult(androidx.activity.result.contract.ActivityResultContracts.OpenMultipleDocuments()) { uris ->
        val draft = destination.picking ?: return@registerForActivityResult
        destination.picking = null
        val remaining = MAX_FILES_BYTES - draft.files.sumOf { it.bytes.size }
        val slots = 8 - draft.files.size
        reads.execute {
            val result = runCatching {
                require(uris.size <= slots)
                readDraftFiles(contentResolver, uris, remaining)
            }
            main.post {
                draft.reading = false
                result.onSuccess { draft.files.addAll(it) }.onFailure {
                    draft.problem = "Choose up to 8 readable files, 8 MiB total."
                }
                draft.changed?.invoke()
            }
        }
    }

    internal fun pickFiles(draft: ComposerDraft) {
        if (destination.picking != null) return
        destination.picking = draft
        draft.reading = true
        try {
            documents.launch(arrayOf("*/*"))
        } catch (_: android.content.ActivityNotFoundException) {
            destination.picking = null
            draft.reading = false
            draft.problem = "No file picker is available."
            draft.changed?.invoke()
        }
    }

    private var permissionResult: ((Boolean) -> Unit)? = null
    private val microphone = registerForActivityResult(androidx.activity.result.contract.ActivityResultContracts.RequestPermission()) {
        val result = permissionResult
        permissionResult = null
        result?.invoke(it)
    }

    internal fun microphoneAccess(result: (Boolean) -> Unit) {
        if (permissionResult != null) return
        permissionResult = result
        microphone.launch(Manifest.permission.RECORD_AUDIO)
    }

    private var conversation: ChatScreen? = null
    private var selected: Detail? = null
    private var opening = false
    private var uncertain = false
    private var confirming = false
    private var failures = 0
    private var saving = false
    private var started = false
    private val retry = Runnable { if (started) reconnect() }
    private var back: (() -> Unit)? = null
    private val navigation = object : OnBackPressedCallback(false) {
        override fun handleOnBackPressed() { back?.invoke() }
    }

    companion object {
        // Serialize key creation, file changes and reads across activity restarts.
        private val disk = Executors.newSingleThreadExecutor()
        private val reads = Executors.newSingleThreadExecutor()
        // Dedicated I/O & parsing executor (separate from Keystore disk executor).
        private val io = Executors.newSingleThreadExecutor()
    }

    @Suppress("DEPRECATION")
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        WindowCompat.setDecorFitsSystemWindows(window, false)
        if (Build.VERSION.SDK_INT >= 30) {
            window.attributes = window.attributes.apply {
                layoutInDisplayCutoutMode = WindowManager.LayoutParams.LAYOUT_IN_DISPLAY_CUTOUT_MODE_ALWAYS
            }
        } else if (Build.VERSION.SDK_INT >= 28) {
            window.attributes = window.attributes.apply {
                layoutInDisplayCutoutMode = WindowManager.LayoutParams.LAYOUT_IN_DISPLAY_CUTOUT_MODE_SHORT_EDGES
            }
        }
        window.statusBarColor = Color.TRANSPARENT
        window.navigationBarColor = Color.TRANSPARENT

        onBackPressedDispatcher.addCallback(this, navigation)
        root = FrameLayout(this).apply {
            importantForAutofill = View.IMPORTANT_FOR_AUTOFILL_NO_EXCLUDE_DESCENDANTS
            if (Build.VERSION.SDK_INT >= 29) {
                importantForContentCapture = View.IMPORTANT_FOR_CONTENT_CAPTURE_NO_EXCLUDE_DESCENDANTS
            }
        }
        setContentView(root)

        syncSystemBars()

        ViewCompat.setOnApplyWindowInsetsListener(root) { view, windowInsets ->
            val barsAndCutout = windowInsets.getInsets(
                WindowInsetsCompat.Type.systemBars() or WindowInsetsCompat.Type.displayCutout()
            )
            val ime = windowInsets.getInsets(WindowInsetsCompat.Type.ime())
            val safe = windowInsets.getInsets(
                WindowInsetsCompat.Type.systemBars() or
                    WindowInsetsCompat.Type.displayCutout() or
                    WindowInsetsCompat.Type.ime()
            )
            lastInsetLeft = barsAndCutout.left
            lastInsetTop = barsAndCutout.top
            lastInsetRight = barsAndCutout.right
            lastInsetBottom = barsAndCutout.bottom
            lastInsetImeBottom = ime.bottom
            shell?.setImeVisible(ime.bottom > 0)
            if (immersiveBrowser) {
                view.setPadding(0, 0, 0, 0)
                activeBrowserPanel?.applyInsets(
                    barsAndCutout.left, barsAndCutout.top,
                    barsAndCutout.right, barsAndCutout.bottom, ime.bottom
                )
            } else {
                view.setPadding(safe.left, safe.top, safe.right, safe.bottom)
            }
            windowInsets
        }
        ViewCompat.requestApplyInsets(root)
    }

    private fun syncSystemBars() {
        val lightChrome = !Palette.of(this).dark
        WindowInsetsControllerCompat(window, root).apply {
            isAppearanceLightStatusBars = lightChrome
            isAppearanceLightNavigationBars = lightChrome
        }
    }

    override fun onResume() {
        super.onResume()
        syncSystemBars()
    }

    override fun onConfigurationChanged(newConfig: Configuration) {
        super.onConfigurationChanged(newConfig)
        shell?.resize(newConfig.screenWidthDp)
        shell?.state?.tab?.let { navigate(it) }
        syncSystemBars()
    }

    private fun setBrowserImmersive(enabled: Boolean, showSystemBars: Boolean = false) {
        immersiveBrowser = enabled
        val controller = WindowInsetsControllerCompat(window, root)
        controller.systemBarsBehavior = WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
        if (enabled && !showSystemBars) {
            controller.hide(WindowInsetsCompat.Type.systemBars())
        } else {
            controller.show(WindowInsetsCompat.Type.systemBars())
        }
        if (enabled) {
            root.setPadding(0, 0, 0, 0)
            activeBrowserPanel?.applyInsets(
                lastInsetLeft, lastInsetTop, lastInsetRight, lastInsetBottom, lastInsetImeBottom
            )
        }
        ViewCompat.requestApplyInsets(root)
    }

    override fun onStart() {
        super.onStart()
        started = true
        networks.start()
        destination.cancelGraceDisconnect()
        destination.onGraceExpire = {
            resetUiOnly()
            root.removeAllViews()
        }
        if (pairing != null && remote == null) { reconnect(); return }
        // If session survived transient backgrounding (file picker, permission dialog, quick switch), keep it alive!
        if (invite != null || saving) return
        if (remote != null && pairing != null && project != null && root.childCount > 0) {
            if (immersiveBrowser) setBrowserImmersive(true, showSystemBars = activeBrowserPanel?.isSystemBarsVisible == true)
            return
        }
        if (remote != null && pairing != null && project != null) {
            online(project!!)
            return
        }
        val epoch = ++generation
        disk.execute {
            val saved = runCatching { storage.load() }
            main.post {
                if (epoch != generation) {
                    saved.getOrNull()?.erase()
                    return@post
                }
                pairing = saved.getOrNull()
                when {
                    saved.isFailure -> welcome("Couldn’t read the saved connection. Scan a new code.")
                    pairing != null -> reconnect()
                    else -> welcome()
                }
            }
        }
    }

    override fun onPause() {
        conversation?.cancelVoice()
        if (scanner != null) welcome()
        super.onPause()
    }

    override fun onStop() {
        started = false
        networks.stop()
        main.removeCallbacks(retry)
        uncertain = uncertain || opening
        rememberScreen()
        closeCamera()
        // Keep WebSocket & in-memory session cache alive across a 20s grace window
        // so file picker, transient dialogs, and quick app switches never drop state.
        destination.scheduleGraceDisconnect(20_000L)
        super.onStop()
    }

    override fun onDestroy() {
        // A retained socket would still dispatch into the previous Activity.
        // Restore only the in-memory destination after reauthentication.
        destination.onGraceExpire = null
        reset()
        super.onDestroy()
    }

    private fun cancelActivePreview() {
        val reads = pendingReads.values.toList()
        pendingReads.clear()
        for ((rid, abandon) in reads) {
            remote?.cancel(rid)
            abandon()
        }
        if (activePreviewRid > 0L) {
            remote?.cancel(activePreviewRid)
            activePreviewRid = 0L
        }
    }

    private fun resetUiOnly() {
        shell = null
        recent.clear()
        readerBack = null
        switcher?.dismiss()
        connectingLink?.close()
        connectingLink = null
        invite?.key?.fill(0)
        invite = null
        back = null
        navigation.isEnabled = false
        generation++
        main.removeCallbacks(retry)
        cancelActivePreview()
        conversation?.close()
        conversation = null
        download?.close()
        download = null
        selected = null
        documentId = null
        previewMode = null
        activeBrowserPanel = null
        activeCanvasReader = null
        activeCanvasBoard = null
        canvasReturnStack.clear()
        if (immersiveBrowser) setBrowserImmersive(false)
        library = null
        filter = Filter()
        opening = false
        confirming = false
        failures = 0
        retryAtMs = 0L
        saving = false
        closeCamera()
    }

    private fun reset() {
        resetUiOnly()
        destination.clearSession()
    }

    private fun show(view: View, goBack: (() -> Unit)? = null, browserFullscreen: Boolean = false) {
        back = goBack
        navigation.isEnabled = goBack != null
        if (shell != null) {
            shell?.view?.visibility = View.GONE
            while (root.childCount > 1) root.removeViewAt(1)
            root.addView(view, FULL, FULL)
            return
        }
        if (!browserFullscreen) {
            activeBrowserPanel = null
            if (immersiveBrowser) setBrowserImmersive(false)
        }
        root.removeAllViews()
        root.addView(view, FULL, FULL)
        if (browserFullscreen) {
            setBrowserImmersive(true)
        } else if (scanner == null && ValueAnimator.areAnimatorsEnabled()) {
            val shift = 8f * resources.displayMetrics.density
            view.alpha = 0f
            view.translationY = shift
            view.animate()
                .alpha(1f)
                .translationY(0f)
                .setDuration(140L)
                .setInterpolator(DecelerateInterpolator(1.6f))
                .start()
        }
    }

    private fun closeCamera() {
        val view = scanner ?: return
        scanner = null
        view.stopDecoding()
        view.pause()
    }

    private fun welcome(error: String = "") {
        destination.screen = null
        reset()
        uncertain = false
        show(ui.welcome(error) {
            if (checkSelfPermission(Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED) scan()
            else requestPermissions(arrayOf(Manifest.permission.CAMERA), 1)
        })
    }

    override fun onRequestPermissionsResult(code: Int, permissions: Array<out String>, results: IntArray) {
        super.onRequestPermissionsResult(code, permissions, results)
        if (code != 1 || isFinishing) return
        if (results.firstOrNull() == PackageManager.PERMISSION_GRANTED) scan()
        else welcome("Allow camera access to scan the code. You can change this in Android settings.")
    }

    private fun scan() {
        if (scanner != null || remote != null) return
        val camera = BarcodeView(this)
        scanner = camera
        camera.decoderFactory = DefaultDecoderFactory(listOf(BarcodeFormat.QR_CODE))
        camera.setUseTextureView(true)
        camera.addStateListener(object : CameraPreview.StateListener {
            override fun previewSized() {}
            override fun previewStarted() {}
            override fun previewStopped() {}
            override fun cameraClosed() {}
            override fun cameraError(error: Exception) {
                if (scanner === camera) welcome("Camera unavailable. Close other camera apps and try again.")
            }
        })
        show(ui.scanFrame(camera) { welcome() }, { welcome() })
        // The decoded text stays in-process. Never return it in an Intent,
        // display it, save it in activity state, or include it in diagnostics.
        camera.decodeSingle { result ->
            if (scanner === camera) scanned(result.text)
        }
        camera.resume()
    }

    internal fun scanned(payload: String) {
        if (remote != null || pairing != null) return
        closeCamera()
        val invitation = runCatching { Invitation.parse(payload) }.getOrNull()
            ?: return welcome("This code isn’t valid. Scan the QR code shown in Edzet.")
        show(ui.waiting("Connecting…") { welcome() }, { welcome() })
        invite = invitation
        connect(invitation)
    }

    private fun connect(invitation: Invitation, preferLan: Boolean = true) {
        val epoch = ++generation
        val local = if (preferLan) invitation.local() else null
        fun failed() {
            if (epoch != generation) return
            connectingLink?.close()
            connectingLink = null
            if (local != null && remote == null && !saving) connect(invitation, false)
            else lost()
        }
        val connection = Remote(local ?: invitation, local != null, ::failed)
        connectingLink = connection
        connection.start { reply ->
            if (epoch != generation || connectingLink !== connection) return@start
            if (!reply.optBoolean("ok")) return@start failed()
            connectingLink = null
            remote = connection
            connection.listener = ::push
            val next = reply.project()
            val rev = reply.optString("rev")
            if (rev.isNotEmpty()) destination.projectRev = rev
            val previousProjectId = project?.id
            if (previousProjectId != null && previousProjectId != next.id) {
                destination.clearCaches()
            }
            val saved = pairing
            if (saved != null) {
                val old = Triple(saved.lanHint, saved.mode, saved.ephemeral)
                saved.update(reply)
                if (old != Triple(saved.lanHint, saved.mode, saved.ephemeral)) {
                    val copy = saved.snapshot()
                    disk.execute { try { runCatching { storage.save(copy) } } finally { copy.erase() } }
                }
                online(next)
                return@start
            }

            // Only a successful, authenticated list can authorize a new device.
            val resumeKey = runCatching { pairingKey(reply.getString("resumeKey")) }.getOrNull()
                ?: return@start welcome("Pairing failed. Request a fresh code on your computer.")
            val record = Pairing(invitation.endpoint.removeSuffix("/v1/phone"), next.id, next.name, resumeKey)
            record.update(reply, invitation.lanHint)
            invite?.key?.fill(0)
            invite = null
            saving = true
            show(ui.waiting("Saving connection…") { forget() }, { forget() })
            disk.execute {
                val success = runCatching { storage.save(record) }.isSuccess
                main.post {
                    if (generation != epoch) {
                        record.erase()
                        return@post
                    }
                    saving = false
                    if (!success) {
                        record.erase()
                        welcome("Couldn’t save this connection securely. Try pairing again.")
                        return@post
                    }
                    pairing = record
                    if (remote === connection) online(next) else reconnect()
                }
            }
        }
    }

    private fun online(next: Project) {
        failures = 0
        retryAtMs = 0L
        if (project != null && project?.id != next.id) return onProjectSwitched(next)
        if (shell != null && project?.id == next.id) {
            if (shell?.view?.visibility == View.GONE && !confirming) navigate(Tab.FILES)
            destination.screen = null
            val link = remote ?: return
            val file = next.files.find { it.id == documentId }
            if (documentId != null && file == null) return onProjectSwitched(next)
            project = next.copy(activeId = documentId ?: next.activeId)
            library?.watchSidebar(link)
            library?.replace(project!!)
            mountLauncher()
            conversation?.rebind(link)
            shell?.connected(true)
            activeCanvasReader?.connected(true)
            val page = selected
            val mode = previewMode
            if (file != null && page != null && mode != null) {
                if (mode == "browser") activeBrowserPanel?.connected(true)
                else if (!page.available) {
                    val tab = shell!!.state.tab
                    preview(file, mode)
                    navigate(tab)
                } else {
                    watchPreview(page, link, next, file, mode)
                    page.busy(false)
                }
            }
            return
        }
        project = next
        val screen = destination.screen
        destination.screen = null
        if (screen != null && screen.projectId == next.id && screen.pairing.contentEquals(pairing?.identity())) {
            val doc = next.files.find { it.id == screen.documentId }
            if (screen.documentId != null && doc == null) return files()
            val mode = if (screen.mode == "design" && doc?.design != true) "pages" else screen.mode
            files()
            if (screen.chat != null) createChat(doc, screen.chat)
            if (doc != null && mode != null) preview(doc, mode, restoring = true)
            navigate(screen.tab)
            return
        }
        files()
    }

    private fun rememberScreen() {
        val saved = pairing ?: return
        val current = project ?: return
        if (selected == null && conversation == null) return
        destination.screen = StudioSession.Screen(saved.identity(), current.id, documentId,
            previewMode, conversation?.snapshot(), shell?.state?.tab ?: Tab.FILES)
    }

    private fun lost() {
        cancelActivePreview()
        remote?.close()
        remote = null
        connectingLink?.close()
        connectingLink = null
        activeBrowserPanel?.connected(false)
        activeCanvasReader?.connected(false)
        conversation?.disconnected()
        switcher?.dismiss()
        library?.disconnected()
        mountLauncher()
        download?.close()
        download = null
        uncertain = uncertain || opening
        opening = false
        if (saving) return
        if (pairing == null) {
            val scanned = invite
            val delay = pairingDelay(failures++)
            if (scanned == null || delay == null) return welcome("Couldn’t reach Edzet. Scan a fresh code.")
            show(ui.waiting("Waiting for tunnel…") { welcome() }, { welcome() })
            val epoch = generation
            main.postDelayed({ if (generation == epoch && scanned === invite) connect(scanned) }, delay)
            return
        }
        val delay = (1_000L shl failures.coerceAtMost(5)).coerceAtMost(30_000L)
        failures++
        retryAtMs = SystemClock.elapsedRealtime() + delay
        main.removeCallbacks(retry)
        if (!confirming) {
            if (shell != null) shell?.connected(false, pairing?.ephemeral == true && failures >= 2)
            else connection()
            if (started) main.postDelayed(retry, delay)
        }
    }

    private fun retryNow() {
        if (remote != null) return
        connectingLink?.close()
        connectingLink = null
        reconnect()
    }

    private fun rescan() {
        reset()
        if (checkSelfPermission(Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED) scan()
        else requestPermissions(arrayOf(Manifest.permission.CAMERA), 1)
    }

    private fun reconnect() {
        val saved = pairing ?: return
        if (confirming || remote != null || connectingLink != null) return
        main.removeCallbacks(retry)
        retryAtMs = 0L
        if (shell == null) connection(connecting = true)
        // Reconnect always re-lists. A lost open acknowledgement is never replayed.
        connect(saved.invitation())
    }

    private fun onProjectSwitched(next: Project) {
        shell = null
        library = null
        readerBack = null
        recent.clear()
        switcher?.dismiss()
        cancelActivePreview()
        download?.close()
        download = null
        conversation?.close()
        conversation = null
        selected = null
        documentId = null
        previewMode = null
        activeBrowserPanel = null
        activeCanvasReader = null
        activeCanvasBoard = null
        canvasReturnStack.clear()
        if (immersiveBrowser) setBrowserImmersive(false)
        filter = Filter()
        destination.clearCaches()
        project = next
        files()
    }

    private fun handleProjectChanged() {
        val current = project ?: return
        val link = remote ?: return
        destination.projectRev = ""
        link.whenIdle {
            if (remote !== link) return@whenIdle
            link.send("list", current, null) { result ->
                if (remote !== link) return@send
                if (!result.optBoolean("ok")) return@send
                val rev = result.optString("rev")
                val updated = result.project()
                onProjectSwitched(updated)
                if (rev.isNotEmpty()) destination.projectRev = rev
            }
        }
    }

    private val refreshPush = Runnable { refresh() }

    private fun push(event: RemotePush) {
        val data = event.data
        if (event.topic == Topic.PROJECT) {
            if (data.optString("projectId") != project?.id || event.resync) handleProjectChanged()
            return
        }
        if (data.optString("projectId") != project?.id) return
        if (event.topic == Topic.SIDEBAR || event.resync) {
            library?.invalidateSidebar()
            main.removeCallbacks(refreshPush)
            main.postDelayed(refreshPush, 180)
        }
        shell?.updateRuns(event)
        conversation?.push(event)
    }

    internal fun quickSwitch(projects: Boolean = false) {
        val current = project ?: return
        val link = remote ?: return
        switcher?.dismiss()
        switcher = QuickSwitcher(this).open(current, link, recent.toList(), { preview(it) }, {
            chat(null)
            conversation?.openThread(it)
        }, ::switchToProject, projects)
    }

    private fun mountLauncher() {
        val current = project ?: return
        if (documentId != null) return
        shell?.mountLauncher(current, recent.toList(), remote != null,
            onOpenFile = { preview(it) },
            onCreateFile = { if (current.noProject) quickSwitch(true) else sidebarAction("create", "", it) },
            onSwitchProject = { quickSwitch(true) },
            onConnection = { connection() })
    }

    private fun navigate(tab: Tab) {
        val current = project ?: return
        val host = shell ?: return
        if (current.noProject && tab == Tab.CHAT) return quickSwitch(true)
        if (tab == Tab.CHAT && remote == null && conversation == null) return connection()
        if (tab == Tab.WORKSPACE && documentId == null && remote != null) {
            val resume = current.files.find { it.id == current.activeId }
                ?: current.files.find { it.id == recent.firstOrNull() }
            if (resume != null) return preview(resume)
        }
        if (tab == Tab.CHAT && host.state.tab != Tab.CHAT) chatReturn = host.state.tab
        host.select(tab)
        if (!current.noProject && host.state.visible(Tab.CHAT) && conversation == null)
            createChat(current.files.find { it.id == documentId }, null)
        conversation?.split(host.state.split)
        if (!host.state.visible(Tab.CHAT)) conversation?.cancelVoice()
        back = when (tab) {
            Tab.FILES -> null
            Tab.WORKSPACE -> readerBack ?: ::files
            Tab.CHAT -> { { navigate(chatReturn) } }
        }
        navigation.isEnabled = back != null
        if (root.getChildAt(0) === host.view) {
            while (root.childCount > 1) root.removeViewAt(1)
            host.view.visibility = View.VISIBLE
        } else {
            root.removeAllViews()
            root.addView(host.view, FULL, FULL)
        }
        setBrowserImmersive(host.state.visible(Tab.WORKSPACE) && activeBrowserPanel != null && !host.state.split)
    }

    private fun switchToProject(target: DesktopProject) {
        val current = project ?: return
        val link = remote ?: return
        val list = library
        list?.notice("Switching to ${target.name.ifBlank { "project" }}…")
        link.whenIdle {
            if (remote !== link) return@whenIdle
            link.send("switchProject", current, null, fields = mapOf("projectId" to target.id)) { reply ->
                if (remote !== link) return@send
                if (reply.optBoolean("ok")) {
                    handleProjectChanged()
                    return@send
                }
                list?.notice(when (reply.optString("error")) {
                    "blocked" -> "Finish editing on desktop before switching projects."
                    "denied" -> "This project is no longer available on desktop."
                    else -> "Couldn’t switch projects. Check your desktop."
                })
            }
        }
    }

    private fun connection(connecting: Boolean = false) {
        val saved = pairing ?: return
        val online = remote != null && project != null
        val back = if (shell != null) ::files else null
        val activeName = if (online) project?.name.orEmpty() else saved.projectName
        show(ui.connection(saved, online, connecting,
            if (uncertain) "Open wasn’t confirmed. Check your desktop." else "",
            back, ::reconnect, ::confirmForget, activeName,
            retryAtMs = if (online || connecting) 0L else retryAtMs,
            failures = failures, rescan = ::rescan), back)
    }

    private fun confirmForget() {
        main.removeCallbacks(retry)
        confirming = true
        if (project == null) {
            connectingLink?.close()
            connectingLink = null
            remote?.close()
            remote = null
            generation++
        }
        val cancel = {
            confirming = false
            if (project == null) reconnect() else connection()
        }
        show(ui.confirmForget(cancel, ::forget), cancel)
    }

    private fun forget() {
        destination.screen = null
        reset()
        val epoch = generation
        root.removeAllViews()
        disk.execute {
            val removed = runCatching { storage.forget() }.isSuccess
            main.post {
                if (epoch == generation) welcome(if (removed) "" else "Couldn’t remove the saved connection. Revoke it on your desktop.")
            }
        }
    }

    private fun files() {
        val current = project ?: return
        if (shell != null) return navigate(Tab.FILES)
        val host = WorkspaceShell(this, ::navigate, ::retryNow, ::rescan)
        host.setImeVisible(lastInsetImeBottom > 0)
        shell = host
        val list = Library(this, current, filter, { preview(it) }, ::refresh, { connection() },
            ::sidebarAction, true, { quickSwitch(true) }, online = remote != null, activate = ::switchToProject)
        remote?.let(list::watchSidebar)
        library = list
        host.mount(Tab.FILES, list.view())
        mountLauncher()
        navigate(Tab.FILES)
        if (uncertain) list.notice("Open wasn’t confirmed. Check your desktop.")
        if (opening) list.notice("Opening on desktop…")
    }

    private fun refresh() = reload(null, null)

    private fun reload(returnTo: Document?, mode: String?, createdId: String? = null) {
        val current = project ?: return
        val link = remote ?: return
        val detail = selected
        val list = library
        fun active() = remote === link && project?.id == current.id && library === list && (returnTo == null || selected === detail)
        link.whenIdle {
            if (!active()) return@whenIdle
            val fields = if (returnTo == null && destination.projectRev.isNotEmpty()) {
                mapOf("rev" to destination.projectRev)
            } else emptyMap()
            link.send("list", current, null, fields = fields) { result ->
                if (!active()) return@send
                list?.refreshed()
                if (!result.optBoolean("ok")) return@send list?.notice("Refresh failed · Retry") ?: Unit
                if (result.optBoolean("unchanged") && returnTo == null) return@send
                val rev = result.optString("rev")
                val updated = result.project()
                if (updated.id != current.id || updated.noProject != current.noProject) {
                    onProjectSwitched(updated)
                    if (rev.isNotEmpty()) destination.projectRev = rev
                    return@send
                }
                if (rev.isNotEmpty()) destination.projectRev = rev
                val file = updated.files.find { it.id == documentId }
                val next = updated.copy(activeId = file?.id ?: updated.activeId)
                project = next
                list?.replace(next)
                if (next != current) mountLauncher()
                if (createdId != null && selected === detail && shell?.state?.tab != Tab.CHAT) {
                    next.files.find { it.id == createdId }?.let { return@send preview(it) }
                }
                if (returnTo == null) {
                    if (documentId != null && file == null) onProjectSwitched(next)
                    return@send
                }
                if (file != null && file.id == returnTo.id && mode != null) {
                    preview(file, if (mode == "design" && !file.design) "pages" else mode)
                } else files()
            }
        }
    }

    private fun chat(doc: Document?, mode: String? = null, resume: ChatSnapshot? = null) {
        if (project == null || remote == null) return
        if (shell == null) files()
        if (conversation == null) createChat(doc, resume)
        else if (doc != null) conversation?.contextFile(doc)
        navigate(Tab.CHAT)
    }

    private fun createChat(doc: Document?, resume: ChatSnapshot?) {
        val current = project ?: return
        val link = remote ?: return
        val screen = ChatScreen(
            context = this,
            remote = link,
            project = current,
            file = doc,
            back = { navigate(if (shell?.state?.split == true) Tab.FILES else chatReturn) },
            openTarget = { id -> project?.files?.find { it.id == id }?.let { preview(it) } },
            changed = {},
            getCachedCatalog = {
                if (destination.cachedCatalogProjectId == current.id) destination.cachedCatalog else null
            },
            saveCachedCatalog = { cat ->
                destination.cachedCatalogProjectId = current.id
                destination.cachedCatalog = cat
            },
            onProjectChanged = ::handleProjectChanged,
        )
        conversation = screen
        shell?.mount(Tab.CHAT, screen.view(resume))
    }

    private fun sidebarAction(action: String, id: String, value: String) {
        val current = project ?: return
        val link = remote ?: return
        val list = library ?: return
        val doc = when (action) {
            "create", "renameFolder", "reorderFolder", "search" -> null
            else -> current.files.find { it.id == id } ?: return
        }
        if (action == "chats") return chat(doc)
        if (action == "search") {
            main.postDelayed({
                if (library !== list || filter.query != value) return@postDelayed
                link.whenIdle {
                    if (library !== list || filter.query != value) return@whenIdle
                    link.send("search", current, null, fields = mapOf("message" to value)) { reply ->
                        if (library !== list || filter.query != value) return@send
                        if (reply.optString("error") == "project_changed") return@send handleProjectChanged()
                        val snippets = reply.optJSONObject("snippets") ?: return@send
                        list.searchResults(value, snippets.keys().asSequence().associateWith { snippets.getString(it) })
                    }
                }
            }, 120)
            return
        }
        val op = when (action) {
            "renameFolder" -> "rename"
            "reorderFolder" -> "reorder"
            "create", "move", "duplicate", "rename", "reorder" -> action
            else -> return list.notice("Use Edzet on your desktop for this action.")
        }
        fun submit(title: String) = link.whenIdle {
            if (remote !== link || library !== list) return@whenIdle
            if (title.toByteArray().size > 256 && (op == "rename" || op == "create")) {
                return@whenIdle list.notice("Choose a shorter name.")
            }
            val fields = mutableMapOf<String, String>()
            if (op == "create") fields["kind"] = value
            if (op == "create" || op == "rename") fields["message"] = title
            if (op == "move") fields["folderId"] = value
            else if (doc == null) fields["folderId"] = id
            if (op == "reorder") fields["value"] = if (value == "-1") "up" else "down"
            val version = if (op == "create") 0 else doc?.version ?: current.folderVersions[id] ?: return@whenIdle
            list.notice("Updating project…")
            link.send(op, current, doc, version = version, fields = fields) { reply ->
                if (library !== list) return@send
                if (reply.optBoolean("ok")) {
                    list.notice("")
                    destination.projectRev = ""
                    val created = reply.optString("documentId").takeIf { op == "create" && it.isNotBlank() }
                    return@send reload(null, null, created)
                }
                val err = reply.optString("error")
                if (err == "project_changed") return@send handleProjectChanged()
                list.notice(when (err) {
                    "conflict" -> {
                        destination.projectRev = ""
                        refresh()
                        if (doc == null) "The folder changed. Check the latest version and try again."
                        else "The file changed. Check the latest version and try again."
                    }
                    "denied", "invalid" -> "Update Edzet on your desktop and check that the project is still open."
                    "blocked" -> "Finish editing on desktop first."
                    else -> "Couldn’t complete this action. Check your desktop."
                })
            }
        }
        if (op != "create") return submit(value)
        val title = "New " + if (value == "note") "document" else value
        MenusDialog(root.getChildAt(0), title).name(null, ::submit)
    }

    private fun preview(doc: Document, mode: String = when {
        doc.kind == "browser" -> "browser"
        doc.kind == "canvas" -> "canvas"
        doc.paged && doc.design -> "design"
        doc.paged || doc.kind == "presentation" -> "pages"
        doc.kind == "spreadsheet" -> "workbook"
        else -> "preview"
    }, relist: Boolean = false, restoredCamera: CanvasCamera? = null, restoring: Boolean = false) {
        val current = project ?: return
        val link = remote ?: return
        cancelActivePreview()
        download?.close()
        download = null
        activeCanvasReader = null
        activeCanvasBoard = null
        documentId = doc.id
        previewMode = mode
        if (shell == null) files()
        recent.remove(doc.id)
        recent.addFirst(doc.id)
        if (recent.size > 16) recent.removeLast()
        activeBrowserPanel = null
        conversation?.contextFile(doc)
        project = current.copy(activeId = doc.id)
        library?.selectFile(doc.id)
        val leavePreview: () -> Unit = {
            val prev = if (canvasReturnStack.isNotEmpty()) canvasReturnStack.removeLast() else null
            if (prev != null) {
                val latestCanvas = project?.files?.find { it.id == prev.doc.id } ?: prev.doc
                preview(latestCanvas, "canvas", restoredCamera = prev.camera)
            } else {
                files()
            }
        }
        val page = Detail(this, doc, current, leavePreview, {
            destination.cache.invalidateDocument(current.id, doc.id)
            preview(doc, mode, relist = true)
        }, { open(doc) }, { chat(doc, mode) }, mode, { preview(doc, it) })
        selected = page
        readerBack = leavePreview
        shell?.mount(Tab.WORKSPACE, page.view)
        navigate(Tab.WORKSPACE)
        if (mode == "browser" && !relist) {
            val panel = browserView(
                context = this,
                remote = link,
                currentLink = { remote },
                openOnShow = !restoring,
                project = current,
                doc = doc,
                onExit = leavePreview,
                onTrail = { preview(doc, "preview") },
                onChat = { chat(doc, "browser") },
                onToggleSystemBars = { showBars -> setBrowserImmersive(true, showSystemBars = showBars) },
                onProjectChanged = ::handleProjectChanged,
            )
            activeBrowserPanel = panel
            page.live(panel)
            readerBack = { if (!panel.consumeBack()) leavePreview() }
            navigate(Tab.WORKSPACE)
            return
        }
        page.loading(when (mode) {
            "pages", "design" -> "Rendering on desktop…"
            "canvas" -> "Loading canvas…"
            else -> "Loading preview…"
        })
        if (relist) return reload(doc, mode)
        if (doc.kind != "browser") watchPreview(page, link, current, doc, mode)
        link.whenIdle {
            if (selected === page && remote === link) loadPreview(page, link, current, doc, mode, restoredCamera)
        }
    }

    // Keep the current page and zoom while someone saves on desktop.
    // Use lightweight docState op when supported, falling back to list on legacy desktop.
    private fun watchPreview(page: Detail, link: Remote, current: Project, doc: Document, mode: String) {
        var knownVersion = doc.version
        var knownUpdatedAt = doc.updatedAt
        fun handleUpdate(nextVersion: Int, nextUpdatedAt: String) {
            if (mode == "canvas" && activeCanvasReader != null) {
                if (activeCanvasReader?.isGesturing == true) return
                knownVersion = nextVersion
                knownUpdatedAt = nextUpdatedAt
                destination.cache.invalidateDocument(current.id, doc.id)
                reloadCanvasInPlace(page, link, current, doc.copy(version = nextVersion, updatedAt = nextUpdatedAt))
            } else {
                page.busy(false, "New version saved · Refresh")
            }
        }
        val check = object : Runnable {
            override fun run() {
                if (selected !== page || remote !== link) return
                page.view.postDelayed(this, if (link.relay) 12000 else 6000)
                if (link.busy || !page.view.isShown || download != null) return
                if (destination.supportsDocState && link.caps.isNotEmpty()) {
                    link.send("docState", current, doc) { result ->
                        if (selected !== page || remote !== link) return@send
                        if (!result.optBoolean("ok")) {
                            when (result.optString("error")) {
                                "invalid" -> destination.supportsDocState = false
                                "project_changed" -> handleProjectChanged()
                                "denied", "not_found" -> {
                                    files()
                                    library?.notice("This file is no longer available.")
                                    refresh()
                                }
                            }
                            return@send
                        }
                        if (result.optBoolean("deleted") || result.optBoolean("missing") ||
                            (result.has("exists") && !result.optBoolean("exists"))) {
                            files()
                            library?.notice("This file is no longer available.")
                            refresh()
                            return@send
                        }
                        val v = result.optInt("version", knownVersion)
                        val updatedAt = result.optString("updatedAt")
                        if (v != knownVersion || (updatedAt.isNotEmpty() && updatedAt != knownUpdatedAt)) {
                            handleUpdate(v, updatedAt.ifEmpty { knownUpdatedAt })
                        }
                    }
                    return
                }
                val fields = if (destination.projectRev.isNotEmpty()) mapOf("rev" to destination.projectRev) else emptyMap()
                link.send("list", current, null, fields = fields) { result ->
                    if (selected !== page || remote !== link) return@send
                    if (!result.optBoolean("ok")) return@send
                    if (result.optBoolean("unchanged")) return@send
                    val rev = result.optString("rev")
                    val latest = result.project()
                    if (latest.id != current.id || latest.noProject != current.noProject) {
                        onProjectSwitched(latest)
                        if (rev.isNotEmpty()) destination.projectRev = rev
                        return@send
                    }
                    if (rev.isNotEmpty()) destination.projectRev = rev
                    val file = latest.files.find { it.id == doc.id }
                    if (file == null) {
                        project = latest
                        files()
                        library?.notice("This file is no longer available.")
                    } else if (file.version != knownVersion || file.updatedAt != knownUpdatedAt) {
                        handleUpdate(file.version, file.updatedAt)
                    }
                }
            }
        }
        page.view.postDelayed(check, if (link.relay) 10000 else 6000)
        page.view.doOnDetach { page.view.removeCallbacks(check) }
    }

    private fun loadPreview(
        page: Detail,
        link: Remote,
        current: Project,
        doc: Document,
        mode: String,
        restoredCamera: CanvasCamera? = null,
    ) {
        if (mode == "canvas") {
            loadCanvas(page, link, current, doc, restoredCamera)
            return
        }
        if (mode == "pages" || mode == "design") {
            if (link.supports("pages_v2")) {
                loadPagesProgressive(page, link, current, doc, mode)
                return
            }
            loadPagesLegacy(page, link, current, doc, mode)
            return
        }
        if (mode == "workbook") {
            if (link.supports("wb_v2")) {
                loadWorkbookProgressive(page, link, current, doc)
                return
            }
            downloadWorkbook(link, current, doc, main, io, { selected === page && remote === link },
                progress = { stage -> page.progressStatus(stage) }) { reply ->
                when (reply.optString("error")) {
                    "project_changed" -> handleProjectChanged()
                    "denied" -> { files(); refresh() }
                    else -> page.show(reply)
                }
            }
            return
        }

        // Check in-memory session cache for source / html / preview.
        val cacheKey = RemoteCache.Key(current.id, doc.id, doc.version, mode)
        destination.cache.getJson(cacheKey)?.let { cachedJson ->
            val parsed = runCatching { JSONObject(cachedJson) }.getOrNull()
            if (parsed != null && parsed.optBoolean("ok")) {
                page.show(parsed)
                return
            }
        }

        var reqRid = 0L
        reqRid = link.send(mode, current, doc) { reply ->
            if (activePreviewRid == reqRid) activePreviewRid = 0L
            if (selected !== page) return@send
            when (reply.optString("error")) {
                "project_changed" -> return@send handleProjectChanged()
                "denied" -> { files(); return@send refresh() }
            }
            if (mode == "source" && reply.optBoolean("ok")) {
                io.execute {
                    val parsed = runCatching {
                        parseEdzetMarkdownBlocks(reply.getString("body"), reply.optString("layout"))
                    }.getOrElse { JSONObject() }
                    if (parsed.optBoolean("ok")) {
                        destination.cache.put(cacheKey, RemoteCache.Entry.Json(parsed.toString()))
                    }
                    main.post { if (selected === page) page.show(parsed) }
                }
            } else {
                if (reply.optBoolean("ok")) {
                    destination.cache.put(cacheKey, RemoteCache.Entry.Json(reply.toString()))
                }
                page.show(reply)
            }
        }
        activePreviewRid = reqRid
    }

    private fun loadPagesProgressive(page: Detail, link: Remote, current: Project, doc: Document, mode: String) {
        val manifestKey = RemoteCache.Key(current.id, doc.id, doc.version, mode, "manifest")
        val page0Key = RemoteCache.Key(current.id, doc.id, doc.version, mode, "page:0")

        fun mountProgressive(pageSizes: List<Pair<Int, Int>>, resolvedVersion: Int, pageZeroBytes: ByteArray) {
            page.readProgressive(
                pageSizes = pageSizes,
                pageZeroBytes = pageZeroBytes,
                getCachedPage = { idx ->
                    destination.cache.getBytes(RemoteCache.Key(current.id, doc.id, resolvedVersion, mode, "page:$idx"))
                },
                fetchPage = { idx, onReady ->
                    val link = remote
                    if (selected !== page || link == null) {
                        onReady(null)
                        0L
                    } else {
                        val token = ++nextRead
                        val requestId = link.sendRich(
                            op = "page",
                            project = current,
                            file = doc,
                            fields = mapOf("version" to resolvedVersion, "mode" to mode, "index" to idx),
                        ) { reply ->
                            pendingReads.remove(token)
                            if (selected !== page || remote !== link) return@sendRich
                            if (!reply.json.optBoolean("ok")) {
                                if (reply.json.optString("error") == "project_changed") {
                                    handleProjectChanged()
                                    return@sendRich
                                }
                                onReady(null)
                                return@sendRich
                            }
                            io.execute {
                                val bytes = reply.binary ?: runCatching {
                                    Base64.getDecoder().decode(reply.json.getString("data"))
                                }.getOrNull()
                                if (bytes != null) {
                                    destination.cache.put(
                                        RemoteCache.Key(current.id, doc.id, resolvedVersion, mode, "page:$idx"),
                                        RemoteCache.Entry.Bytes(bytes),
                                    )
                                }
                                main.post { if (selected === page) onReady(bytes) }
                            }
                        }
                        pendingReads[token] = requestId to { onReady(null) }
                        token
                    }
                },
                cancelRequest = { token -> pendingReads.remove(token)?.let { remote?.cancel(it.first) } },
            )
        }

        // Instant mount if manifest + Page 0 are already cached in memory!
        val cachedManifest = destination.cache.getPagesManifest(manifestKey)
        val cachedPage0 = destination.cache.getBytes(page0Key)
        if (cachedManifest != null && cachedPage0 != null && cachedManifest.sizes.isNotEmpty()) {
            mountProgressive(cachedManifest.sizes, cachedManifest.version, cachedPage0)
            return
        }

        page.progressStatus("Rendering on desktop…")
        var startRid = 0L
        startRid = link.sendRich("pagesStart", current, doc, fields = mapOf("mode" to mode)) { reply ->
            if (activePreviewRid == startRid) activePreviewRid = 0L
            if (selected !== page || remote !== link) return@sendRich
            val json = reply.json
            if (!json.optBoolean("ok")) {
                when (json.optString("error")) {
                    "project_changed" -> handleProjectChanged()
                    "denied" -> { files(); refresh() }
                    "invalid", "too_large" -> loadPagesLegacy(page, link, current, doc, mode)
                    else -> page.show(json)
                }
                return@sendRich
            }
            page.progressStatus("Loading page 1…")
            io.execute {
                val parsed = runCatching {
                    val version = json.optInt("version", doc.version).takeIf { it > 0 } ?: doc.version
                    val count = json.optInt("pageCount", 1).coerceIn(1, 500)
                    val pagesArr = json.optJSONArray("pages")
                    val sizes = List(count) { i ->
                        val item = pagesArr?.optJSONObject(i)
                        val w = item?.optInt("width", 595)?.takeIf { it > 0 } ?: 595
                        val h = item?.optInt("height", 842)?.takeIf { it > 0 } ?: 842
                        w to h
                    }
                    val bytes = reply.binary ?: Base64.getDecoder().decode(json.getString("data"))
                    require(bytes.size >= 5)
                    Triple(sizes, version, bytes)
                }.getOrNull()
                main.post {
                    if (selected !== page || remote !== link) return@post
                    if (parsed == null) {
                        page.show(JSONObject())
                        return@post
                    }
                    val (sizes, version, pageZeroBytes) = parsed
                    destination.cache.put(
                        RemoteCache.Key(current.id, doc.id, version, mode, "manifest"),
                        RemoteCache.Entry.PagesManifest(sizes.size, sizes, version),
                    )
                    destination.cache.put(
                        RemoteCache.Key(current.id, doc.id, version, mode, "page:0"),
                        RemoteCache.Entry.Bytes(pageZeroBytes),
                    )
                    mountProgressive(sizes, version, pageZeroBytes)
                }
            }
        }
        activePreviewRid = startRid
    }

    private fun loadPagesLegacy(page: Detail, link: Remote, current: Project, doc: Document, mode: String) {
        val transfer = PageDownload(this, current.id, doc.id)
        download = transfer
        fun request() {
            if (download !== transfer) return
            val op = if (transfer.offset == 0) mode else "chunk"
            val fields = mutableMapOf<String, Any>()
            if (op == "chunk") {
                fields["offset"] = transfer.offset
                fields["version"] = transfer.version
            }
            var chunkRid = 0L
            chunkRid = link.sendRich(op, current, doc, fields = fields) { reply ->
                if (activePreviewRid == chunkRid) activePreviewRid = 0L
                if (download !== transfer) return@sendRich
                if (!reply.json.optBoolean("ok")) {
                    transfer.close()
                    download = null
                    when (reply.json.optString("error")) {
                        "project_changed" -> handleProjectChanged()
                        "denied" -> { files(); refresh() }
                        else -> page.show(reply.json)
                    }
                    return@sendRich
                }
                io.execute {
                    val result = runCatching { transfer.append(reply.json, reply.binary) }
                    main.post {
                        if (download !== transfer) {
                            result.getOrNull()?.close()
                            return@post
                        }
                        if (result.isFailure) {
                            transfer.close()
                            download = null
                            page.show(JSONObject())
                            return@post
                        }
                        val file = result.getOrNull()
                        if (file != null) {
                            download = null
                            page.read(file)
                        } else {
                            if (transfer.totalSize > 0) {
                                val mbDone = transfer.offset / (1024f * 1024f)
                                val mbTotal = transfer.totalSize / (1024f * 1024f)
                                page.progressStatus(String.format("Downloading %.1f / %.1f MiB", mbDone, mbTotal))
                            }
                            request()
                        }
                    }
                }
            }
            activePreviewRid = chunkRid
        }
        request()
    }

    private fun loadWorkbookProgressive(page: Detail, link: Remote, current: Project, doc: Document) {
        page.progressStatus("Loading spreadsheet…")
        var wbRid = 0L
        val initialKey = RemoteCache.Key(current.id, doc.id, doc.version, "workbookSlice", "-1:0:150")
        fun receiveSlice(reply: Reply) {
            if (activePreviewRid == wbRid) activePreviewRid = 0L
            if (selected !== page || remote !== link) return
            if (!reply.json.optBoolean("ok")) {
                when (reply.json.optString("error")) {
                    "project_changed" -> handleProjectChanged()
                    "denied" -> { files(); refresh() }
                    "invalid" -> downloadWorkbook(link, current, doc, main, io, { selected === page && remote === link },
                        progress = { stage -> page.progressStatus(stage) }) { legacyReply ->
                        when (legacyReply.optString("error")) {
                            "project_changed" -> handleProjectChanged()
                            "denied" -> { files(); refresh() }
                            else -> page.show(legacyReply)
                        }
                    }
                    else -> page.show(reply.json)
                }
                return
            }
            io.execute {
                val bundle = runCatching { parseWorkbookSliceBundle(reply.json) }.getOrNull()
                val raw = if (bundle == null) null else reply.json.toString()
                main.post {
                    if (selected !== page || remote !== link) return@post
                    if (bundle == null) {
                        page.show(JSONObject())
                        return@post
                    }
                    if (raw != null) destination.cache.put(initialKey, RemoteCache.Entry.Json(raw))
                    page.showWorkbookSlice(bundle) { sheetIndex, rowStart, rowCount, done ->
                        val link = remote
                        if (selected !== page || link == null) {
                            done(null)
                            return@showWorkbookSlice
                        }
                        val key = RemoteCache.Key(current.id, doc.id, doc.version, "workbookSlice", "$sheetIndex:$rowStart:$rowCount")
                        destination.cache.getJson(key)?.let { cached ->
                            done(JSONObject(cached))
                            return@showWorkbookSlice
                        }
                        val token = ++nextRead
                        val requestId = link.sendRich(
                            op = "workbookSlice",
                            project = current,
                            file = doc,
                            fields = mapOf("sheet" to sheetIndex, "rowStart" to rowStart, "rowCount" to rowCount),
                        ) { sliceReply ->
                            pendingReads.remove(token)
                            if (selected !== page || remote !== link) return@sendRich
                            if (!sliceReply.json.optBoolean("ok") && sliceReply.json.optString("error") == "project_changed") {
                                handleProjectChanged()
                                return@sendRich
                            }
                            if (sliceReply.json.optBoolean("ok"))
                                destination.cache.put(key, RemoteCache.Entry.Json(sliceReply.json.toString()))
                            done(sliceReply.json)
                        }
                        pendingReads[token] = requestId to { done(null) }
                    }
                }
            }
        }
        val cached = destination.cache.getJson(initialKey)
        if (cached != null) {
            io.execute {
                val reply = Reply(JSONObject(cached))
                main.post { receiveSlice(reply) }
            }
            return
        }
        wbRid = link.sendRich("workbookSlice", current, doc,
            fields = mapOf("sheet" to -1, "rowStart" to 0, "rowCount" to 150), done = ::receiveSlice)
        activePreviewRid = wbRid
    }

    private fun loadCanvas(
        page: Detail,
        link: Remote,
        current: Project,
        doc: Document,
        restoredCamera: CanvasCamera? = null,
    ) {
        fun mountBoard(board: CanvasBoard) {
            if (selected !== page || remote !== link) return
            activeCanvasBoard = board
            val reader = CanvasReader(
                context = this,
                initialBoard = board,
                actionsEnabled = true,
                onOpenFile = { targetDocId ->
                    val proj = project ?: current
                    val target = proj.files.find { it.id == targetDocId }
                    if (target != null) {
                        val savedCam = activeCanvasReader?.camera() ?: CanvasCamera()
                        canvasReturnStack.addLast(CanvasReturnEntry(doc.copy(version = board.version.takeIf { it > 0 } ?: doc.version), savedCam))
                        preview(target)
                    } else {
                        activeCanvasReader?.showStatus("Linked file isn’t available in this project.", error = true)
                    }
                },
                onOpenOnDesktop = { targetDocId ->
                    val proj = project ?: current
                    val target = proj.files.find { it.id == targetDocId } ?: Document(targetDocId, "", "note")
                    remote?.let { link -> link.whenIdle {
                        if (remote !== link) return@whenIdle
                        link.send("open", proj, target) { res ->
                            if (selected !== page) return@send
                            if (!res.optBoolean("ok") && res.optString("error") == "project_changed") {
                                handleProjectChanged()
                                return@send
                            }
                            activeCanvasReader?.showStatus(
                                if (res.optBoolean("ok")) "Opened on desktop" else "Couldn’t open on desktop.",
                                error = !res.optBoolean("ok"),
                            )
                        }
                    } }
                },
                onAddNote = { text, color ->
                    remote?.let { sendCanvasAction(page, it, current, doc, "addNote", text, color, null) }
                },
                onEditNote = { objId, text, color ->
                    remote?.let { sendCanvasAction(page, it, current, doc, "editNote", text, color, objId) }
                },
            )
            activeCanvasReader = reader
            page.showCanvas(reader)
            if (restoredCamera != null) {
                reader.setCamera(restoredCamera, animated = false)
            }
        }

        val cached = destination.cache.getCanvas(current.id, doc.id, doc.version)
        if (cached != null) {
            io.execute {
                val parsed = runCatching { parseCanvasBoardJson(cached) }.getOrNull()
                main.post {
                    if (selected !== page || remote !== link) return@post
                    if (parsed != null && parsed.ok) {
                        mountBoard(parsed)
                    } else {
                        destination.cache.invalidateDocument(current.id, doc.id)
                        loadCanvas(page, link, current, doc, restoredCamera)
                    }
                }
            }
            return
        }

        var reqRid = 0L
        reqRid = link.sendRich("canvas", current, doc) { reply ->
            if (activePreviewRid == reqRid) activePreviewRid = 0L
            if (selected !== page || remote !== link) return@sendRich
            val json = reply.json
            if (!json.optBoolean("ok")) {
                when (json.optString("error")) {
                    "project_changed" -> handleProjectChanged()
                    "denied" -> { files(); refresh() }
                    else -> page.show(json)
                }
                return@sendRich
            }
            val raw = json.toString()
            io.execute {
                val board = runCatching { parseCanvasBoardJson(raw) }.getOrNull()
                if (board != null && board.ok) {
                    val v = board.version.takeIf { it > 0 } ?: doc.version
                    destination.cache.putCanvas(current.id, doc.id, v, raw)
                    if (v != doc.version) destination.cache.putCanvas(current.id, doc.id, doc.version, raw)
                }
                main.post {
                    if (selected !== page || remote !== link) return@post
                    if (board == null || !board.ok) page.show(JSONObject())
                    else mountBoard(board)
                }
            }
        }
        activePreviewRid = reqRid
    }

    private fun reloadCanvasInPlace(
        page: Detail,
        link: Remote,
        current: Project,
        doc: Document,
        focusObjectId: String? = null,
        statusMessage: String = "",
    ) {
        link.whenIdle {
            if (selected !== page || remote !== link) return@whenIdle
            link.sendRich("canvas", current, doc) { reply ->
                if (selected !== page || remote !== link) return@sendRich
                val json = reply.json
                if (!json.optBoolean("ok")) {
                    if (json.optString("error") == "project_changed") handleProjectChanged()
                    return@sendRich
                }
                val raw = json.toString()
                io.execute {
                    val board = runCatching { parseCanvasBoardJson(raw) }.getOrNull()
                    if (board != null && board.ok) {
                        val v = board.version.takeIf { it > 0 } ?: doc.version
                        destination.cache.putCanvas(current.id, doc.id, v, raw)
                    }
                    main.post {
                        if (selected !== page || remote !== link || board == null || !board.ok) return@post
                        activeCanvasBoard = board
                        val reader = activeCanvasReader
                        if (reader != null) {
                            reader.updateBoard(board, preserveCamera = true, focusObjectId = focusObjectId)
                            if (statusMessage.isNotEmpty()) reader.showStatus(statusMessage)
                        }
                    }
                }
            }
        }
    }

    private fun sendCanvasAction(
        page: Detail,
        link: Remote,
        current: Project,
        doc: Document,
        kind: String,
        text: String,
        color: String,
        objectId: String?,
    ) {
        val boardVersion = activeCanvasBoard?.version?.takeIf { it > 0 } ?: doc.version
        activeCanvasReader?.showStatus(if (kind == "addNote") "Adding note…" else "Saving note…")
        val fields = linkedMapOf<String, Any>(
            "version" to boardVersion,
            "kind" to kind,
            "text" to text,
            "color" to color,
        )
        if (!objectId.isNullOrEmpty()) fields["objectId"] = objectId
        link.whenIdle {
            if (selected !== page || remote !== link) return@whenIdle
            link.sendRich("canvasAction", current, doc, fields = fields) { reply ->
                if (selected !== page || remote !== link) return@sendRich
                val json = reply.json
                if (json.optBoolean("ok")) {
                    destination.cache.invalidateDocument(current.id, doc.id)
                    val newVersion = json.optInt("version", boardVersion)
                    val newObjectId = if (kind == "addNote") json.optString("objectId").takeIf { it.isNotEmpty() } else null
                    reloadCanvasInPlace(
                        page = page,
                        link = link,
                        current = current,
                        doc = doc.copy(version = newVersion),
                        focusObjectId = newObjectId,
                    )
                    return@sendRich
                }
                when (json.optString("error")) {
                    "project_changed" -> handleProjectChanged()
                    "conflict" -> {
                        destination.cache.invalidateDocument(current.id, doc.id)
                        reloadCanvasInPlace(page, link, current, doc, statusMessage = "Canvas changed on desktop · Updated")
                    }
                    "denied", "read_only" -> activeCanvasReader?.showStatus("Read-only or access denied on desktop.", error = true)
                    "corrupt" -> activeCanvasReader?.showStatus("Canvas couldn’t be modified.", error = true)
                    else -> activeCanvasReader?.showStatus("Couldn’t save note. Check your desktop.", error = true)
                }
            }
        }
    }

    private fun open(doc: Document) {
        val current = project ?: return
        val link = remote ?: return
        val page = selected ?: return
        if (link.busy) return link.whenIdle {
            if (selected === page && remote === link) open(doc)
        }
        opening = true
        uncertain = false
        page.busy(true, "Opening on desktop…")
        link.send("open", current, doc) { result ->
            opening = false
            if (!result.optBoolean("ok") && result.optString("error") == "project_changed") {
                handleProjectChanged()
                return@send
            }
            val ok = result.optBoolean("ok")
            val message = if (ok) "Opened on desktop" else "Open wasn’t confirmed. Check your desktop."
            if (selected === page) page.busy(false, message, !ok) else library?.notice(message)
        }
    }
}
