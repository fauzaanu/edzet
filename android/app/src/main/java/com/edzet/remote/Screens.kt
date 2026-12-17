package com.edzet.remote

import android.content.Context
import android.content.res.ColorStateList
import android.view.Gravity
import android.view.View
import android.widget.LinearLayout
import androidx.core.view.doOnAttach
import androidx.core.view.doOnDetach
import org.json.JSONObject

internal class Screens(context: Context) : StudioUi(context) {
    fun welcome(error: String, scan: () -> Unit) = column().apply {
        addView(toolbar("Edzet Remote"), FULL, WRAP)
        scroll().apply {
            space(12)
            addView(icon(R.drawable.ic_devices, p.onTint, 52, p.tint, 12))
            space(16)
            label("Connect your desktop", TypeScale.HeadlineLarge)
            space(12)
            label("Review saved files and use Chat to work on your desktop.",
                TypeScale.BodyLarge, p.muted)
            space(16)
            addView(card(column().apply {
                inset(14, 14, 14)
                guidance(R.drawable.ic_wifi, "Join the same Wi-Fi network or choose Internet relay on your desktop.")
                space(12)
                guidance(R.drawable.ic_monitor, "In Edzet, go to Settings → Phone and choose Connect phone.")
            }), FULL, WRAP)
            space(12)
            if (error.isNotEmpty()) {
                label(error, color = p.danger).accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
                space(12)
            }
            addView(button("Scan QR code", R.drawable.ic_scan, click = scan), FULL, WRAP)
            space(16)
            guidance(R.drawable.ic_lock, "Only scan your own code. Pairing allows Chat, file changes and control of signed-in browser pages. The connection is end-to-end encrypted.", true)
        }
    }

    private fun LinearLayout.guidance(symbol: Int, body: String, small: Boolean = false) {
        addView(row().apply {
            addView(icon(symbol, if (small) p.muted else p.accent, if (small) 18 else 24))
            addView(View(ctx), dp(14), 1)
            fill(text(body, if (small) TypeScale.BodySmall else TypeScale.BodyMedium,
                if (small) p.muted else p.ink))
        }, FULL, WRAP)
    }

    fun scanFrame(camera: View, cancel: () -> Unit) = column().apply {
        addView(toolbar("Scan QR code", cancel), FULL, WRAP)
        label("Center the code shown in Edzet on your computer.", color = p.muted)
            .setPadding(dp(16), dp(8), dp(16), dp(12))
        camera.background = surface(android.graphics.Color.BLACK, 12)
        camera.clipToOutline = true
        addView(camera, LinearLayout.LayoutParams(FULL, 0, 1f).apply {
            setMargins(dp(12), 0, dp(12), dp(12))
        })
    }

    fun waiting(message: String, cancel: () -> Unit) = column().apply {
        addView(toolbar("Edzet Remote"), FULL, WRAP)
        progress()
        fill(column().apply {
            inset(24)
            gravity = Gravity.CENTER
            addView(icon(R.drawable.ic_monitor, p.onTint, 48, p.tint, 11))
            space(16)
            addView(text(message, TypeScale.HeadlineSmall).apply {
                gravity = Gravity.CENTER
                textAlignment = View.TEXT_ALIGNMENT_CENTER
            })
            space(12)
            addView(button("Cancel", 0, ButtonKind.Secondary, cancel))
        })
    }

    fun connection(pairing: Pairing, online: Boolean, connecting: Boolean, warning: String,
                   back: (() -> Unit)?, retry: () -> Unit, forget: () -> Unit) = column().apply {
        addView(toolbar("Desktop connection", back), FULL, WRAP)
        if (connecting) progress()
        scroll().apply {
            space(12)
            addView(icon(if (online || connecting) R.drawable.ic_monitor else R.drawable.ic_offline,
                p.onTint, 48, p.tint, 11))
            space(12)
            label("Edzet desktop", TypeScale.HeadlineMedium)
            space(4)
            label(when {
                online -> "Connected"
                connecting -> "Reconnecting…"
                else -> "Offline · Retrying automatically"
            }, TypeScale.TitleMedium, p.accent)
            space(16)
            addView(card(column().apply {
                inset(14, 14, 14)
                guidance(R.drawable.ic_folder, pairing.projectName)
                space(12)
                guidance(if (pairing.origin.startsWith("wss://")) R.drawable.ic_cloud else R.drawable.ic_wifi,
                    if (pairing.origin.startsWith("wss://")) "Internet relay" else "Local network")
                space(12)
                guidance(R.drawable.ic_lock, "End-to-end encrypted")
            }), FULL, WRAP)
            space(20)
            if (warning.isNotEmpty()) {
                label(warning, color = p.danger)
                space(12)
            }
            if (!online) {
                label("Keep Edzet running with this project open. If your network changed, you may need to pair again.", color = p.muted)
                space(14)
                addView(button("Retry now", R.drawable.ic_refresh, click = retry).apply { isEnabled = !connecting }, FULL, WRAP)
                space(8)
            }
            addView(button("Forget desktop", R.drawable.ic_forget, ButtonKind.Secondary, forget), FULL, WRAP)
        }
    }

