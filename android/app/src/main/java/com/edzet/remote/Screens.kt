package com.edzet.remote

import android.content.Context
import android.view.Gravity
import android.view.View
import android.widget.LinearLayout
import androidx.core.view.doOnAttach
import androidx.core.view.doOnDetach
import org.json.JSONObject

internal class Screens(context: Context) : StudioUi(context) {
    private val compact = ctx.resources.configuration.screenHeightDp <= 590
    private val stacked = ctx.resources.configuration.run { screenWidthDp / fontScale < 310 }
    private val access = "Anyone using this phone can browse, open, create and organize project files and folders, " +
        "read and manage chats, send prompts to desktop AI providers and control live Browser pages, " +
        "including sites where you’re signed in. AI tools can change existing files."

    private fun LinearLayout.copy(value: String, color: Int = p.muted) =
        label(value, color = color).apply {
            textSize = 13f
            setLineSpacing(0f, 1.25f)
        }

    private fun LinearLayout.notice(value: String) {
        if (value.isEmpty()) return
        copy(value, p.danger).accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
        space(12)
    }

    private fun LinearLayout.panel(content: LinearLayout.() -> Unit) {
        addView(column().apply {
            background = surface(p.paper, 12, p.line)
            elevation = dp(1).toFloat()
            if (compact) inset(12, 10, 10)
            else inset(18, 18, 18)
            content()
        }, FULL, WRAP)
    }

    private fun LinearLayout.intro(symbol: Int, title: String, description: String) {
        addView(row().apply {
            addView(icon(symbol, p.accent, 44, pad = 10).apply {
                background = surface(androidx.core.graphics.ColorUtils.setAlphaComponent(p.accentSolid, 26), 12)
            })
            addView(View(ctx), dp(12), 1)
            fill(column().apply {
                label(title, TypeScale.TitleLarge).apply {
                    textSize = 15f
                    letterSpacing = -.01f
                    isAccessibilityHeading = true
                }
                space(3)
                copy(description)
            })
            accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
        }, FULL, WRAP)
    }

    private fun LinearLayout.encryption() {
        space(if (compact) 8 else 16)
        addView(row().apply {
            addView(icon(R.drawable.pairing_lock, p.muted, 14))
            addView(View(ctx), dp(6), 1)
            fill(text("End-to-end encrypted", TypeScale.BodySmall, p.muted))
        }, FULL, WRAP)
    }

    private fun action(name: String, kind: ButtonKind, symbol: Int = 0,
                       danger: Boolean = false, enabled: Boolean = true, click: () -> Unit) =
        button(name, 0, kind, click).apply {
            layoutParams = LinearLayout.LayoutParams(WRAP, WRAP)
            isEnabled = enabled
            if (danger && kind == ButtonKind.Quiet) setTextColor(p.danger)
            if (danger && kind == ButtonKind.Primary) {
                setTextColor(android.graphics.Color.WHITE)
                val solid = if (p.dark) 0xffd9473d.toInt() else p.danger
                background = android.graphics.drawable.InsetDrawable(surface(solid, 8), 0, dp(6), 0, dp(6))
                setPadding(dp(12), dp(6), dp(12), dp(6))
            }
            if (symbol != 0) {
                val drawable = ctx.getDrawable(symbol)!!.mutate()
                drawable.setTint(currentTextColor)
                drawable.setBounds(0, 0, dp(15), dp(15))
                setCompoundDrawablesRelative(drawable, null, null, null)
                compoundDrawablePadding = dp(6)
            }
        }

    fun welcome(error: String, scan: () -> Unit) = column().apply {
        addView(toolbar("Edzet Remote"), FULL, WRAP)
        scroll().apply {
            notice(error)
            copy("Only scan your own code. $access")
            space(12)
            panel {
                intro(R.drawable.ic_devices, "Pair once with Edzet Remote",
                    "Your phone reconnects automatically while Edzet is running.")
                space(if (compact) 8 else 16)
                copy("On your desktop, open Settings → Phone. Choose Wi-Fi, Cloudflare, or Relay, then show the QR code.")
                space(8)
                addView(action("Scan QR code", ButtonKind.Primary, R.drawable.pairing_qr, click = scan))
            }
            encryption()
        }
    }

