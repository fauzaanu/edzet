package com.edzet.remote

import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Rect
import android.graphics.Typeface
import android.graphics.drawable.ColorDrawable
import android.graphics.drawable.GradientDrawable
import android.net.Uri
import android.os.Build
import android.text.TextUtils
import android.view.Gravity
import android.view.HapticFeedbackConstants
import android.view.View
import android.view.WindowManager
import android.widget.EditText
import android.widget.FrameLayout
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import android.widget.Toast
import androidx.appcompat.app.AlertDialog
import androidx.core.graphics.ColorUtils
import androidx.core.widget.doAfterTextChanged
import com.caverock.androidsvg.SVG
import kotlin.math.roundToInt

internal class CanvasReader(
    context: Context,
    initialBoard: CanvasBoard,
    private val actionsEnabled: Boolean,
    private val onOpenFile: (docId: String) -> Unit,
    private val onOpenOnDesktop: ((docId: String) -> Unit)? = null,
    private val onAddNote: (text: String, color: String) -> Unit = { _, _ -> },
    private val onEditNote: (objectId: String, text: String, color: String) -> Unit = { _, _, _ -> },
) : FrameLayout(context) {

    private val ui = StudioUi(context)
    private var board: CanvasBoard = initialBoard
    private val canvasView = CanvasView(context)
    private var activeDialog: AlertDialog? = null

    private val banner = ui.text("", TypeScale.BodySmall, ui.p.ink).apply {
        gravity = Gravity.CENTER
        textAlignment = TEXT_ALIGNMENT_CENTER
        setPadding(ui.dp(12), ui.dp(6), ui.dp(12), ui.dp(6))
        visibility = GONE
    }

    private val emptyState = ui.column().apply {
        gravity = Gravity.CENTER
        setPadding(ui.dp(24), ui.dp(24), ui.dp(24), ui.dp(24))
        visibility = GONE
    }

    private val zoomReadout = ui.text("100%", TypeScale.LabelLarge, ui.p.ink, lines = 1).apply {
        gravity = Gravity.CENTER
        minWidth = ui.dp(46)
        minHeight = ui.dp(36)
        setPadding(ui.dp(6), 0, ui.dp(6), 0)
        fontFeatureSettings = "tnum"
        contentDescription = "Zoom level, tap to reset to 100%"
        tooltipText = "Reset zoom to 100%"
        foreground = ui.feedback()
        setOnClickListener {
            performHapticFeedback(HapticFeedbackConstants.CLOCK_TICK)
            canvasView.zoomTo(1f, animated = true)
        }
    }

    private val addNoteBtn: TextView
    private val toolbarPill: LinearLayout

    val isGesturing: Boolean get() = canvasView.isGesturing
    fun camera(): CanvasCamera = canvasView.camera()
    fun setCamera(cam: CanvasCamera, animated: Boolean = false) = canvasView.setCamera(cam, animated)

    init {
        setBackgroundColor(canvasThemeColors(ui.p.dark).background)
        addView(canvasView, LayoutParams(FULL, FULL))
        addView(emptyState, LayoutParams(WRAP, WRAP, Gravity.CENTER))

        val pillFill = if (ui.p.dark) 0xe21f2228.toInt() else 0xeeffffff.toInt()
        val pillBorder = if (ui.p.dark) 0x38e8eeff else 0x24101828
        banner.background = GradientDrawable().apply {
            setColor(pillFill)
            cornerRadius = ui.dp(14).toFloat()
            setStroke(ui.dp(1), pillBorder)
        }
        banner.elevation = ui.dp(4).toFloat()
        addView(banner, LayoutParams(WRAP, WRAP, Gravity.TOP or Gravity.CENTER_HORIZONTAL).apply {
            topMargin = ui.dp(10)
            leftMargin = ui.dp(16)
            rightMargin = ui.dp(16)
        })

        // Floating translucent bottom pill toolbar
        toolbarPill = ui.row().apply {
            gravity = Gravity.CENTER_VERTICAL
            setPadding(ui.dp(6), ui.dp(4), ui.dp(6), ui.dp(4))
            background = GradientDrawable().apply {
                setColor(pillFill)
                cornerRadius = ui.dp(24).toFloat()
                setStroke(ui.dp(1), pillBorder)
            }
            elevation = ui.dp(6).toFloat()
        }

        fun pillLabelBtn(label: String, desc: String, bold: Boolean = false, accent: Boolean = false, click: () -> Unit): TextView {
            return ui.text(label, TypeScale.LabelLarge, if (accent) ui.p.accent else ui.p.ink, lines = 1).apply {
                if (bold) typeface = Typeface.create(Typeface.DEFAULT, 600, false)
                gravity = Gravity.CENTER
                minWidth = ui.dp(36)
                minHeight = ui.dp(36)
                setPadding(ui.dp(9), 0, ui.dp(9), 0)
                contentDescription = desc
                tooltipText = desc
                foreground = ui.feedback()
                setOnClickListener {
                    performHapticFeedback(HapticFeedbackConstants.CLOCK_TICK)
                    click()
                }
            }
        }

        fun pillDivider(): View = View(context).apply {
            setBackgroundColor(ui.p.line)
            layoutParams = LinearLayout.LayoutParams(ui.dp(1), ui.dp(18)).apply {
                marginStart = ui.dp(2)
                marginEnd = ui.dp(2)
            }
        }

        toolbarPill.addView(pillLabelBtn("Fit", "Fit canvas to view", bold = true) {
            canvasView.fitToContent(animated = true)
        })
        toolbarPill.addView(pillDivider())
        toolbarPill.addView(pillLabelBtn("−", "Zoom out", bold = true) {
            canvasView.zoomBy(1f / 1.25f, animated = true)
        })
        toolbarPill.addView(zoomReadout)
        toolbarPill.addView(pillLabelBtn("+", "Zoom in", bold = true) {
            canvasView.zoomBy(1.25f, animated = true)
        })
        toolbarPill.addView(pillDivider())
        toolbarPill.addView(ui.icon(R.drawable.tree_list_filter, ui.p.ink, 36, pad = 9).apply {
            contentDescription = "Canvas outline"
            tooltipText = "Outline"
            foreground = ui.feedback()
            setOnClickListener {
                performHapticFeedback(HapticFeedbackConstants.CLOCK_TICK)
                showOutlineDialog()
            }
        })

        addNoteBtn = pillLabelBtn("+ Note", "Add sticky note", bold = true, accent = true) {
            showNoteEditorDialog(existing = null)
        }.apply {
            background = ui.surface(ui.p.tint, 16)
            layoutParams = LinearLayout.LayoutParams(WRAP, ui.dp(34)).apply { marginStart = ui.dp(4) }
        }
        toolbarPill.addView(addNoteBtn)

        toolbarPill.addOnLayoutChangeListener { view, _, _, _, _, _, _, _, _ ->
            if (Build.VERSION.SDK_INT >= 29) {
                view.systemGestureExclusionRects = listOf(Rect(0, 0, view.width, view.height))
            }
        }

        addView(toolbarPill, LayoutParams(WRAP, WRAP, Gravity.BOTTOM or Gravity.CENTER_HORIZONTAL).apply {
            bottomMargin = ui.dp(14)
            leftMargin = ui.dp(12)
            rightMargin = ui.dp(12)
        })

        canvasView.onCameraChanged = { cam ->
            val pct = (cam.zoom * 100f).roundToInt().coerceIn(1, 999)
            zoomReadout.text = "$pct%"
        }
        canvasView.onObjectTap = ::handleObjectTap

        bindBoard(initialBoard, preserveCamera = false)
    }

    fun updateBoard(next: CanvasBoard, preserveCamera: Boolean = true, focusObjectId: String? = null) {
        bindBoard(next, preserveCamera = preserveCamera)
        if (!focusObjectId.isNullOrEmpty()) {
            canvasView.post { canvasView.focusObject(focusObjectId, animated = true) }
        }
    }

    fun showStatus(message: String, error: Boolean = false) {
        if (message.isBlank()) {
            updateBannerFromBoard()
            return
        }
        banner.visibility = VISIBLE
        banner.setTextColor(if (error) ui.p.danger else ui.p.accent)
        banner.text = message
    }

    private fun canEdit(): Boolean = actionsEnabled && !board.readOnly && !board.corrupt

    private fun bindBoard(next: CanvasBoard, preserveCamera: Boolean) {
        board = next
        canvasView.setBoard(next, preserveCamera = preserveCamera)
        addNoteBtn.visibility = if (canEdit()) VISIBLE else GONE
        updateBannerFromBoard()
        rebuildEmptyState()
    }

    private fun updateBannerFromBoard() {
        val msg = when {
            board.corrupt -> "This canvas file couldn’t be fully read."
            board.readOnly -> board.readOnlyReason.ifBlank { "Read-only canvas" }
            board.truncated -> "Showing partial canvas (${board.objects.size} objects)"
            else -> ""
        }
        if (msg.isEmpty()) {
            banner.visibility = GONE
        } else {
            banner.visibility = VISIBLE
            banner.setTextColor(if (board.corrupt) ui.p.danger else ui.p.muted)
            banner.text = msg
        }
    }

    private fun rebuildEmptyState() {
        emptyState.removeAllViews()
        if (board.objects.isNotEmpty() || board.corrupt) {
            emptyState.visibility = GONE
            return
        }
        emptyState.visibility = VISIBLE
        emptyState.addView(ui.icon(R.drawable.tree_canvas, ui.p.muted, 32))
        emptyState.addView(View(context), 1, ui.dp(10))
        emptyState.addView(ui.text("Empty canvas", TypeScale.TitleMedium, ui.p.ink).apply {
            gravity = Gravity.CENTER
            textAlignment = TEXT_ALIGNMENT_CENTER
        }, WRAP, WRAP)
        emptyState.addView(View(context), 1, ui.dp(4))
        emptyState.addView(ui.text(
            if (canEdit()) "Tap + Note below to add your first note." else "Add notes or cards on your desktop.",
            TypeScale.BodySmall, ui.p.muted,
        ).apply {
            gravity = Gravity.CENTER
            textAlignment = TEXT_ALIGNMENT_CENTER
        }, WRAP, WRAP)
    }

    private fun handleObjectTap(obj: CanvasObject) {
        when (obj.type) {
            "card" -> handleCardTap(obj)
            "note", "text" -> showNoteReaderDialog(obj)
            "frame" -> {
                if (obj.description.isNotBlank() || obj.title.isNotBlank()) {
                    canvasView.focusObject(obj.id, animated = true)
                }
            }
            "shape" -> {
                val caption = obj.label.ifBlank { obj.text }
                if (caption.isNotBlank()) showNoteReaderDialog(obj)
            }
        }
    }

    private fun handleCardTap(obj: CanvasObject) {
        val url = obj.url.trim()
        val docId = obj.docId.trim()
        val isLinkCard = docId.isEmpty() && url.isNotEmpty()
        if (isLinkCard) {
            if (!isSafeCanvasUrl(url)) {
                Toast.makeText(context, "Unsupported link protocol.", Toast.LENGTH_SHORT).show()
                return
            }
            showLinkCardDialog(obj, url)
            return
        }
        if (docId.isNotEmpty()) {
            showFileCardDialog(obj, docId)
            return
        }
        // Fallback info sheet for media / broken card
        showNoteReaderDialog(obj)
    }

    private fun openExternalUrl(url: String) {
        if (!isSafeCanvasUrl(url)) {
            Toast.makeText(context, "Unsupported link.", Toast.LENGTH_SHORT).show()
            return
        }
        try {
            context.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(url)))
        } catch (_: ActivityNotFoundException) {
            Toast.makeText(context, "No app available to open this link.", Toast.LENGTH_SHORT).show()
        }
    }

    private fun showLinkCardDialog(obj: CanvasObject, url: String) = with(ui) {
        val panel = column().apply {
            inset(18, 16, 16)
            background = surface(p.elevated, 16, p.line)
            addView(text("EXTERNAL LINK", TypeScale.LabelLarge, resolveCanvasCardAccent("url", "", p.dark), 1), FULL, WRAP)
            space(4)
            addView(text(obj.primaryTitle(), TypeScale.TitleMedium, p.ink, 2), FULL, WRAP)
            space(4)
            addView(text(url, TypeScale.BodySmall, p.muted, 3), FULL, WRAP)
            val excerpt = obj.card?.excerpt.orEmpty().ifBlank { obj.description }
            if (excerpt.isNotBlank()) {
                space(8)
                addView(text(excerpt, TypeScale.BodySmall, p.ink, 5), FULL, WRAP)
            }
            space(14)
            addView(row().apply {
                gravity = Gravity.END
                addView(button("Cancel", 0, ButtonKind.Quiet) { activeDialog?.dismiss() })
                addView(View(ctx), dp(8), 1)
                addView(button("Open link", R.drawable.tree_globe, ButtonKind.Primary) {
                    activeDialog?.dismiss()
                    openExternalUrl(url)
                })
            }, FULL, WRAP)
        }
        showSheetDialog(panel)
    }

    private fun showFileCardDialog(obj: CanvasObject, docId: String) = with(ui) {
        val info = obj.card
        val kind = obj.cardKind.ifBlank { info?.fileKind.orEmpty() }
        val accent = resolveCanvasCardAccent(obj.cardKind, info?.fileKind.orEmpty(), p.dark)
        val isChart = info?.isChart == true
        val badgeText = when {
            isChart && !info?.chartType.isNullOrBlank() -> "${info!!.chartType.uppercase()} CHART"
            isChart -> "CHART"
            else -> kind.ifBlank { "FILE" }.uppercase()
        }
        val chartSvg = info?.chartSvg.orEmpty().takeIf { it.isNotBlank() }?.let { raw ->
            val normalized = normalizeChartSvgForAndroid(raw)
            if (normalized.isNotEmpty()) runCatching { SVG.getFromString(normalized) }.getOrNull() else null
        }
        val panel = column().apply {
            inset(18, 16, 16)
            background = surface(p.elevated, 16, p.line)
            addView(row().apply {
                addView(text(badgeText, TypeScale.LabelLarge, accent, 1))
                val target = info?.targetLabel.orEmpty()
                if (target.isNotBlank()) {
                    addView(View(ctx), dp(8), 1)
                    addView(text(target, TypeScale.BodySmall, p.muted, 1))
                }
            }, FULL, WRAP)
            space(4)
            addView(text(obj.primaryTitle(), TypeScale.TitleLarge, p.ink, 3), FULL, WRAP)
            if (chartSvg != null) {
                space(10)
                val chartSurface = FrameLayout(ctx).apply {
                    background = GradientDrawable().apply {
                        setColor(Color.WHITE)
                        cornerRadius = dp(10).toFloat()
                        setStroke(dp(1), p.line)
                    }
                    setPadding(dp(6), dp(6), dp(6), dp(6))
                    clipToOutline = true
                    addView(ChartSvgView(ctx, chartSvg), FrameLayout.LayoutParams(FULL, WRAP))
                }
                addView(chartSurface, FULL, WRAP)
            }
            val excerpt = info?.excerpt.orEmpty().ifBlank { obj.description }
            if (excerpt.isNotBlank()) {
                space(8)
                addView(text(excerpt, TypeScale.BodyMedium, p.muted, if (chartSvg != null) 3 else 6).apply {
                    textDirection = if (detectCanvasRtl(excerpt)) TEXT_DIRECTION_RTL else TEXT_DIRECTION_FIRST_STRONG_LTR
                }, FULL, WRAP)
            }
            space(14)
            addView(row().apply {
                gravity = Gravity.END
                if (actionsEnabled && onOpenOnDesktop != null) {
                    addView(button("Desktop", R.drawable.ic_monitor, ButtonKind.Secondary) {
                        activeDialog?.dismiss()
                        onOpenOnDesktop.invoke(docId)
                    })
                    addView(View(ctx), dp(8), 1)
                }
                addView(button("Open file", R.drawable.tree_file_text, ButtonKind.Primary) {
                    activeDialog?.dismiss()
                    onOpenFile(docId)
                })
            }, FULL, WRAP)
        }
        showSheetDialog(panel)
    }

    private fun showNoteReaderDialog(obj: CanvasObject) = with(ui) {
        val bodyText = when (obj.type) {
            "shape" -> obj.label.ifBlank { obj.text }
            "card" -> listOf(obj.primaryTitle(), obj.card?.excerpt.orEmpty(), obj.description)
                .filter { it.isNotBlank() }.joinToString("\n\n")
            else -> obj.text
        }
        val editable = canEdit() && obj.type == "note" && !obj.locked
        val panel = column().apply {
            inset(18, 16, 16)
            background = surface(p.elevated, 16, p.line)
            addView(row().apply {
                val badge = when (obj.type) {
                    "note" -> if (obj.locked) "Note · Locked" else "Sticky note"
                    "text" -> "Text"
                    "shape" -> "Shape"
                    else -> "Card"
                }
                fill(text(badge, TypeScale.TitleMedium, p.ink, 1))
                addView(icon(R.drawable.project_card_x, p.muted, 32, pad = 8).apply {
                    contentDescription = "Close"
                    foreground = feedback()
                    setOnClickListener { activeDialog?.dismiss() }
                })
            }, FULL, WRAP)
            space(8)
            val scroll = ScrollView(ctx).apply {
                addView(text(bodyText.ifBlank { "(Empty)" }, TypeScale.BodyLarge, p.ink).apply {
                    setTextIsSelectable(true)
                    setLineSpacing(0f, 1.35f)
                    textDirection = if (obj.isRtl()) TEXT_DIRECTION_RTL else TEXT_DIRECTION_FIRST_STRONG_LTR
                    textAlignment = TEXT_ALIGNMENT_TEXT_START
                }, FULL, WRAP)
            }
            addView(scroll, LinearLayout.LayoutParams(FULL, WRAP).apply {
                height = minOf(dp(300), resources.displayMetrics.heightPixels / 2)
            })
            space(12)
            addView(row().apply {
                gravity = Gravity.END
                addView(button("Focus", 0, ButtonKind.Quiet) {
                    activeDialog?.dismiss()
                    canvasView.focusObject(obj.id, animated = true)
                })
                if (editable) {
                    addView(View(ctx), dp(8), 1)
                    addView(button("Edit", R.drawable.sidebar_pencil_line, ButtonKind.Primary) {
                        activeDialog?.dismiss()
                        showNoteEditorDialog(existing = obj)
                    })
                }
            }, FULL, WRAP)
        }
        showSheetDialog(panel)
    }

    private fun showNoteEditorDialog(existing: CanvasObject?) = with(ui) {
        var chosenColor = existing?.style?.noteColor?.lowercase()?.takeIf { it in CANVAS_NOTE_COLORS } ?: "yellow"
        val swatches = ArrayList<Pair<String, View>>()
        val input = EditText(ctx).apply {
            setText(existing?.text.orEmpty())
            setSelection(text.length)
            hint = "Write a note…"
            setHintTextColor(p.quiet)
            setTextColor(p.ink)
            textSize = 15f
            minLines = 3
            maxLines = 8
            gravity = Gravity.TOP or Gravity.START
            textDirection = TEXT_DIRECTION_FIRST_STRONG_LTR
            background = surface(p.container, 10, p.line)
            setPadding(dp(12), dp(10), dp(12), dp(10))
            isSaveEnabled = false
            importantForAutofill = IMPORTANT_FOR_AUTOFILL_NO
        }

        fun refreshSwatches() {
            for ((name, view) in swatches) {
                val sw = resolveCanvasNoteSwatch(name, p.dark)
                val selected = name == chosenColor
                view.background = GradientDrawable().apply {
                    shape = GradientDrawable.OVAL
                    setColor(sw.fill)
                    setStroke(dp(if (selected) 3 else 1), if (selected) p.accent else sw.border)
                }
            }
        }

        val swatchRow = row().apply {
            for (name in CANVAS_NOTE_COLORS) {
                val dot = View(ctx).apply {
                    contentDescription = "Color $name"
                    isFocusable = true
                    setOnClickListener {
                        performHapticFeedback(HapticFeedbackConstants.CLOCK_TICK)
                        chosenColor = name
                        refreshSwatches()
                    }
                }
                swatches.add(name to dot)
                addView(dot, LinearLayout.LayoutParams(dp(30), dp(30)).apply { marginEnd = dp(10) })
            }
        }
        refreshSwatches()

        val saveBtn = button(if (existing == null) "Add note" else "Save", 0, ButtonKind.Primary) {
            val content = input.text.toString().trim()
            if (content.isEmpty()) return@button
            activeDialog?.dismiss()
            if (existing == null) onAddNote(content, chosenColor)
            else onEditNote(existing.id, content, chosenColor)
        }
        saveBtn.isEnabled = input.text.toString().trim().isNotEmpty()
        input.doAfterTextChanged {
            saveBtn.isEnabled = !it.isNullOrBlank()
        }

        val panel = column().apply {
            inset(18, 16, 16)
            background = surface(p.elevated, 16, p.line)
            addView(text(if (existing == null) "Add sticky note" else "Edit note", TypeScale.TitleMedium, p.ink, 1), FULL, WRAP)
            space(10)
            addView(swatchRow, FULL, WRAP)
            space(10)
            addView(input, FULL, WRAP)
            space(12)
            addView(row().apply {
                gravity = Gravity.END
                addView(button("Cancel", 0, ButtonKind.Quiet) { activeDialog?.dismiss() })
                addView(View(ctx), dp(8), 1)
                addView(saveBtn)
            }, FULL, WRAP)
        }
        showSheetDialog(panel, showKeyboard = true)
        input.post { input.requestFocus() }
    }

    private fun showOutlineDialog() = with(ui) {
        val listed = board.objects.filter { it.type in setOf("frame", "card", "note", "text", "shape") }
            .sortedBy {
                when (it.type) {
                    "frame" -> 0
                    "card" -> 1
                    "note" -> 2
                    "text" -> 3
                    else -> 4
                }
            }
        val listBody = column()
        val search = field("Filter objects…").apply {
            setSingleLine(true)
            minHeight = dp(38)
        }

        fun renderList(query: String) {
            listBody.removeAllViews()
            val q = query.trim()
            val filtered = if (q.isEmpty()) listed else listed.filter {
                it.primaryTitle().contains(q, ignoreCase = true) ||
                    it.type.contains(q, ignoreCase = true) ||
                    it.text.contains(q, ignoreCase = true) ||
                    it.card?.chartType.orEmpty().contains(q, ignoreCase = true) ||
                    it.card?.targetLabel.orEmpty().contains(q, ignoreCase = true)
            }
            if (filtered.isEmpty()) {
                listBody.addView(text(
                    if (listed.isEmpty()) "No objects on this canvas yet." else "No matching objects.",
                    TypeScale.BodySmall, p.muted,
                ).apply { setPadding(dp(8), dp(14), dp(8), dp(14)) }, FULL, WRAP)
                return
            }
            for (obj in filtered) {
                val itemRow = row().apply {
                    minimumHeight = dp(44)
                    inset(10, 6, 6)
                    foreground = feedback()
                    if (obj.id == canvasView.selectedObjectId) background = surface(p.tint, 8)
                    val sym = when (obj.type) {
                        "frame" -> R.drawable.project_card_folder
                        "card" -> when (obj.cardKind.ifBlank { obj.card?.fileKind.orEmpty() }.lowercase()) {
                            "presentation", "slides" -> R.drawable.tree_presentation
                            "spreadsheet", "sheet" -> R.drawable.tree_sheet
                            "browser", "url", "link" -> R.drawable.tree_globe
                            "canvas" -> R.drawable.tree_canvas
                            else -> R.drawable.tree_file_text
                        }
                        else -> R.drawable.sidebar_pencil_line
                    }
                    val tint = when (obj.type) {
                        "card" -> resolveCanvasCardAccent(obj.cardKind, obj.card?.fileKind.orEmpty(), p.dark)
                        "note" -> resolveCanvasNoteSwatch(obj.style.noteColor, p.dark).border
                        else -> p.muted
                    }
                    addView(icon(sym, tint, 16))
                    addView(View(ctx), dp(10), 1)
                    fill(column().apply {
                        addView(text(obj.primaryTitle(), TypeScale.BodyMedium, p.ink, 1).apply {
                            ellipsize = TextUtils.TruncateAt.END
                        }, FULL, WRAP)
                        val subtitle = if (obj.type == "card" && obj.card?.isChart == true) {
                            val tl = obj.card.targetLabel
                            when {
                                tl.isNotBlank() -> "Chart · $tl"
                                obj.card.chartType.isNotBlank() -> "${obj.card.chartType.replaceFirstChar { it.uppercase() }} chart"
                                else -> "Chart"
                            }
                        } else {
                            obj.type.replaceFirstChar { it.uppercase() }
                        }
                        addView(text(subtitle, TypeScale.BodySmall, p.muted, 1).apply {
                            ellipsize = TextUtils.TruncateAt.END
                        }, FULL, WRAP)
                    })
                    setOnClickListener {
                        performHapticFeedback(HapticFeedbackConstants.CLOCK_TICK)
                        activeDialog?.dismiss()
                        canvasView.focusObject(obj.id, animated = true)
                    }
                }
                listBody.addView(itemRow, FULL, WRAP)
            }
        }

        renderList("")
        search.doAfterTextChanged { renderList(it?.toString().orEmpty()) }

        val scroll = ScrollView(ctx).apply { addView(listBody, FULL, WRAP) }
        val panel = column().apply {
            inset(16, 14, 14)
            background = surface(p.elevated, 16, p.line)
            addView(row().apply {
                fill(text("Canvas objects (${listed.size})", TypeScale.TitleMedium, p.ink, 1))
                addView(icon(R.drawable.project_card_x, p.muted, 32, pad = 8).apply {
                    contentDescription = "Close outline"
                    foreground = feedback()
                    setOnClickListener { activeDialog?.dismiss() }
                })
            }, FULL, WRAP)
            space(6)
            addView(search, FULL, WRAP)
            space(6)
            addView(scroll, LinearLayout.LayoutParams(FULL, minOf(dp(340), resources.displayMetrics.heightPixels / 2)))
        }
        showSheetDialog(panel)
    }

    private fun showSheetDialog(content: View, showKeyboard: Boolean = false) {
        activeDialog?.dismiss()
        val dialog = AlertDialog.Builder(context).create()
        dialog.setOnShowListener {
            dialog.setContentView(content)
            dialog.window?.apply {
                setBackgroundDrawable(ColorDrawable(Color.TRANSPARENT))
                clearFlags(WindowManager.LayoutParams.FLAG_ALT_FOCUSABLE_IM)
                if (showKeyboard) {
                    setSoftInputMode(WindowManager.LayoutParams.SOFT_INPUT_STATE_VISIBLE)
                }
                val maxW = minOf(ui.dp(460), resources.displayMetrics.widthPixels - ui.dp(24))
                setLayout(maxW, WRAP)
                setGravity(Gravity.BOTTOM)
                attributes = attributes.apply { y = ui.dp(12) }
            }
        }
        dialog.setOnDismissListener {
            if (activeDialog === dialog) activeDialog = null
        }
        activeDialog = dialog
        dialog.show()
    }

    override fun onDetachedFromWindow() {
        activeDialog?.dismiss()
        activeDialog = null
        super.onDetachedFromWindow()
    }

    private class ChartSvgView(
        context: Context,
        private val svg: SVG,
    ) : View(context) {
        private val srcW: Float
        private val srcH: Float

        init {
            val vb = svg.documentViewBox
            srcW = when {
                vb != null && vb.width() > 0f -> vb.width()
                svg.documentWidth > 0f -> svg.documentWidth
                else -> 840f
            }
            srcH = when {
                vb != null && vb.height() > 0f -> vb.height()
                svg.documentHeight > 0f -> svg.documentHeight
                else -> 560f
            }
            if (vb == null) {
                svg.setDocumentViewBox(0f, 0f, srcW, srcH)
            }
        }

        override fun onMeasure(widthMeasureSpec: Int, heightMeasureSpec: Int) {
            val w = MeasureSpec.getSize(widthMeasureSpec).coerceAtLeast(1)
            val maxH = (resources.displayMetrics.heightPixels * 0.45f).roundToInt().coerceAtLeast(180)
            val desiredH = (w.toFloat() * srcH / srcW).roundToInt().coerceIn(120, maxH)
            setMeasuredDimension(w, desiredH)
        }

        override fun onDraw(canvas: Canvas) {
            val w = width.toFloat()
            val h = height.toFloat()
            if (w <= 0f || h <= 0f) return
            val scale = minOf(w / srcW, h / srcH)
            val drawW = srcW * scale
            val drawH = srcH * scale
            val dx = (w - drawW) * 0.5f
            val dy = (h - drawH) * 0.5f
            svg.setDocumentWidth(drawW)
            svg.setDocumentHeight(drawH)
            canvas.save()
            canvas.translate(dx, dy)
            svg.renderToCanvas(canvas)
            canvas.restore()
        }
    }
}
