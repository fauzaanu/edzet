package com.edzet.remote

import android.content.Context
import android.widget.LinearLayout

internal fun StudioUi.historyAction(id: Int, label: String, action: () -> Unit, size: Int = 14) =
    icon(id, p.muted, size).apply {
        // Keep the glyph compact while making the whole cell tappable.
        layoutParams = LinearLayout.LayoutParams(dp(48), dp(48))
        val x = (dp(48) - dp(size)) / 2
        val y = (dp(48) - dp(size)) / 2
        setPadding(x, y, x, y)
        contentDescription = label
        tooltipText = label
        isFocusable = true
        foreground = feedback()
        setOnClickListener { action() }
    }

internal class HistoryHeader(
    context: Context,
    project: String,
    private val history: () -> Unit,
    private val fresh: () -> Unit,
    private val close: () -> Unit,
    private var contextIcon: Int = R.drawable.ic_folder,
    private var contextKind: String = "Project",
    private val follow: (() -> Unit)? = null,
) : StudioUi(context) {
    val view = column()
    private var title = "Chat"
    private var document = project
    private var count = 0
    private var provider = ""
    private var split = true
    private var available = true
    private var hasThread = true
    private var followAvailable = follow != null
    private var followEnabled = true
    private var active = false
    var onAgents: () -> Unit = history
    private var header = buildHeader()

    private fun buildHeader(): ChatTopHeaderView {
        view.removeAllViews()
        return ChatTopHeaderView(ctx, title, document, active, count, provider,
            onSwitch = { (ctx as? MainActivity)?.quickSwitch() },
            onAgents = { onAgents() }, onFollow = { follow?.invoke() },
            onHistory = history, onNewChat = fresh, onClose = if (split) close else null,
            contextIcon = contextIcon, contextKind = contextKind,
        ).also {
            it.actions(available, hasThread)
            it.following(followAvailable, followEnabled, active)
            view.addView(it, FULL, WRAP)
        }
    }

    fun split(value: Boolean) {
        if (value == split) return
        split = value
        header = buildHeader()
    }

    fun following(available: Boolean, enabled: Boolean, active: Boolean) {
        followAvailable = available
        followEnabled = enabled
        this.active = active
        header.following(available, enabled, active)
    }

    fun context(name: String) = context(name, contextIcon, contextKind)

    fun context(name: String, icon: Int, kind: String) {
        if (document == name && icon == contextIcon && kind == contextKind) return
        contextIcon = icon
        contextKind = kind
        document = name
        header = buildHeader()
    }

    fun runs(count: Int, background: Boolean, origin: String) =
        bind(if (count == 1 && !background && origin == "desktop") "Desktop" else "Chat", count, provider)

    fun bind(title: String, count: Int, provider: String) {
        if (this.title == title && this.count == count && this.provider == provider) return
        this.title = title
        this.count = count
        this.provider = provider
        header = buildHeader()
    }

    fun actions(available: Boolean, hasThread: Boolean) {
        this.available = available
        this.hasThread = hasThread
        header.actions(available, hasThread)
    }
}
