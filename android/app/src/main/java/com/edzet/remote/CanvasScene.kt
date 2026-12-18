package com.edzet.remote

import kotlin.math.abs
import kotlin.math.atan2
import kotlin.math.cos
import kotlin.math.max
import kotlin.math.min
import kotlin.math.sin
import kotlin.math.sqrt
import org.json.JSONObject

internal const val CANVAS_MIN_ZOOM = 0.08f
internal const val CANVAS_MAX_ZOOM = 4.0f

internal val CANVAS_NOTE_COLORS = listOf("yellow", "blue", "green", "pink", "purple", "neutral")

internal data class CanvasMeta(
    val background: String = "dots",
    val gridSize: Int = 24,
)

internal data class CanvasBounds(
    val x: Float = 0f,
    val y: Float = 0f,
    val width: Float = 0f,
    val height: Float = 0f,
) {
    val isEmpty: Boolean get() = width <= 0f || height <= 0f
}

internal data class CanvasStyle(
    val noteColor: String = "",
    val fillColor: String = "",
    val strokeColor: String = "",
    val textColor: String = "",
    val strokeWidth: Float = 0f,
    val opacity: Float = 1f,
    val fontSize: Float = 0f,
    val fontFamily: String = "",
    val textAlign: String = "",
    val cornerRadius: Float = -1f,
    val dash: String = "",
)

internal data class CanvasConnectorEnd(
    val x: Float = 0f,
    val y: Float = 0f,
    val objectId: String = "",
    val side: String = "",
)

internal data class CanvasCardInfo(
    val status: String = "",
    val fileKind: String = "",
    val fileTitle: String = "",
    val excerpt: String = "",
    val targetLabel: String = "",
    val slideCount: Int = 0,
    val sheetName: String = "",
    val rangeRef: String = "",
    val chartId: String = "",
    val chartType: String = "",
    val chartTitle: String = "",
    val chartSvg: String = "",
    val host: String = "",
    val mediaKind: String = "",
    val mime: String = "",
    val thumbData: String = "",
) {
    val isChart: Boolean
        get() = chartId.isNotBlank() || chartSvg.isNotBlank() || chartType.isNotBlank()
}

internal data class CanvasStrokePoint(
    val x: Float,
    val y: Float,
    val pressure: Float = 0.5f,
)

internal data class CanvasObject(
    val id: String,
    val type: String,
    val x: Float = 0f,
    val y: Float = 0f,
    val width: Float = 0f,
    val height: Float = 0f,
    val rotation: Float = 0f,
    val locked: Boolean = false,
    val frameId: String = "",
    val text: String = "",
    val dir: String = "",
    val title: String = "",
    val description: String = "",
    val label: String = "",
    val shape: String = "",
    val cardKind: String = "",
    val docId: String = "",
    val url: String = "",
    val style: CanvasStyle = CanvasStyle(),
    val card: CanvasCardInfo? = null,
    val from: CanvasConnectorEnd? = null,
    val to: CanvasConnectorEnd? = null,
    val routing: String = "curved",
    val startArrow: String = "none",
    val endArrow: String = "arrow",
    val points: List<CanvasStrokePoint> = emptyList(),
) {
    fun primaryTitle(): String = when (type) {
        "frame" -> title.ifBlank { "Untitled frame" }
        "card" -> title.ifBlank { card?.chartTitle.orEmpty() }.ifBlank { card?.fileTitle.orEmpty() }.ifBlank { card?.host.orEmpty() }.ifBlank { url }.ifBlank { "Card" }
        "note", "text" -> text.lineSequence().map { it.trim().trimStart('#', '-', '*', '>', ' ') }
            .firstOrNull { it.isNotEmpty() } ?: if (type == "note") "Empty note" else "Text"
        "shape" -> label.ifBlank { text }.ifBlank { shape.ifBlank { "Shape" } }
        "connector" -> label.ifBlank { "Connector" }
        else -> id
    }

    fun isRtl(): Boolean {
        if (dir.equals("rtl", ignoreCase = true)) return true
        if (dir.equals("ltr", ignoreCase = true)) return false
        val sample = when (type) {
            "frame" -> title
            "card" -> title.ifBlank { card?.chartTitle.orEmpty() }.ifBlank { card?.fileTitle.orEmpty() }.ifBlank { card?.excerpt.orEmpty() }
            "shape", "connector" -> label.ifBlank { text }
            else -> text
        }
        return detectCanvasRtl(sample)
    }

    fun effectiveBounds(byId: Map<String, CanvasObject> = emptyMap()): CanvasBounds {
        if (type == "connector") {
            val resolved = resolveConnectorEndpoints(this, byId)
            if (resolved != null) {
                var minX = min(resolved.startX, resolved.endX)
                var maxX = max(resolved.startX, resolved.endX)
                var minY = min(resolved.startY, resolved.endY)
                var maxY = max(resolved.startY, resolved.endY)
                if (resolved.routing == "curved") {
                    minX = min(minX, min(resolved.c1x, resolved.c2x))
                    maxX = max(maxX, max(resolved.c1x, resolved.c2x))
                    minY = min(minY, min(resolved.c1y, resolved.c2y))
                    maxY = max(maxY, max(resolved.c1y, resolved.c2y))
                } else {
                    for ((px, py) in resolved.polyline) {
                        minX = min(minX, px)
                        maxX = max(maxX, px)
                        minY = min(minY, py)
                        maxY = max(maxY, py)
                    }
                }
                return CanvasBounds(minX - 12f, minY - 12f, (maxX - minX) + 24f, (maxY - minY) + 24f)
            }
        }
        if (type == "stroke" && points.isNotEmpty()) {
            var minX = Float.POSITIVE_INFINITY
            var minY = Float.POSITIVE_INFINITY
            var maxX = Float.NEGATIVE_INFINITY
            var maxY = Float.NEGATIVE_INFINITY
            for (pt in points) {
                val wx = x + pt.x
                val wy = y + pt.y
                if (wx < minX) minX = wx
                if (wy < minY) minY = wy
                if (wx > maxX) maxX = wx
                if (wy > maxY) maxY = wy
            }
            if (minX.isFinite() && minY.isFinite()) {
                val pad = max(4f, style.strokeWidth)
                return CanvasBounds(minX - pad, minY - pad, (maxX - minX) + pad * 2f, (maxY - minY) + pad * 2f)
            }
        }
        val w = if (width > 0f) width else 160f
        val h = if (height > 0f) height else 80f
        return CanvasBounds(x, y, w, h)
    }
}