    fun scanFrame(camera: View, cancel: () -> Unit) = column().apply {
        addView(toolbar("Scan QR code", cancel), FULL, WRAP)
        copy("Center the code shown in Edzet on your computer. Only scan your own code.")
            .setPadding(dp(16), dp(8), dp(16), dp(12))
        camera.background = surface(android.graphics.Color.BLACK, 8)
        camera.clipToOutline = true
        addView(camera, LinearLayout.LayoutParams(FULL, 0, 1f).apply {
            setMargins(dp(12), 0, dp(12), dp(12))
        })
    }

    fun waiting(message: String, cancel: () -> Unit) = column().apply {
        addView(toolbar("Edzet Remote"), FULL, WRAP)
        progress()
        scroll().apply {
            panel {
                intro(R.drawable.ic_devices, message, "Keep Edzet running on your desktop.")
            }
            encryption()
            addView(action("Cancel pairing", ButtonKind.Secondary, click = cancel))
        }
    }

    private fun LinearLayout.divider() = addView(View(ctx).apply { setBackgroundColor(p.line) }, FULL, dp(1))

    private fun LinearLayout.property(symbol: Int, title: String, value: String, project: Boolean = false) {
        divider()
        val key = row().apply {
            addView(icon(symbol, p.muted, 15))
            addView(View(ctx), dp(8), 1)
            copy(title)
        }
        val detail = text(value, if (project) TypeScale.TitleLarge else TypeScale.BodyMedium).apply {
            textSize = 13f
            userText()
        }
        addView((if (stacked) column() else row()).apply {
            val padding = if (compact) 7 else 11
            inset(0, padding, padding)
            addView(key)
            if (stacked) {
                space(4)
                addView(detail, FULL, WRAP)
            } else {
                addView(View(ctx), dp(8), 1)
                fill(detail)
            }
        }, FULL, WRAP)
    }

    fun connection(pairing: Pairing, online: Boolean, connecting: Boolean, warning: String,
                   back: (() -> Unit)?, retry: () -> Unit, forget: () -> Unit,
                   activeProjectName: String = pairing.projectName,
                   retryAtMs: Long = 0L, failures: Int = 0, rescan: (() -> Unit)? = null) = column().apply {
        val transport = TransportKind.fromOrigin(pairing.origin)
        addView(toolbar("Desktop connection", back), FULL, WRAP)
        if (connecting) progress()
        scroll().apply {
            notice(warning)
            var statusCopy: android.widget.TextView? = null
            panel {
                val symbol = when {
                    online -> R.drawable.pairing_connected
                    connecting -> R.drawable.ic_devices
                    else -> R.drawable.ic_offline
                }
                val initialDesc = when {
                    online -> "Edzet Remote is connected to this computer."
                    connecting -> "Reconnecting…"
                    retryAtMs > 0L -> {
                        val secs = ((retryAtMs - android.os.SystemClock.elapsedRealtime() + 999L) / 1000L).coerceAtLeast(1L)
                        "Offline · Retrying in ${secs}s…"
                    }
                    else -> "Offline. Edzet will retry automatically. Your phone is still paired."
                }
                val headerRow = row().apply {
                    addView(icon(symbol, p.accent, 44, pad = 10).apply {
                        background = surface(androidx.core.graphics.ColorUtils.setAlphaComponent(p.accentSolid, 26), 12)
                    })
                    addView(View(ctx), dp(12), 1)
                    fill(column().apply {
                        label("Edzet desktop", TypeScale.TitleLarge).apply {
                            textSize = 15f
                            letterSpacing = -.01f
                            isAccessibilityHeading = true
                        }
                        space(3)
                        statusCopy = copy(initialDesc)
                    })
                    accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
                }
                addView(headerRow, FULL, WRAP)
                if (!online && !connecting && retryAtMs > 0L) {
                    val ticker = object : Runnable {
                        override fun run() {
                            val rem = retryAtMs - android.os.SystemClock.elapsedRealtime()
                            if (rem > 0L) {
                                val secs = ((rem + 999L) / 1000L).coerceAtLeast(1L)
                                statusCopy?.text = "Offline · Retrying in ${secs}s…"
                                headerRow.postDelayed(this, 1000L)
                            } else {
                                statusCopy?.text = "Reconnecting…"
                            }
                        }
                    }
                    headerRow.doOnAttach { headerRow.postDelayed(ticker, 1000L) }
                    headerRow.doOnDetach { headerRow.removeCallbacks(ticker) }
                }
                space(if (compact) 8 else 16)
                property(R.drawable.pairing_folder, "Active project", activeProjectName.ifBlank { "None open" }, project = true)
                property(if (transport != TransportKind.LOCAL_WIFI) R.drawable.pairing_globe else R.drawable.pairing_wifi,
                    "Connection", transport.label)
                divider()
                space(12)
                copy(access)
            }
            if (!online && pairing.ephemeral && failures >= 2) {
                space(if (compact) 8 else 12)
                if (rescan != null) addView(action("Scan new QR code", ButtonKind.Primary, click = rescan))
            }
            space(if (compact) 8 else 14)
            copy(if (pairing.ephemeral) "Ends when Edzet quits" else if (online) "Follows desktop project switches. Stays paired when you quit Edzet."
                else "Keep Edzet running on your desktop. If your network changed, you may need to pair again.")
            encryption()
            val actions = if (stacked) column() else row()
            actions.addView(action("Forget desktop", ButtonKind.Quiet, R.drawable.pairing_unlink, true, click = forget))
            if (!stacked) actions.addView(View(ctx), dp(8), 1)
            if (!online) actions.addView(action("Retry now", ButtonKind.Primary, enabled = !connecting, click = retry))
            else if (back != null) actions.addView(action("Done", ButtonKind.Primary, click = back))
            addView(actions, WRAP, WRAP)
        }
    }