    fun confirmForget(back: () -> Unit, confirm: () -> Unit) = column().apply {
        addView(toolbar("Desktop connection", back), FULL, WRAP)
        scroll().apply {
            space(16)
            addView(icon(R.drawable.ic_forget, p.danger, 48, p.container, 11))
            space(16)
            label("Forget this desktop?", TypeScale.HeadlineMedium)
            space(12)
            label("This removes the connection from this phone. You’ll need a new QR code to reconnect.",
                TypeScale.BodyLarge, p.muted)
            space(12)
            label("To revoke access on your computer, choose Unpair in Edzet’s Phone settings.", color = p.muted)
            space(16)
            addView(button("Forget", 0, click = confirm).apply {
                backgroundTintList = ColorStateList.valueOf(p.danger)
            }, FULL, WRAP)
            space(8)
            addView(button("Cancel", 0, ButtonKind.Secondary, back), FULL, WRAP)
        }
    }
}

internal class Detail(context: Context, private val doc: Document, private val project: Project,
                      private val back: () -> Unit, private val refresh: () -> Unit,
                      private val open: () -> Unit, chat: () -> Unit = {},
                      private val mode: String = "pages", switch: (String) -> Unit = {}) : StudioUi(context) {
    private val content = column()
    private val feedback = text("", TypeScale.LabelLarge, p.accent)
    private val action = button("Open on desktop", R.drawable.ic_monitor, click = open)
    private val bar = toolbar(doc.title.ifBlank { project.name }, back).apply {
        if (doc.kind == "browser") {
            minimumHeight = dp(48)
            if (mode == "browser") action(R.drawable.tree_book_open, "Browser Trail") { switch("preview") }
            else action(R.drawable.tree_globe, "Live browser") { switch("browser") }
        } else action(R.drawable.ic_refresh, "Refresh", refresh)
        action(R.drawable.tree_message_square, "Chat", chat)
        if (doc.paged || doc.kind == "presentation") {
            val options = linkedMapOf("pages" to "Pages")
            if (doc.design) options["design"] = "HTML Design"
            if (doc.paged) {
                options["html"] = "HTML"
                options["source"] = "Markdown"
            } else options["preview"] = "Slides"
            action(R.drawable.tree_book_open, "Preview mode") {
                val picker = androidx.appcompat.app.AlertDialog.Builder(ctx)
                    .setTitle("Preview mode")
                    .setSingleChoiceItems(options.values.toTypedArray(), options.keys.indexOf(mode)) { dialog, index ->
                        dialog.dismiss()
                        if (isAttachedToWindow) switch(options.keys.elementAt(index))
                    }.show()
                doOnDetach { picker.dismiss() }
            }
        }
    }

    val view = column().apply {
        addView(bar, FULL, if (doc.kind == "browser") dp(48) else WRAP)
        if (doc.kind == "browser") {
            fill(content)
            return@apply
        }
        fill(content)
        addView(View(ctx).apply { setBackgroundColor(p.line) }, FULL, dp(1))
        addView(row().apply {
            inset(10)
            feedback.apply {
                gravity = Gravity.CENTER
                textAlignment = View.TEXT_ALIGNMENT_CENTER
                accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
                textSize = 12f
            }
            fill(feedback)
            addView(action, WRAP, WRAP)
        }, FULL, WRAP)
    }

    fun live(browser: View) {
        content.removeAllViews()
        content.inset(0)
        content.fill(browser)
    }

    fun loading() {
        busy(true)
        content.removeAllViews()
        content.inset(12)
        content.progress()
        content.space(12)
        content.label("Loading preview…", color = p.muted)
    }

    fun read(file: android.os.ParcelFileDescriptor) {
        content.removeAllViews()
        content.inset(0)
        content.fill(PageReader(ctx, file) { show(JSONObject()) })
        busy(false)
    }

    fun show(reply: JSONObject) {
        content.removeAllViews()
        content.inset(if (mode == "workbook" || mode == "html") 0 else 8)
        if (reply.optBoolean("ok")) {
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
            content.label(if (reply.optString("error") == "too_large") "This file is too large to preview."
                else "Preview unavailable for this file.", color = p.muted)
        }
        if (reply.optBoolean("ok")) busy(false) else busy(false, "Preview unavailable", true)
    }

    fun busy(value: Boolean, status: String = "", error: Boolean = false) {
        action.isEnabled = !value
        feedback.setTextColor(if (error) p.danger else if (status.isBlank()) p.muted else p.accent)
        feedback.text = status.ifBlank { if (value) "Loading…" else "Saved preview" }
    }
}