internal data class CanvasCamera(
    val tx: Float = 0f,
    val ty: Float = 0f,
    val zoom: Float = 1f,
) {
    fun worldToScreenX(wx: Float): Float = wx * zoom + tx
    fun worldToScreenY(wy: Float): Float = wy * zoom + ty
    fun screenToWorldX(sx: Float): Float = (sx - tx) / zoom
    fun screenToWorldY(sy: Float): Float = (sy - ty) / zoom
}

internal data class CanvasBoard(
    val ok: Boolean = true,
    val format: String = "canvas",
    val documentId: String = "",
    val title: String = "",
    val version: Int = 0,
    val updatedAt: String = "",
    val readOnly: Boolean = false,
    val readOnlyReason: String = "",
    val corrupt: Boolean = false,
    val truncated: Boolean = false,
    val meta: CanvasMeta = CanvasMeta(),
    val bounds: CanvasBounds = CanvasBounds(),
    val counts: Map<String, Int> = emptyMap(),
    val objects: List<CanvasObject> = emptyList(),
) {
    val byId: Map<String, CanvasObject> = objects.associateBy { it.id }

    fun computedBounds(): CanvasBounds {
        if (!bounds.isEmpty) return bounds
        if (objects.isEmpty()) return CanvasBounds()
        var minX = Float.POSITIVE_INFINITY
        var minY = Float.POSITIVE_INFINITY
        var maxX = Float.NEGATIVE_INFINITY
        var maxY = Float.NEGATIVE_INFINITY
        for (obj in objects) {
            val b = obj.effectiveBounds(byId)
            if (b.x < minX) minX = b.x
            if (b.y < minY) minY = b.y
            if (b.x + b.width > maxX) maxX = b.x + b.width
            if (b.y + b.height > maxY) maxY = b.y + b.height
        }
        return if (minX.isFinite() && minY.isFinite()) {
            CanvasBounds(minX, minY, (maxX - minX).coerceAtLeast(1f), (maxY - minY).coerceAtLeast(1f))
        } else CanvasBounds()
    }

    /**
     * Front-to-back hit test: interactive content (cards, notes, shapes, text)
     * takes priority over enclosing frames, checking topmost z-order first.
     */
    fun hitTest(worldX: Float, worldY: Float): CanvasObject? {
        for (i in objects.lastIndex downTo 0) {
            val obj = objects[i]
            if (obj.type == "frame" || obj.type == "connector" || obj.type == "stroke") continue
            if (pointHitsObject(obj, worldX, worldY)) return obj
        }
        for (i in objects.lastIndex downTo 0) {
            val obj = objects[i]
            if (obj.type != "frame") continue
            if (pointHitsFrame(obj, worldX, worldY)) return obj
        }
        return null
    }
}

private fun pointHitsObject(obj: CanvasObject, wx: Float, wy: Float): Boolean {
    val w = obj.width.coerceAtLeast(1f)
    val h = obj.height.coerceAtLeast(1f)
    val cx = obj.x + w / 2f
    val cy = obj.y + h / 2f
    var lx = wx
    var ly = wy
    if (abs(obj.rotation) > 0.01f) {
        val rad = (-obj.rotation * Math.PI / 180.0)
        val c = cos(rad).toFloat()
        val s = sin(rad).toFloat()
        val dx = wx - cx
        val dy = wy - cy
        lx = cx + dx * c - dy * s
        ly = cy + dx * s + dy * c
    }
    if (lx < obj.x || lx > obj.x + w || ly < obj.y || ly > obj.y + h) return false
    if (obj.type == "shape") {
        val nx = (lx - cx) / (w / 2f)
        val ny = (ly - cy) / (h / 2f)
        when (obj.shape.lowercase()) {
            "ellipse", "circle" -> return nx * nx + ny * ny <= 1.05f
            "diamond" -> return abs(nx) + abs(ny) <= 1.05f
        }
    }
    return true
}