    fun confirmForget(back: () -> Unit, confirm: () -> Unit) = column().apply {
        addView(toolbar("Desktop connection", back), FULL, WRAP)
        scroll().apply {
            panel {
                intro(R.drawable.pairing_unlink, "Forget this desktop?",
                    "This removes the connection from this phone. Pairing again requires a new code.")
                space(12)
                copy("To revoke access to projects, AI chat, and live Browser pages, choose Unpair in Edzet’s Phone settings.", p.ink)
            }
            space(8)
            addView((if (stacked) column() else row()).apply {
                addView(action("Cancel", ButtonKind.Secondary, click = back).apply {
                    doOnAttach { requestFocus() }
                })
                addView(View(ctx), dp(8), 1)
                addView(action("Forget", ButtonKind.Primary, danger = true, click = confirm))
            })
        }
    }
}

internal class Detail(context: Context, private val doc: Document, private val project: Project,
                      private val back: () -> Unit, private val refresh: () -> Unit,
                      private val open: () -> Unit, chat: () -> Unit = {},
                      private val mode: String = "pages", switch: (String) -> Unit = {}) : StudioUi(context) {
    private val content = column()
    private val feedback = text("", TypeScale.BodySmall, p.accent).apply {
        gravity = Gravity.CENTER
        textAlignment = View.TEXT_ALIGNMENT_CENTER
        accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
        setPadding(dp(8), dp(6), dp(8), dp(6))
        visibility = View.GONE
    }
    private var stale = false
    var available = false
        private set
    private var loadingText: android.widget.TextView? = null
    private val bar = ReaderTopBarView(ctx, doc.title.ifBlank { project.name }, doc.fileType,
        onBack = back, onQuickSwitch = { (ctx as? MainActivity)?.quickSwitch() },
        onRefresh = refresh, onOpenDesktop = open, onChat = chat, saved = false,
        symbol = if (mode == "design") R.drawable.ic_pen_tool else doc.fileSymbol,
        onLiveBrowser = if (doc.kind == "browser") ({ switch("browser") }) else null)
    private var reader: PageReader? = null
    private val modes = if (doc.paged) buildList {
        add("pages")
        if (doc.design) add("design")
        add("source")
        add("html")
    } else if (doc.kind == "presentation") listOf("pages", "slides") else emptyList()
    private val paginated = doc.paged && mode in listOf("pages", "design")
    private val modeBar = if (modes.isEmpty()) null else DocumentModeBarView(ctx,
        mode = if (mode == "preview" && doc.kind == "presentation") "slides" else mode,
        metric = doc.metric,
        onMode = { switch(if (it == "slides") "preview" else it) },
        onPageJump = if (paginated) ({ reader?.jump() }) else null, modes = modes)

    val view = column().apply {
        setBackgroundColor(p.canvas)
        if (mode != "browser") addView(bar, FULL, WRAP)
        fill(content)
        addView(feedback, FULL, WRAP)
        modeBar?.let { addView(it, FULL, WRAP) }
    }

    fun live(browser: View) {
        loadingText = null
        content.removeAllViews()
        content.inset(0)
        content.fill(browser)
    }

    fun showCanvas(reader: CanvasReader) {
        loadingText = null
        content.removeAllViews()
        content.inset(0)
        available = true
        content.fill(reader)
        busy(false)
    }

    fun loading(stage: String = "Loading preview…") {
        available = false
        stale = false
        reader = null
        busy(true)
        content.removeAllViews()
        content.inset(0)
        content.progress()
        val skeleton = if (mode == "canvas") skeletonCanvas(stage) else skeletonDocument(stage)
        content.fill(skeleton)
        loadingText = skeleton.findViewWithTag("skeleton_stage") as? android.widget.TextView
    }

    fun progressStatus(stage: String) {
        loadingText?.text = stage
    }

    private fun message(value: String): android.widget.TextView {
        val label = text(value, TypeScale.BodyMedium, p.muted).apply {
            textSize = 13f
            gravity = Gravity.CENTER
            textAlignment = View.TEXT_ALIGNMENT_CENTER
            accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
            setPadding(dp(16), 0, dp(16), 0)
        }
        content.fill(label)
        return label
    }

    fun read(file: android.os.ParcelFileDescriptor) {
        loadingText = null
        content.removeAllViews()
        content.inset(0)
        if (doc.kind == "presentation") {
            content.fill(DeckPager(ctx, descriptor = file, ready = { available = true; busy(false) },
                failed = { show(JSONObject()) }).view)
            return
        }
        val reader = PageReader(ctx, file, ready = {
            available = true
            busy(false)
        }) { show(JSONObject()) }
        mountReader(reader)
    }

    private fun mountReader(reader: PageReader, count: Int? = null) {
        this.reader = reader
        content.fill(reader)
        modeBar?.showMetric(count?.let { if (it == 1) "1 page" else "$it pages" } ?: "Go to page")
    }

    fun readProgressive(
        pageSizes: List<Pair<Int, Int>>,
        pageZeroBytes: ByteArray,
        getCachedPage: (Int) -> ByteArray?,
        fetchPage: (Int, (ByteArray?) -> Unit) -> Long,
        cancelRequest: (Long) -> Unit,
    ) {
        loadingText = null
        content.removeAllViews()
        content.inset(0)
        if (doc.kind == "presentation") {
            content.fill(DeckPager(ctx, count = pageSizes.size, first = pageZeroBytes, cached = getCachedPage,
                fetch = fetchPage, cancel = cancelRequest, ready = { available = true; busy(false) },
                failed = { show(JSONObject()) }).view)
            return
        }
        mountReader(PageReader(
            context = ctx,
            pageSizes = pageSizes,
            pageZeroBytes = pageZeroBytes,
            getCachedPage = getCachedPage,
            fetchPage = fetchPage,
            cancelRequest = cancelRequest,
            ready = {
                available = true
                busy(false)
            },
            failed = { show(JSONObject()) },
        ), pageSizes.size)
    }

    fun showWorkbookSlice(
        bundle: WorkbookSliceBundle,
        fetchSlice: (Int, Int, Int, (JSONObject?) -> Unit) -> Unit,
    ) {
        loadingText = null
        content.removeAllViews()
        content.inset(0)
        available = true
        content.fill(workbookSliceView(ctx, bundle, fetchSlice))
        busy(false)
    }

    fun show(reply: JSONObject) {
        reader = null
        modeBar?.showMetric(doc.metric)
        loadingText = null
        content.removeAllViews()
        content.inset(if (mode == "workbook" || mode == "html") 0 else 8)
        available = reply.optBoolean("ok")
        if (available) {
            content.fill(when (mode) {
                "html" -> htmlView(ctx, reply.getString("html")).also { reader ->
                    // doOnDetach runs immediately before fill attaches the reader.
                    reader.doOnAttach {
                        reader.doOnDetach {
                            android.os.Handler(ctx.mainLooper).post {
                                content.removeView(reader)
                                (reader as? android.webkit.WebView)?.destroy()
                            }
                        }
                    }
                }
                "workbook" -> workbookView(ctx, reply)
                else -> previewView(ctx, doc, reply)
            })
        } else {
            message(if (reply.optString("error") == "too_large") "This file is too large to preview."
                else "Preview unavailable for this file.")
        }
        busy(false)
    }

    fun busy(value: Boolean, status: String = "", error: Boolean = false) {
        val update = "New version saved · Refresh"
        if (status == update) stale = true
        bar.busy(value)
        bar.showStatus(available && !stale && doc.kind != "browser", stale)
        val notice = if (status == update) "" else status
        feedback.visibility = if (notice.isBlank()) View.GONE else View.VISIBLE
        feedback.setTextColor(if (error) p.danger else p.accent)
        feedback.text = notice
    }
}
