package com.edzet.remote

import android.Manifest
import android.content.pm.PackageManager
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.view.View
import android.widget.FrameLayout
import androidx.activity.OnBackPressedCallback
import androidx.appcompat.app.AppCompatActivity
import androidx.core.view.doOnDetach
import androidx.lifecycle.ViewModel
import androidx.lifecycle.ViewModelProvider
import com.google.zxing.BarcodeFormat
import com.journeyapps.barcodescanner.BarcodeView
import com.journeyapps.barcodescanner.CameraPreview
import com.journeyapps.barcodescanner.DefaultDecoderFactory
import java.util.concurrent.Executors
import org.json.JSONObject

// Activity recreation may retain the destination, but never persist chat text
// to the saved instance bundle or replay a command on the new connection.
internal class RemoteDestination : ViewModel() {
    var screen: Screen? = null
    var picking: ComposerDraft? = null
    class Screen(
        val pairing: ByteArray, val projectId: String, val documentId: String?,
        val mode: String?, val chat: ChatSnapshot?,
    )
}

private fun Pairing.identity(): ByteArray {
    val key = invitation().key
    return try { java.security.MessageDigest.getInstance("SHA-256").digest(key) }
    finally { key.fill(0) }
}

class MainActivity : AppCompatActivity() {
    private val destination by lazy { ViewModelProvider(this)[RemoteDestination::class.java] }
    private var documentId: String? = null
    private var previewMode: String? = null
    private val ui by lazy { Screens(this) }
    private val storage by lazy { PairingStore(applicationContext) }
    private lateinit var root: FrameLayout
    private val main = Handler(Looper.getMainLooper())
    private var generation = 0
    private var pairing: Pairing? = null
    private var remote: Remote? = null
    private var project: Project? = null
    private var scanner: BarcodeView? = null
    private var filter = Filter()
    private var library: Library? = null
    private var download: PageDownload? = null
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
    private val retry = Runnable { reconnect() }
    private var back: (() -> Unit)? = null
    private val navigation = object : OnBackPressedCallback(false) {
        override fun handleOnBackPressed() { back?.invoke() }
    }

    companion object {
        // Serialize key creation, file changes and reads across activity restarts.
        private val disk = Executors.newSingleThreadExecutor()
        private val reads = Executors.newSingleThreadExecutor()
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        onBackPressedDispatcher.addCallback(this, navigation)
        root = FrameLayout(this).apply {
            importantForAutofill = View.IMPORTANT_FOR_AUTOFILL_NO_EXCLUDE_DESCENDANTS
            if (Build.VERSION.SDK_INT >= 29) {
                importantForContentCapture = View.IMPORTANT_FOR_CONTENT_CAPTURE_NO_EXCLUDE_DESCENDANTS
            }
            if (Build.VERSION.SDK_INT >= 35) {
                setOnApplyWindowInsetsListener { view, insets ->
                    val safe = insets.getInsets(android.view.WindowInsets.Type.systemBars() or
                        android.view.WindowInsets.Type.ime() or android.view.WindowInsets.Type.displayCutout())
                    view.setPadding(safe.left, safe.top, safe.right, safe.bottom)
                    insets
                }
            }
        }
        setContentView(root)
    }

    override fun onStart() {
        super.onStart()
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
        uncertain = uncertain || opening
        rememberScreen()
        reset()
        root.removeAllViews()
        super.onStop()
    }

    private fun reset() {
        back = null
        navigation.isEnabled = false
        generation++
        main.removeCallbacks(retry)
        conversation?.close()
        conversation = null
        remote?.close()
        remote = null
        project = null
        download?.close()
        download = null
        selected = null
        library = null
        filter = Filter()
        pairing?.erase()
        pairing = null
        opening = false
        confirming = false
        failures = 0
        saving = false
        closeCamera()
    }

    private fun show(view: View, goBack: (() -> Unit)? = null) {
        back = goBack
        navigation.isEnabled = goBack != null
        root.removeAllViews()
        root.addView(view, FULL, FULL)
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
        connect(invitation)
    }