private fun pointHitsFrame(obj: CanvasObject, wx: Float, wy: Float): Boolean {
    val w = obj.width.coerceAtLeast(1f)
    val h = obj.height.coerceAtLeast(1f)
    if (wx in obj.x..(obj.x + w) && wy in obj.y..(obj.y + h)) return true
    // Floating header pill just above top-left of frame
    val pillW = min(w, 220f).coerceAtLeast(96f)
    if (wx in obj.x..(obj.x + pillW) && wy in (obj.y - 30f)..obj.y) return true
    return false
}

internal data class CanvasColorSwatch(
    val fill: Int,
    val border: Int,
    val text: Int,
)

internal data class CanvasThemeColors(
    val dark: Boolean,
    val background: Int,
    val dotColor: Int,
    val gridLineColor: Int,
    val ink: Int,
    val muted: Int,
    val quiet: Int,
    val accent: Int,
    val accentSolid: Int,
    val selectionFill: Int,
    val cardFill: Int,
    val cardHeaderFill: Int,
    val cardBorder: Int,
    val cardShadow: Int,
    val noteShadow: Int,
    val frameFill: Int,
    val frameBorder: Int,
    val frameHeaderFill: Int,
    val connectorDefault: Int,
)

internal val LIGHT_CANVAS_COLORS = CanvasThemeColors(
    dark = false,
    background = 0xfffafbfc.toInt(),
    dotColor = 0x4764748b,
    gridLineColor = 0x0f101828,
    ink = 0xff1b1d21.toInt(),
    muted = 0xff505764.toInt(),
    quiet = 0xff717988.toInt(),
    accent = 0xff1355ac.toInt(),
    accentSolid = 0xff1a72e6.toInt(),
    selectionFill = 0x1a1a72e6,
    cardFill = 0xffffffff.toInt(),
    cardHeaderFill = 0xfffcfcfd.toInt(),
    cardBorder = 0x21101828,
    cardShadow = 0x17101828,
    noteShadow = 0x21101828,
    frameFill = 0x73eef0f4,
    frameBorder = 0x2e101828,
    frameHeaderFill = 0xd9eef0f4.toInt(),
    connectorDefault = 0xff64748b.toInt(),
)

internal val DARK_CANVAS_COLORS = CanvasThemeColors(
    dark = true,
    background = 0xff17191d.toInt(),
    dotColor = 0x38b6bdc9,
    gridLineColor = 0x0fe8eeff,
    ink = 0xffeff1f5.toInt(),
    muted = 0xffb6bdc9.toInt(),
    quiet = 0xff939cab.toInt(),
    accent = 0xffa3c7f6.toInt(),
    accentSolid = 0xff6ea8f7.toInt(),
    selectionFill = 0x246ea8f7,
    cardFill = 0xff22252b.toInt(),
    cardHeaderFill = 0xff272b32.toInt(),
    cardBorder = 0x24e8eeff,
    cardShadow = 0x5c000000,
    noteShadow = 0x61000000,
    frameFill = 0x73262930,
    frameBorder = 0x2ee8eeff,
    frameHeaderFill = 0xe02b2e35.toInt(),
    connectorDefault = 0xff94a3b8.toInt(),
)

internal fun canvasThemeColors(dark: Boolean): CanvasThemeColors =
    if (dark) DARK_CANVAS_COLORS else LIGHT_CANVAS_COLORS

private val NOTE_SWATCHES_LIGHT = mapOf(
    "yellow" to CanvasColorSwatch(0xfffef09b.toInt(), 0xffe5d167.toInt(), 0xff1f2328.toInt()),
    "blue" to CanvasColorSwatch(0xffdbeafe.toInt(), 0xff93c5fd.toInt(), 0xff162447.toInt()),
    "green" to CanvasColorSwatch(0xffd6f5e6.toInt(), 0xff74cfa4.toInt(), 0xff153427.toInt()),
    "pink" to CanvasColorSwatch(0xfffce5f1.toInt(), 0xfff4a7cd.toInt(), 0xff4a1831.toInt()),
    "purple" to CanvasColorSwatch(0xffefe3fb.toInt(), 0xffc4a7e7.toInt(), 0xff2e1a47.toInt()),
    "neutral" to CanvasColorSwatch(0xfff3f4f6.toInt(), 0xffd1d5db.toInt(), 0xff1f2328.toInt()),
)

private val NOTE_SWATCHES_DARK = mapOf(
    "yellow" to CanvasColorSwatch(0xff4c431f.toInt(), 0xff7b6c30.toInt(), 0xfff8f3d8.toInt()),
    "blue" to CanvasColorSwatch(0xff1e3352.toInt(), 0xff3e68a3.toInt(), 0xffe3efff.toInt()),
    "green" to CanvasColorSwatch(0xff1b3d30.toInt(), 0xff387a60.toInt(), 0xffdefce9.toInt()),
    "pink" to CanvasColorSwatch(0xff482237.toInt(), 0xff8b4168.toInt(), 0xfffce7f3.toInt()),
    "purple" to CanvasColorSwatch(0xff35244a.toInt(), 0xff6f5099.toInt(), 0xfff3e8ff.toInt()),
    "neutral" to CanvasColorSwatch(0xff2c3038.toInt(), 0xff4e5665.toInt(), 0xffeff1f5.toInt()),
)

