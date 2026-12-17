package com.edzet.remote

import android.content.Context
import android.content.res.ColorStateList
import android.view.Gravity
import android.view.View
import android.widget.LinearLayout
import androidx.core.view.doOnAttach
import androidx.core.view.doOnDetach
import com.google.android.material.divider.MaterialDivider
import org.json.JSONObject
import com.google.android.material.R as M

internal class Screens(context: Context) : StudioUi(context) {
    fun welcome(error: String, scan: () -> Unit) = column().apply {
        addView(toolbar("Edzet Remote"), FULL, WRAP)
        scroll().apply {
            space(18)
            addView(icon(R.drawable.ic_devices, p.onTint, 80, p.tint, 19))
            space(24)
            label("Connect your desktop", M.style.TextAppearance_Material3_HeadlineLarge)
            space(12)
            label("Browse your files, preview a draft or open it on your computer.",
                M.style.TextAppearance_Material3_BodyLarge, p.muted)
            space(24)
            addView(card(column().apply {
                inset(18, 18, 18)
                guidance(R.drawable.ic_wifi, "Join the same Wi-Fi network as your computer.")
                space(18)
                guidance(R.drawable.ic_monitor, "In Edzet, go to Settings → Phone and choose Connect phone.")
            }), FULL, WRAP)
            space(18)
            if (error.isNotEmpty()) {
                label(error, color = p.danger).accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
                space(12)
            }
            addView(button("Scan QR code", R.drawable.ic_scan, click = scan), FULL, WRAP)
            space(16)
            guidance(R.drawable.ic_lock, "End-to-end encrypted. This phone remembers your desktop until you forget it.", true)
        }
    }

    private fun LinearLayout.guidance(symbol: Int, body: String, small: Boolean = false) {
        addView(row().apply {
            addView(icon(symbol, if (small) p.muted else p.accent, if (small) 18 else 24))
            addView(View(ctx), dp(14), 1)
            fill(text(body, if (small) M.style.TextAppearance_Material3_BodySmall else M.style.TextAppearance_Material3_BodyMedium,
                if (small) p.muted else p.ink))
        }, FULL, WRAP)
    }

    fun waiting(message: String, cancel: () -> Unit) = column().apply {
        addView(toolbar("Edzet Remote"), FULL, WRAP)
        progress()
        fill(column().apply {
            inset(24)
            gravity = Gravity.CENTER
            addView(icon(R.drawable.ic_monitor, p.onTint, 72, p.tint, 18))
            space(24)
            addView(text(message, M.style.TextAppearance_Material3_HeadlineSmall).apply {
                gravity = Gravity.CENTER
                textAlignment = View.TEXT_ALIGNMENT_CENTER
            })
            space(22)
            addView(button("Cancel", 0, M.attr.materialButtonOutlinedStyle, cancel))
        })
    }

    fun connection(pairing: Pairing, online: Boolean, connecting: Boolean, warning: String,
                   back: (() -> Unit)?, retry: () -> Unit, forget: () -> Unit) = column().apply {
        addView(toolbar("Desktop connection", back), FULL, WRAP)
        if (connecting) progress()
        scroll().apply {
            space(12)
            addView(icon(if (online || connecting) R.drawable.ic_monitor else R.drawable.ic_offline,
                p.onTint, 72, p.tint, 18))
            space(22)
            label("Edzet desktop", M.style.TextAppearance_Material3_HeadlineMedium)
            space(4)
            label(when {
                online -> "Connected"
                connecting -> "Reconnecting…"
                else -> "Offline · Retrying automatically"
            }, M.style.TextAppearance_Material3_TitleMedium, p.accent)
            space(24)
            addView(card(column().apply {
                inset(18, 18, 18)
                guidance(R.drawable.ic_folder, pairing.projectName)
                space(18)
                guidance(if (pairing.origin.startsWith("wss://")) R.drawable.ic_cloud else R.drawable.ic_wifi,
                    if (pairing.origin.startsWith("wss://")) "Internet relay" else "Local network")
                space(18)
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
            addView(button("Forget desktop", R.drawable.ic_forget, M.attr.materialButtonOutlinedStyle, forget), FULL, WRAP)
        }
    }

    fun confirmForget(back: () -> Unit, confirm: () -> Unit) = column().apply {
        addView(toolbar("Desktop connection", back), FULL, WRAP)
        scroll().apply {
            space(24)
            addView(icon(R.drawable.ic_forget, p.danger, 64, p.container, 16))
            space(24)
            label("Forget this desktop?", M.style.TextAppearance_Material3_HeadlineMedium)
            space(12)
            label("This removes the connection from this phone. You’ll need a new QR code to reconnect.",
                M.style.TextAppearance_Material3_BodyLarge, p.muted)
            space(12)
            label("To revoke access on your computer, choose Unpair in Edzet’s Phone settings.", color = p.muted)
            space(24)
            addView(button("Forget", 0, click = confirm).apply {
                backgroundTintList = ColorStateList.valueOf(p.danger)
            }, FULL, WRAP)
            space(8)
            addView(button("Cancel", 0, M.attr.materialButtonOutlinedStyle, back), FULL, WRAP)
        }
    }
}

internal class Detail(context: Context, private val doc: Document, private val project: Project,
                      private val back: () -> Unit, private val refresh: () -> Unit,
                      private val open: () -> Unit, chat: () -> Unit = {},
                      private val mode: String = "pages", switch: (String) -> Unit = {}) : StudioUi(context) {
    private val content = column()
    private val feedback = text("", M.style.TextAppearance_Material3_LabelLarge, p.accent)
    private val action = button("Open on desktop", R.drawable.ic_monitor, click = open)
    private val bar = toolbar(doc.title.ifBlank { project.name }, back).apply {
        if (doc.kind == "browser") {
            minimumHeight = dp(48)
            if (mode == "browser") action(R.drawable.tree_book_open, "Trail") { switch("preview") }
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
                val picker = com.google.android.material.dialog.MaterialAlertDialogBuilder(ctx)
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
        if (!doc.paged) addView(row().apply {
            inset(20, 6, 18)
            addView(fileIcon(doc.kind))
            fill(column().apply {
                setPadding(dp(14), 0, 0, 0)
                label(doc.title.ifBlank { "Untitled" }, M.style.TextAppearance_Material3_TitleLarge, lines = 2)
                space(3)
                label(doc.description(), M.style.TextAppearance_Material3_BodySmall, p.muted, 1)
            })
        }, FULL, WRAP)
        content.inset(16)
        fill(content)
        addView(MaterialDivider(ctx), FULL, WRAP)
        addView(column().apply {
            inset(20, 10, 12)
            feedback.apply {
                gravity = Gravity.CENTER
                textAlignment = View.TEXT_ALIGNMENT_CENTER
                accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
                visibility = View.GONE
                setPadding(0, 0, 0, dp(6))
            }
            addView(feedback, FULL, WRAP)
            addView(action, FULL, WRAP)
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
        content.inset(16)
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
        busy(false)
    }

    fun busy(value: Boolean, status: String = "", error: Boolean = false) {
        action.isEnabled = !value
        feedback.setTextColor(if (error) p.danger else p.accent)
        feedback.text = status
        feedback.visibility = if (status.isBlank()) View.GONE else View.VISIBLE
    }
}