    private fun connect(invitation: Invitation) {
        val epoch = ++generation
        val connection = Remote(invitation) { if (generation == epoch) lost() }
        remote = connection
        connection.start { reply ->
            if (remote !== connection) return@start
            if (!reply.getBoolean("ok")) return@start lost()
            val next = reply.project()
            val saved = pairing
            if (saved != null) {
                if (next.id != saved.projectId) return@start lost()
                online(next)
                return@start
            }

            // Only a successful, authenticated list can authorize a new device.
            val resumeKey = runCatching { pairingKey(reply.getString("resumeKey")) }.getOrNull()
                ?: return@start welcome("Pairing failed. Request a fresh code on your computer.")
            val record = Pairing(invitation.endpoint.removeSuffix("/v1/phone"), next.id, next.name, resumeKey)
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
        project = next
        val screen = destination.screen
        destination.screen = null
        if (screen != null && screen.projectId == next.id && screen.pairing.contentEquals(pairing?.identity())) {
            val doc = next.files.find { it.id == screen.documentId }
            if (screen.documentId != null && doc == null) return files()
            val mode = if (screen.mode == "design" && doc?.design != true) "pages" else screen.mode
            if (screen.chat != null) return chat(doc, mode, screen.chat)
            if (doc != null && mode != null) return preview(doc, mode)
        }
        files()
    }

    private fun rememberScreen() {
        val saved = pairing ?: return
        val current = project ?: return
        if (selected == null && conversation == null) return
        destination.screen = RemoteDestination.Screen(saved.identity(), current.id, documentId,
            previewMode, conversation?.snapshot())
    }

    private fun lost() {
        rememberScreen()
        conversation?.close()
        conversation = null
        remote?.close()
        remote = null
        project = null
        library = null
        download?.close()
        download = null
        selected = null
        uncertain = uncertain || opening
        opening = false
        if (saving) return
        if (pairing == null) return welcome("Couldn’t reach or verify Edzet. Check your connection and scan a fresh code.")
        val delay = (1_000L shl failures.coerceAtMost(5)).coerceAtMost(30_000L)
        failures++
        main.removeCallbacks(retry)
        if (!confirming) {
            connection()
            main.postDelayed(retry, delay)
        }
    }

    private fun reconnect() {
        val saved = pairing ?: return
        if (confirming || remote != null) return
        main.removeCallbacks(retry)
        connection(connecting = true)
        // Reconnect always re-lists. A lost open acknowledgement is never replayed.
        connect(saved.invitation())
    }

    private fun connection(connecting: Boolean = false) {
        val saved = pairing ?: return
        library = null
        val online = project != null
        val back = if (online) ::files else null
        show(ui.connection(saved, online, connecting,
            if (uncertain) "Open wasn’t confirmed. Check your desktop." else "",
            back, ::reconnect, ::confirmForget), back)
    }

    private fun confirmForget() {
        main.removeCallbacks(retry)
        confirming = true
        if (project == null) {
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
        download?.close()
        download = null
        selected = null
        documentId = null
        previewMode = null
        val list = Library(this, current, filter, { preview(it) }, ::refresh, { connection() },
            { chat(null) }, ::sidebarAction)
        remote?.let(list::watchSidebar)
        library = list
        show(list.view())
        if (uncertain) list.notice("Open wasn’t confirmed. Check your desktop.")
        if (opening) list.notice("Opening on desktop…")
    }

    private fun refresh() = reload(null, null)

    private fun reload(returnTo: Document?, mode: String?) {
        val current = project ?: return
        val link = remote ?: return
        val detail = selected
        val list = library
        fun active() = remote === link && (list != null && library === list || detail != null && selected === detail)
        link.whenIdle {
            if (!active()) return@whenIdle
            link.send("list", current, null) { result ->
                if (!active()) return@send
                if (!result.optBoolean("ok")) return@send lost()
                val updated = result.project()
                if (updated.id != current.id) return@send lost()
                val file = updated.files.find { it.id == current.activeId }
                val next = updated.copy(activeId = file?.id.orEmpty())
                project = next
                if (list != null) list.replace(next)
                else if (file != null && file.id == returnTo?.id && mode != null) {
                    preview(file, if (mode == "design" && !file.design) "pages" else mode)
                } else files()
            }
        }
    }

    private fun chat(doc: Document?, mode: String? = null, resume: ChatSnapshot? = null) {
        val current = project ?: return
        val link = remote ?: return
        download?.close()
        download = null
        library = null
        selected = null
        documentId = doc?.id
        previewMode = mode
        fun leave() {
            conversation?.close()
            conversation = null
            // Re-list even if the last mutation completed after Chat closed.
            if (doc != null && mode != null) preview(doc, mode, relist = true)
            else {
                files()
                refresh()
            }
        }
        val screen = ChatScreen(this, link, current, doc, ::leave, {})
        conversation = screen
        show(screen.view(resume), ::leave)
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
                    return@send refresh()
                }
                list.notice(when (reply.optString("error")) {
                    "conflict" -> {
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
        doc.paged && doc.design -> "design"
        doc.paged || doc.kind == "presentation" -> "pages"
        doc.kind == "spreadsheet" -> "workbook"
        else -> "preview"
    }, relist: Boolean = false) {
        val current = project ?: return
        val link = remote ?: return
        download?.close()
        download = null
        documentId = doc.id
        previewMode = mode
        library = null
        project = current.copy(activeId = doc.id)
        val page = Detail(this, doc, current, ::files, { preview(doc, mode, relist = true) }, { open(doc) },
            { chat(doc, mode) }, mode, { preview(doc, it) })
        selected = page
        if (mode == "browser" && !relist) page.live(browserView(this, link, current, doc))
        else page.loading()
        show(page.view, ::files)
        if (relist) return reload(doc, mode)
        if (mode == "browser") return
        if (doc.kind != "browser") watchPreview(page, link, current, doc)
        link.whenIdle {
            if (selected === page && remote === link) loadPreview(page, link, current, doc, mode)
        }
    }

    // Keep the current page and zoom while someone saves on desktop.
    // Chat and explicit refresh re-list before opening the new version.
    private fun watchPreview(page: Detail, link: Remote, current: Project, doc: Document) {
        val check = object : Runnable {
            override fun run() {
                if (selected !== page || remote !== link) return
                page.view.postDelayed(this, if (link.relay) 12000 else 6000)
                if (link.busy || !page.view.isShown || download != null) return
                link.send("list", current, null) { result ->
                    if (selected !== page || remote !== link) return@send
                    if (!result.optBoolean("ok")) return@send lost()
                    val latest = result.project()
                    if (latest.id != current.id) return@send lost()
                    val file = latest.files.find { it.id == doc.id }
                    if (file == null) {
                        project = latest
                        files()
                        library?.notice("This file is no longer available.")
                    } else if (file.version != doc.version || file.updatedAt != doc.updatedAt) {
                        page.busy(false, "New version saved · Refresh")
                    }
                }
            }
        }
        page.view.postDelayed(check, 6000)
        page.view.doOnDetach { page.view.removeCallbacks(check) }
    }

    private fun loadPreview(page: Detail, link: Remote, current: Project, doc: Document, mode: String) {
        if (mode == "pages" || mode == "design") {
            val transfer = PageDownload(cacheDir, current.id, doc.id)
            download = transfer
            fun request() {
                if (download !== transfer) return
                link.send(if (transfer.offset == 0) mode else "chunk", current, doc,
                    transfer.offset, transfer.version) { reply ->
                    if (download !== transfer) return@send
                    if (!reply.optBoolean("ok")) {
                        transfer.close()
                        download = null
                        if (reply.optString("error") == "denied") { files(); refresh() }
                        else page.show(reply)
                        return@send
                    }
                    val file = try { transfer.append(reply) } catch (_: Exception) {
                        transfer.close()
                        download = null
                        page.show(org.json.JSONObject())
                        return@send
                    }
                    if (file != null) {
                        download = null
                        page.read(file)
                    } else {
                        // Keep relay traffic under its 8 MiB/s encrypted frame budget.
                        main.postDelayed({ request() }, if (link.relay) 100L else 0L)
                    }
                }
            }
            request()
            return
        }
        if (mode == "workbook") {
            downloadWorkbook(link, current, doc, main, disk, { selected === page && remote === link }) { reply ->
                if (reply.optString("error") == "denied") { files(); refresh() } else page.show(reply)
            }
            return
        }
        link.send(mode, current, doc) { reply ->
            if (selected !== page) return@send
            if (reply.optString("error") == "denied") { files(); return@send refresh() }
            if (mode == "source" && reply.optBoolean("ok")) {
                disk.execute {
                    val parsed = runCatching { parseEdzetMarkdown(reply.getString("body"), reply.optString("layout")) }
                        .getOrElse { JSONObject() }
                    main.post { if (selected === page) page.show(parsed) }
                }
            } else page.show(reply)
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
            val ok = result.optBoolean("ok")
            val message = if (ok) "Opened on desktop" else "Open wasn’t confirmed. Check your desktop."
            if (selected === page) page.busy(false, message, !ok) else library?.notice(message)
        }
    }
}