private val SHAPE_DEFAULT_LIGHT = CanvasColorSwatch(0xffe6effe.toInt(), 0xff5a7bb5.toInt(), 0xff1b1d21.toInt())
private val SHAPE_DEFAULT_DARK = CanvasColorSwatch(0xff1f2f49.toInt(), 0xff82a7e0.toInt(), 0xffeff1f5.toInt())

internal fun resolveCanvasNoteSwatch(
    noteColor: String,
    dark: Boolean,
    customFill: String = "",
    customStroke: String = "",
    customText: String = "",
): CanvasColorSwatch {
    val table = if (dark) NOTE_SWATCHES_DARK else NOTE_SWATCHES_LIGHT
    val base = table[noteColor.lowercase()] ?: table.getValue("yellow")
    val fill = parseCanvasColor(customFill) ?: base.fill
    val border = parseCanvasColor(customStroke) ?: base.border
    val text = parseCanvasColor(customText) ?: base.text
    return CanvasColorSwatch(fill, border, text)
}

internal fun resolveCanvasShapeSwatch(style: CanvasStyle, dark: Boolean): CanvasColorSwatch {
    val base = if (dark) SHAPE_DEFAULT_DARK else SHAPE_DEFAULT_LIGHT
    val fill = if (style.fillColor.equals("transparent", ignoreCase = true)) 0x00000000
    else parseCanvasColor(style.fillColor) ?: base.fill
    val border = if (style.strokeColor.equals("transparent", ignoreCase = true)) 0x00000000
    else parseCanvasColor(style.strokeColor) ?: base.border
    val text = parseCanvasColor(style.textColor) ?: base.text
    return CanvasColorSwatch(fill, border, text)
}

internal fun resolveCanvasCardAccent(cardKind: String, fileKind: String, dark: Boolean): Int {
    val kind = cardKind.ifBlank { fileKind }.lowercase()
    return when (kind) {
        "document", "note" -> if (dark) 0xffbbadff.toInt() else 0xff6654bf.toInt()
        "presentation", "slides" -> if (dark) 0xfff8b58e.toInt() else 0xffa14820.toInt()
        "spreadsheet", "sheet" -> if (dark) 0xffd7ccc8.toInt() else 0xff635446.toInt()
        "browser", "url", "link" -> if (dark) 0xff6ad9ec.toInt() else 0xff08768e.toInt()
        "canvas" -> if (dark) 0xff6ee7b7.toInt() else 0xff0f766e.toInt()
        "media", "image", "pdf" -> if (dark) 0xfff4a7cd.toInt() else 0xffb83280.toInt()
        else -> if (dark) 0xff6ea8f7.toInt() else 0xff1a72e6.toInt()
    }
}

internal fun parseCanvasColor(raw: String): Int? {
    val s = raw.trim()
    if (s.isEmpty() || s.equals("none", ignoreCase = true)) return null
    if (s.equals("transparent", ignoreCase = true)) return 0x00000000
    if (s.startsWith("#")) {
        val hex = s.substring(1)
        return when (hex.length) {
            3 -> {
                val r = hex[0].digitToIntOrNull(16) ?: return null
                val g = hex[1].digitToIntOrNull(16) ?: return null
                val b = hex[2].digitToIntOrNull(16) ?: return null
                (0xff shl 24) or ((r * 17) shl 16) or ((g * 17) shl 8) or (b * 17)
            }
            4 -> {
                val r = hex[0].digitToIntOrNull(16) ?: return null
                val g = hex[1].digitToIntOrNull(16) ?: return null
                val b = hex[2].digitToIntOrNull(16) ?: return null
                val a = hex[3].digitToIntOrNull(16) ?: return null
                ((a * 17) shl 24) or ((r * 17) shl 16) or ((g * 17) shl 8) or (b * 17)
            }
            6 -> {
                val rgb = hex.toLongOrNull(16) ?: return null
                (0xff000000L or rgb).toInt()
            }
            8 -> {
                // CSS hex is #RRGGBBAA
                val rgba = hex.toLongOrNull(16) ?: return null
                val r = ((rgba shr 24) and 0xff).toInt()
                val g = ((rgba shr 16) and 0xff).toInt()
                val b = ((rgba shr 8) and 0xff).toInt()
                val a = (rgba and 0xff).toInt()
                (a shl 24) or (r shl 16) or (g shl 8) or b
            }
            else -> null
        }
    }
    if (s.startsWith("rgb(", ignoreCase = true) || s.startsWith("rgba(", ignoreCase = true)) {
        val inside = s.substringAfter('(').substringBeforeLast(')')
        val parts = inside.split(',', '/').map { it.trim() }.filter { it.isNotEmpty() }
        if (parts.size < 3) return null
        val r = parts[0].toFloatOrNull()?.toInt()?.coerceIn(0, 255) ?: return null
        val g = parts[1].toFloatOrNull()?.toInt()?.coerceIn(0, 255) ?: return null
        val b = parts[2].toFloatOrNull()?.toInt()?.coerceIn(0, 255) ?: return null
        val a = if (parts.size >= 4) {
            val af = parts[3].toFloatOrNull() ?: return null
            (if (af <= 1f) (af * 255f + 0.5f).toInt() else af.toInt()).coerceIn(0, 255)
        } else 255
        return (a shl 24) or (r shl 16) or (g shl 8) or b
    }
    return null
}

internal fun detectCanvasRtl(text: String): Boolean {
    for (ch in text) {
        val code = ch.code
        if (code in 0x0590..0x05FF || code in 0x0600..0x06FF ||
            code in 0x0750..0x077F || code in 0x0780..0x07BF ||
            code in 0x08A0..0x08FF || code in 0xFB50..0xFDFF ||
            code in 0xFE70..0xFEFF
        ) return true
        if ((ch in 'A'..'Z') || (ch in 'a'..'z') ||
            code in 0x00C0..0x024F || code in 0x0370..0x03FF || code in 0x0400..0x04FF
        ) return false
    }
    return false
}

internal const val MAX_CHART_SVG_CHARS = 256 * 1024

internal fun normalizeChartSvgForAndroid(raw: String): String {
    val trimmed = raw.trim()
    if (trimmed.isEmpty() || trimmed.length > MAX_CHART_SVG_CHARS) return ""
    if (!trimmed.startsWith("<svg", ignoreCase = true)) return ""
    return trimmed
        .replace("orient=\"auto-start-reverse\"", "orient=\"auto\"")
        .replace("orient='auto-start-reverse'", "orient='auto'")
}

internal fun isSafeCanvasUrl(url: String): Boolean {
    val trimmed = url.trim()
    if (trimmed.length < 10) return false
    val lower = trimmed.lowercase()
    if (!lower.startsWith("https://") && !lower.startsWith("http://")) return false
    val afterScheme = trimmed.substringAfter("://")
    val host = afterScheme.substringBefore('/').substringBefore('?').substringBefore('#')
    return host.isNotBlank() && !host.any { it.isWhitespace() }
}

internal fun fitCamera(
    bounds: CanvasBounds,
    viewW: Float,
    viewH: Float,
    paddingPx: Float = 48f,
): CanvasCamera {
    if (viewW <= 1f || viewH <= 1f) return CanvasCamera()
    if (bounds.isEmpty) return CanvasCamera(viewW / 2f, viewH / 2f, 1f)
    val availW = (viewW - paddingPx * 2f).coerceAtLeast(32f)
    val availH = (viewH - paddingPx * 2f).coerceAtLeast(32f)
    val zoom = min(availW / bounds.width, availH / bounds.height)
        .coerceIn(CANVAS_MIN_ZOOM, 1.25f)
    val cx = bounds.x + bounds.width / 2f
    val cy = bounds.y + bounds.height / 2f
    return CanvasCamera(
        tx = viewW / 2f - cx * zoom,
        ty = viewH / 2f - cy * zoom,
        zoom = zoom,
    )
}

internal fun focusObjectCamera(
    obj: CanvasObject,
    viewW: Float,
    viewH: Float,
    byId: Map<String, CanvasObject> = emptyMap(),
    paddingPx: Float = 56f,
): CanvasCamera {
    if (viewW <= 1f || viewH <= 1f) return CanvasCamera()
    val b = obj.effectiveBounds(byId)
    val availW = (viewW - paddingPx * 2f).coerceAtLeast(32f)
    val availH = (viewH - paddingPx * 2f).coerceAtLeast(32f)
    val zoom = min(availW / b.width.coerceAtLeast(1f), availH / b.height.coerceAtLeast(1f))
        .coerceIn(0.35f, 1.75f)
    val cx = b.x + b.width / 2f
    val cy = b.y + b.height / 2f
    return CanvasCamera(
        tx = viewW / 2f - cx * zoom,
        ty = viewH / 2f - cy * zoom,
        zoom = zoom,
    )
}

internal fun zoomCameraAt(
    camera: CanvasCamera,
    nextZoom: Float,
    anchorX: Float,
    anchorY: Float,
): CanvasCamera {
    val clamped = nextZoom.coerceIn(CANVAS_MIN_ZOOM, CANVAS_MAX_ZOOM)
    val wx = camera.screenToWorldX(anchorX)
    val wy = camera.screenToWorldY(anchorY)
    return CanvasCamera(
        tx = anchorX - wx * clamped,
        ty = anchorY - wy * clamped,
        zoom = clamped,
    )
}

internal data class ResolvedConnector(
    val routing: String,
    val startX: Float,
    val startY: Float,
    val endX: Float,
    val endY: Float,
    val c1x: Float,
    val c1y: Float,
    val c2x: Float,
    val c2y: Float,
    val polyline: List<Pair<Float, Float>>,
    val startAngle: Float,
    val endAngle: Float,
    val labelX: Float,
    val labelY: Float,
)

private fun sideAnchor(obj: CanvasObject, side: String): Pair<Float, Float> {
    val w = obj.width.coerceAtLeast(1f)
    val h = obj.height.coerceAtLeast(1f)
    return when (side.lowercase()) {
        "top", "n" -> (obj.x + w / 2f) to obj.y
        "bottom", "s" -> (obj.x + w / 2f) to (obj.y + h)
        "left", "w" -> obj.x to (obj.y + h / 2f)
        "right", "e" -> (obj.x + w) to (obj.y + h / 2f)
        else -> (obj.x + w / 2f) to (obj.y + h / 2f)
    }
}

private fun sideNormal(side: String): Pair<Float, Float> = when (side.lowercase()) {
    "top", "n" -> 0f to -1f
    "bottom", "s" -> 0f to 1f
    "left", "w" -> -1f to 0f
    "right", "e" -> 1f to 0f
    else -> 0f to 0f
}

private fun inferSide(fromObj: CanvasObject, targetX: Float, targetY: Float): String {
    val cx = fromObj.x + fromObj.width / 2f
    val cy = fromObj.y + fromObj.height / 2f
    val dx = targetX - cx
    val dy = targetY - cy
    return if (abs(dx) >= abs(dy)) {
        if (dx >= 0f) "right" else "left"
    } else {
        if (dy >= 0f) "bottom" else "top"
    }
}

internal fun resolveConnectorEndpoints(
    obj: CanvasObject,
    byId: Map<String, CanvasObject>,
): ResolvedConnector? {
    val from = obj.from ?: return null
    val to = obj.to ?: return null
    val fromObj = from.objectId.takeIf { it.isNotEmpty() }?.let { byId[it] }
    val toObj = to.objectId.takeIf { it.isNotEmpty() }?.let { byId[it] }

    val roughEndX = toObj?.let { it.x + it.width / 2f } ?: to.x
    val roughEndY = toObj?.let { it.y + it.height / 2f } ?: to.y
    val roughStartX = fromObj?.let { it.x + it.width / 2f } ?: from.x
    val roughStartY = fromObj?.let { it.y + it.height / 2f } ?: from.y

    val fromSide = from.side.ifBlank { fromObj?.let { inferSide(it, roughEndX, roughEndY) }.orEmpty() }
    val toSide = to.side.ifBlank { toObj?.let { inferSide(it, roughStartX, roughStartY) }.orEmpty() }

    val (sx, sy) = if (fromObj != null) sideAnchor(fromObj, fromSide) else from.x to from.y
    val (ex, ey) = if (toObj != null) sideAnchor(toObj, toSide) else to.x to to.y

    val dx = ex - sx
    val dy = ey - sy
    val dist = sqrt(dx * dx + dy * dy).coerceAtLeast(1f)
    val routing = obj.routing.lowercase().ifBlank { "curved" }

    return when (routing) {
        "straight" -> {
            val angle = atan2(dy, dx)
            ResolvedConnector(
                routing = "straight",
                startX = sx, startY = sy,
                endX = ex, endY = ey,
                c1x = sx, c1y = sy, c2x = ex, c2y = ey,
                polyline = listOf(sx to sy, ex to ey),
                startAngle = angle + Math.PI.toFloat(),
                endAngle = angle,
                labelX = (sx + ex) / 2f,
                labelY = (sy + ey) / 2f,
            )
        }
        "elbow" -> {
            val horizontalFirst = when (fromSide.lowercase()) {
                "left", "right", "e", "w" -> true
                "top", "bottom", "n", "s" -> false
                else -> abs(dx) >= abs(dy)
            }
            val pts = if (horizontalFirst) {
                val midX = (sx + ex) / 2f
                listOf(sx to sy, midX to sy, midX to ey, ex to ey)
            } else {
                val midY = (sy + ey) / 2f
                listOf(sx to sy, sx to midY, ex to midY, ex to ey)
            }
            val firstSeg = pts[1]
            val prevEnd = pts[pts.lastIndex - 1]
            val startAngle = atan2(sy - firstSeg.second, sx - firstSeg.first)
            val endAngle = atan2(ey - prevEnd.second, ex - prevEnd.first)
            val midA = pts[1]
            val midB = pts[2]
            ResolvedConnector(
                routing = "elbow",
                startX = sx, startY = sy,
                endX = ex, endY = ey,
                c1x = midA.first, c1y = midA.second, c2x = midB.first, c2y = midB.second,
                polyline = pts,
                startAngle = startAngle,
                endAngle = endAngle,
                labelX = (midA.first + midB.first) / 2f,
                labelY = (midA.second + midB.second) / 2f,
            )
        }
        else -> {
            val handle = (dist * 0.38f).coerceIn(32f, 180f)
            val (fnx, fny) = sideNormal(fromSide)
            val (tnx, tny) = sideNormal(toSide)
            val c1x = if (fnx != 0f || fny != 0f) sx + fnx * handle else sx + dx * 0.35f
            val c1y = if (fnx != 0f || fny != 0f) sy + fny * handle else sy + dy * 0.1f
            val c2x = if (tnx != 0f || tny != 0f) ex + tnx * handle else ex - dx * 0.35f
            val c2y = if (tnx != 0f || tny != 0f) ey + tny * handle else ey - dy * 0.1f
            // Cubic Bezier midpoint at t = 0.5
            val labelX = 0.125f * sx + 0.375f * c1x + 0.375f * c2x + 0.125f * ex
            val labelY = 0.125f * sy + 0.375f * c1y + 0.375f * c2y + 0.125f * ey
            val startAngle = atan2(sy - c1y, sx - c1x)
            val endAngle = atan2(ey - c2y, ex - c2x)
            ResolvedConnector(
                routing = "curved",
                startX = sx, startY = sy,
                endX = ex, endY = ey,
                c1x = c1x, c1y = c1y, c2x = c2x, c2y = c2y,
                polyline = emptyList(),
                startAngle = startAngle,
                endAngle = endAngle,
                labelX = labelX,
                labelY = labelY,
            )
        }
    }
}

// --- Pure Kotlin JSON parser (works identically on Android & JVM unit tests) ---

internal fun parseCanvasBoard(json: JSONObject): CanvasBoard = parseCanvasBoardJson(json.toString())

internal fun parseCanvasBoardJson(raw: String): CanvasBoard {
    val root = CanvasJsonParser(raw).parseValue() as? Map<*, *>
        ?: return CanvasBoard(ok = false)
    val metaMap = root["meta"] as? Map<*, *>
    val boundsMap = root["bounds"] as? Map<*, *>
    val countsMap = root["counts"] as? Map<*, *>
    val objList = root["objects"] as? List<*> ?: emptyList<Any?>()

    val counts = linkedMapOf<String, Int>()
    if (countsMap != null) {
        for ((k, v) in countsMap) {
            if (k is String) counts[k] = v.asInt(0)
        }
    }

    val objects = objList.mapNotNull { entry ->
        (entry as? Map<*, *>)?.let(::parseCanvasObject)
    }

    return CanvasBoard(
        ok = root["ok"].asBool(true),
        format = root["format"].asStr("canvas"),
        documentId = root["documentId"].asStr(""),
        title = root["title"].asStr(""),
        version = root["version"].asInt(0),
        updatedAt = root["updatedAt"].asStr(""),
        readOnly = root["readOnly"].asBool(false),
        readOnlyReason = root["readOnlyReason"].asStr(""),
        corrupt = root["corrupt"].asBool(false),
        truncated = root["truncated"].asBool(false),
        meta = CanvasMeta(
            background = metaMap?.get("background").asStr("dots").ifBlank { "dots" },
            gridSize = metaMap?.get("gridSize").asInt(24).coerceIn(8, 128),
        ),
        bounds = if (boundsMap != null) {
            CanvasBounds(
                x = boundsMap["x"].asFloat(0f),
                y = boundsMap["y"].asFloat(0f),
                width = boundsMap["width"].asFloat(0f),
                height = boundsMap["height"].asFloat(0f),
            )
        } else CanvasBounds(),
        counts = counts,
        objects = objects,
    )
}

private fun parseCanvasObject(m: Map<*, *>): CanvasObject {
    val styleMap = m["style"] as? Map<*, *>
    val cardMap = m["card"] as? Map<*, *>
    val fromMap = m["from"] as? Map<*, *>
    val toMap = m["to"] as? Map<*, *>
    val pointsList = m["points"] as? List<*>

    val style = if (styleMap != null) {
        CanvasStyle(
            noteColor = styleMap["noteColor"].asStr(""),
            fillColor = styleMap["fillColor"].asStr(""),
            strokeColor = styleMap["strokeColor"].asStr(""),
            textColor = styleMap["textColor"].asStr(""),
            strokeWidth = styleMap["strokeWidth"].asFloat(0f),
            opacity = styleMap["opacity"].asFloat(1f).coerceIn(0f, 1f),
            fontSize = styleMap["fontSize"].asFloat(0f),
            fontFamily = styleMap["fontFamily"].asStr(""),
            textAlign = styleMap["textAlign"].asStr(""),
            cornerRadius = styleMap["cornerRadius"].asFloat(-1f),
            dash = styleMap["dash"].asStr(""),
        )
    } else CanvasStyle()

    val card = if (cardMap != null) {
        CanvasCardInfo(
            status = cardMap["status"].asStr(""),
            fileKind = cardMap["fileKind"].asStr(""),
            fileTitle = cardMap["fileTitle"].asStr(""),
            excerpt = cardMap["excerpt"].asStr(""),
            targetLabel = cardMap["targetLabel"].asStr(""),
            slideCount = cardMap["slideCount"].asInt(0),
            sheetName = cardMap["sheetName"].asStr(""),
            rangeRef = cardMap["rangeRef"].asStr(""),
            chartId = cardMap["chartId"].asStr(""),
            chartType = cardMap["chartType"].asStr(""),
            chartTitle = cardMap["chartTitle"].asStr(""),
            chartSvg = cardMap["chartSvg"].asStr(""),
            host = cardMap["host"].asStr(""),
            mediaKind = cardMap["mediaKind"].asStr(""),
            mime = cardMap["mime"].asStr(""),
            thumbData = cardMap["thumbData"].asStr(""),
        )
    } else null

    val from = fromMap?.let {
        CanvasConnectorEnd(
            x = it["x"].asFloat(0f),
            y = it["y"].asFloat(0f),
            objectId = it["objectId"].asStr(""),
            side = it["side"].asStr(""),
        )
    }

    val to = toMap?.let {
        CanvasConnectorEnd(
            x = it["x"].asFloat(0f),
            y = it["y"].asFloat(0f),
            objectId = it["objectId"].asStr(""),
            side = it["side"].asStr(""),
        )
    }

    val points = if (pointsList != null) {
        pointsList.mapNotNull { item ->
            val tuple = item as? List<*> ?: return@mapNotNull null
            if (tuple.size < 2) return@mapNotNull null
            CanvasStrokePoint(
                x = tuple[0].asFloat(0f),
                y = tuple[1].asFloat(0f),
                pressure = tuple.getOrNull(2).asFloat(0.5f),
            )
        }
    } else emptyList()

    return CanvasObject(
        id = m["id"].asStr(""),
        type = m["type"].asStr(""),
        x = m["x"].asFloat(0f),
        y = m["y"].asFloat(0f),
        width = m["width"].asFloat(0f),
        height = m["height"].asFloat(0f),
        rotation = m["rotation"].asFloat(0f),
        locked = m["locked"].asBool(false),
        frameId = m["frameId"].asStr(""),
        text = m["text"].asStr(""),
        dir = m["dir"].asStr(""),
        title = m["title"].asStr(""),
        description = m["description"].asStr(""),
        label = m["label"].asStr(""),
        shape = m["shape"].asStr(""),
        cardKind = m["cardKind"].asStr(""),
        docId = m["docId"].asStr(""),
        url = m["url"].asStr(""),
        style = style,
        card = card,
        from = from,
        to = to,
        routing = m["routing"].asStr("curved").ifBlank { "curved" },
        startArrow = m["startArrow"].asStr("none").ifBlank { "none" },
        endArrow = m["endArrow"].asStr("arrow").ifBlank { "arrow" },
        points = points,
    )
}

private fun Any?.asStr(default: String): String = when (this) {
    is String -> this
    null -> default
    else -> toString()
}

private fun Any?.asBool(default: Boolean): Boolean = when (this) {
    is Boolean -> this
    else -> default
}

private fun Any?.asInt(default: Int): Int = when (this) {
    is Number -> toInt()
    is String -> toIntOrNull() ?: default
    else -> default
}

private fun Any?.asFloat(default: Float): Float = when (this) {
    is Number -> toFloat()
    is String -> toFloatOrNull() ?: default
    else -> default
}

private class CanvasJsonParser(private val src: String) {
    private var i = 0
    private val n = src.length

    fun parseValue(): Any? {
        skipWs()
        if (i >= n) return null
        return when (src[i]) {
            '{' -> parseObject()
            '[' -> parseArray()
            '"' -> parseString()
            't' -> if (src.startsWith("true", i)) { i += 4; true } else null
            'f' -> if (src.startsWith("false", i)) { i += 5; false } else null
            'n' -> if (src.startsWith("null", i)) { i += 4; null } else null
            else -> parseNumber()
        }
    }

    private fun skipWs() {
        while (i < n && src[i] <= ' ') i++
    }

    private fun parseObject(): Map<String, Any?> {
        i++ // '{'
        val out = LinkedHashMap<String, Any?>()
        skipWs()
        if (i < n && src[i] == '}') { i++; return out }
        while (i < n) {
            skipWs()
            if (i >= n || src[i] != '"') break
            val key = parseString()
            skipWs()
            if (i < n && src[i] == ':') i++ else break
            out[key] = parseValue()
            skipWs()
            if (i < n && src[i] == ',') { i++; continue }
            if (i < n && src[i] == '}') { i++; break }
            break
        }
        return out
    }

    private fun parseArray(): List<Any?> {
        i++ // '['
        val out = ArrayList<Any?>()
        skipWs()
        if (i < n && src[i] == ']') { i++; return out }
        while (i < n) {
            out.add(parseValue())
            skipWs()
            if (i < n && src[i] == ',') { i++; continue }
            if (i < n && src[i] == ']') { i++; break }
            break
        }
        return out
    }

    private fun parseString(): String {
        i++ // '"'
        val sb = StringBuilder()
        while (i < n) {
            val c = src[i++]
            if (c == '"') break
            if (c == '\\' && i < n) {
                when (val esc = src[i++]) {
                    '"', '\\', '/' -> sb.append(esc)
                    'b' -> sb.append('\b')
                    'f' -> sb.append('\u000C')
                    'n' -> sb.append('\n')
                    'r' -> sb.append('\r')
                    't' -> sb.append('\t')
                    'u' -> if (i + 4 <= n) {
                        val code = src.substring(i, i + 4).toIntOrNull(16)
                        if (code != null) sb.append(code.toChar())
                        i += 4
                    }
                    else -> sb.append(esc)
                }
            } else {
                sb.append(c)
            }
        }
        return sb.toString()
    }

    private fun parseNumber(): Number? {
        val start = i
        if (i < n && src[i] == '-') i++
        while (i < n && src[i] in '0'..'9') i++
        var isFloat = false
        if (i < n && src[i] == '.') {
            isFloat = true
            i++
            while (i < n && src[i] in '0'..'9') i++
        }
        if (i < n && (src[i] == 'e' || src[i] == 'E')) {
            isFloat = true
            i++
            if (i < n && (src[i] == '+' || src[i] == '-')) i++
            while (i < n && src[i] in '0'..'9') i++
        }
        if (i == start) return null
        val token = src.substring(start, i)
        return if (isFloat) token.toDoubleOrNull() else token.toLongOrNull() ?: token.toDoubleOrNull()
    }
}
