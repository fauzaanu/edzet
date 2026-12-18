package com.edzet.remote

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class CanvasSceneTest {

    @Test fun parseAllSevenObjectTypesAndFlags() {
        val raw = """
        {
          "ok": true,
          "format": "canvas",
          "documentId": "canvas-1",
          "title": "Architecture Board",
          "version": 12,
          "updatedAt": "2026-06-01T10:00:00Z",
          "readOnly": true,
          "readOnlyReason": "Locked on desktop",
          "corrupt": false,
          "truncated": true,
          "meta": { "background": "dots", "gridSize": 24 },
          "bounds": { "x": -100, "y": -50, "width": 900, "height": 600 },
          "counts": { "note": 1, "text": 1, "card": 1, "frame": 1, "connector": 1, "shape": 1, "stroke": 1 },
          "objects": [
            {
              "id": "f1",
              "type": "frame",
              "x": 0, "y": 0, "width": 500, "height": 400,
              "title": "Overview Frame",
              "style": { "fillColor": "#eef0f4", "strokeColor": "#cbd5e1", "cornerRadius": 16 }
            },
            {
              "id": "n1",
              "type": "note",
              "x": 40, "y": 60, "width": 220, "height": 140,
              "frameId": "f1",
              "text": "ދިވެހި ނޯޓު",
              "dir": "rtl",
              "locked": false,
              "style": { "noteColor": "yellow", "fontSize": 15 }
            },
            {
              "id": "t1",
              "type": "text",
              "x": 300, "y": 60, "width": 160, "height": 48,
              "text": "ދިވެހި ލިޔުން",
              "style": { "textColor": "#1b1d21", "fontFamily": "sans", "textAlign": "center" }
            },
            {
              "id": "s1",
              "type": "shape",
              "x": 40, "y": 240, "width": 180, "height": 100,
              "shape": "diamond",
              "label": "Decision",
              "style": { "fillColor": "#fbf0cf", "strokeColor": "#c49a3a", "dash": "dashed", "strokeWidth": 2 }
            },
            {
              "id": "c1",
              "type": "card",
              "x": 280, "y": 220, "width": 200, "height": 140,
              "cardKind": "document",
              "docId": "doc-42",
              "title": "Field Notes",
              "card": {
                "status": "ok",
                "fileKind": "note",
                "fileTitle": "Field Notes",
                "excerpt": "Summary excerpt",
                "targetLabel": "Section 1",
                "slideCount": 0
              }
            },
            {
              "id": "conn1",
              "type": "connector",
              "routing": "curved",
              "startArrow": "none",
              "endArrow": "arrow",
              "label": "feeds",
              "from": { "objectId": "n1", "side": "right", "x": 260, "y": 130 },
              "to": { "objectId": "c1", "side": "left", "x": 280, "y": 290 }
            },
            {
              "id": "st1",
              "type": "stroke",
              "x": 10, "y": 20,
              "style": { "strokeColor": "#1355ac", "strokeWidth": 3 },
              "points": [[0, 0, 0.5], [15, 20, 0.7], [40, 25, 0.4]]
            }
          ]
        }
        """.trimIndent()

        val board = parseCanvasBoardJson(raw)
        assertTrue(board.ok)
        assertEquals("canvas", board.format)
        assertEquals("canvas-1", board.documentId)
        assertEquals("Architecture Board", board.title)
        assertEquals(12, board.version)
        assertTrue(board.readOnly)
        assertEquals("Locked on desktop", board.readOnlyReason)
        assertFalse(board.corrupt)
        assertTrue(board.truncated)
        assertEquals("dots", board.meta.background)
        assertEquals(24, board.meta.gridSize)
        assertEquals(7, board.objects.size)
        assertEquals(1, board.counts["note"])
        assertEquals(1, board.counts["stroke"])

        val note = board.byId["n1"]!!
        assertEquals("rtl", note.dir)
        assertTrue(note.isRtl())
        assertEquals("yellow", note.style.noteColor)

        val thaanaText = board.byId["t1"]!!
        assertEquals("", thaanaText.dir)
        assertTrue(thaanaText.isRtl()) // auto-detected from Thaana script

        val card = board.byId["c1"]!!
        assertEquals("doc-42", card.docId)
        assertEquals("Summary excerpt", card.card?.excerpt)
        assertEquals("Section 1", card.card?.targetLabel)

        val stroke = board.byId["st1"]!!
        assertEquals(3, stroke.points.size)
        assertEquals(0.7f, stroke.points[1].pressure, 0.001f)
    }

    @Test fun parseCorruptFlag() {
        val board = parseCanvasBoardJson("""{"ok":true,"corrupt":true,"objects":[]}""")
        assertTrue(board.ok)
        assertTrue(board.corrupt)
        assertTrue(board.objects.isEmpty())
    }

    @Test fun fitCameraAndFocusObjectCameraCenterContent() {
        val bounds = CanvasBounds(x = 100f, y = 200f, width = 800f, height = 400f)
        val cam = fitCamera(bounds, viewW = 1000f, viewH = 1000f, paddingPx = 50f)
        // Available width 900 -> zoom min(900/800, 900/400) = 1.125
        assertEquals(1.125f, cam.zoom, 0.001f)
        // Center of bounds (500, 400) maps to center of viewport (500, 500)
        assertEquals(500f, cam.worldToScreenX(500f), 0.1f)
        assertEquals(500f, cam.worldToScreenY(400f), 0.1f)

        val note = CanvasObject(id = "n1", type = "note", x = 200f, y = 100f, width = 200f, height = 100f)
        val focus = focusObjectCamera(note, viewW = 800f, viewH = 600f, paddingPx = 40f)
        assertTrue(focus.zoom in 0.35f..1.75f)
        assertEquals(400f, focus.worldToScreenX(300f), 0.1f)
        assertEquals(300f, focus.worldToScreenY(150f), 0.1f)
    }

    @Test fun resolveConnectorEndpointsSupportsCurvedStraightAndElbow() {
        val a = CanvasObject(id = "a", type = "note", x = 0f, y = 0f, width = 100f, height = 100f)
        val b = CanvasObject(id = "b", type = "card", x = 300f, y = 100f, width = 100f, height = 100f)
        val byId = mapOf("a" to a, "b" to b)

        val curved = CanvasObject(
            id = "c1", type = "connector", routing = "curved",
            from = CanvasConnectorEnd(objectId = "a", side = "right"),
            to = CanvasConnectorEnd(objectId = "b", side = "left"),
        )
        val rCurved = resolveConnectorEndpoints(curved, byId)
        assertNotNull(rCurved)
        assertEquals(100f, rCurved!!.startX, 0.01f)
        assertEquals(50f, rCurved.startY, 0.01f)
        assertEquals(300f, rCurved.endX, 0.01f)
        assertEquals(150f, rCurved.endY, 0.01f)
        assertTrue(rCurved.c1x > rCurved.startX)
        assertTrue(rCurved.c2x < rCurved.endX)
        assertEquals(200f, rCurved.labelX, 0.01f)
        assertEquals(100f, rCurved.labelY, 0.01f)

        val straight = curved.copy(id = "c2", routing = "straight")
        val rStraight = resolveConnectorEndpoints(straight, byId)!!
        assertEquals(2, rStraight.polyline.size)
        assertEquals(200f, rStraight.labelX, 0.01f)
        assertEquals(100f, rStraight.labelY, 0.01f)

        val elbow = curved.copy(id = "c3", routing = "elbow")
        val rElbow = resolveConnectorEndpoints(elbow, byId)!!
        assertEquals(4, rElbow.polyline.size)
        assertEquals(200f, rElbow.polyline[1].first, 0.01f)
        assertEquals(50f, rElbow.polyline[1].second, 0.01f)
        assertEquals(200f, rElbow.polyline[2].first, 0.01f)
        assertEquals(150f, rElbow.polyline[2].second, 0.01f)
    }

    @Test fun hitTestPrioritizesCardsAndNotesOverFramesFrontToBack() {
        val frame = CanvasObject(id = "frame", type = "frame", x = 0f, y = 0f, width = 500f, height = 400f, title = "Group")
        val note = CanvasObject(id = "note", type = "note", x = 50f, y = 50f, width = 200f, height = 150f)
        val card = CanvasObject(id = "card", type = "card", x = 150f, y = 100f, width = 200f, height = 150f)
        // Even if frame appears AFTER note/card in array, cards & notes win over frames.
        val board = CanvasBoard(objects = listOf(note, card, frame))

        // Overlap of note + card + frame -> topmost card wins
        assertEquals("card", board.hitTest(180f, 120f)?.id)
        // Inside note + frame only -> note wins
        assertEquals("note", board.hitTest(70f, 70f)?.id)
        // Inside frame only -> frame wins
        assertEquals("frame", board.hitTest(450f, 350f)?.id)
        // Frame floating header pill -> frame wins
        assertEquals("frame", board.hitTest(40f, -12f)?.id)
        // Outside everything -> null
        assertNull(board.hitTest(700f, 700f))
    }

    @Test fun transportKindClassifiesWifiQuickTunnelAndNamedTunnel() {
        assertEquals(TransportKind.LOCAL_WIFI, TransportKind.fromOrigin("ws://192.168.1.42:54321"))
        assertEquals(TransportKind.LOCAL_WIFI, TransportKind.fromOrigin("ws://127.0.0.1:8080/v1/phone"))
        assertEquals(
            TransportKind.CLOUDFLARE_QUICK,
            TransportKind.fromOrigin("wss://amber-reef-coral.trycloudflare.com/v1/phone"),
        )
        assertEquals(
            TransportKind.SECURE_TUNNEL,
            TransportKind.fromOrigin("wss://remote.edzet.com/v1/phone"),
        )
        assertEquals("remote.edzet.com", TransportKind.hostFromOrigin("wss://remote.edzet.com:443/v1/phone"))
        assertTrue("canvas_v1" in CLIENT_CAPS)
    }

    @Test fun safeUrlValidationAndCanvasCache() {
        assertTrue(isSafeCanvasUrl("https://edzet.com/docs"))
        assertTrue(isSafeCanvasUrl("http://localhost:3000"))
        assertFalse(isSafeCanvasUrl("javascript:alert(1)"))
        assertFalse(isSafeCanvasUrl("file:///etc/passwd"))
        assertFalse(isSafeCanvasUrl(""))

        val cache = RemoteCache()
        cache.putCanvas("p1", "c1", 4, """{"ok":true,"objects":[]}""")
        assertEquals("""{"ok":true,"objects":[]}""", cache.getCanvas("p1", "c1", 4))
        assertNull(cache.getCanvas("p1", "c1", 5))
    }

    @Test fun parseChartCardFieldsAndPrimaryTitle() {
        val raw = """
        {
          "ok": true,
          "format": "canvas",
          "documentId": "canvas-charts",
          "title": "Charts Board",
          "version": 3,
          "objects": [
            {
              "id": "card-sankey",
              "type": "card",
              "x": 20, "y": 20, "width": 420, "height": 300,
              "cardKind": "spreadsheet",
              "docId": "sheet-1",
              "card": {
                "status": "ok",
                "fileKind": "spreadsheet",
                "fileTitle": "Finance Workbook",
                "sheetName": "Flows",
                "rangeRef": "A1:C4",
                "targetLabel": "Sankey · Flows",
                "excerpt": "3 nodes, 3 flows",
                "chartId": "ch-sankey",
                "chartType": "sankey",
                "chartTitle": "Funding Flow",
                "chartSvg": "<svg xmlns=\"http://www.w3.org/2000/svg\" viewBox=\"0 0 840 560\"></svg>"
              }
            },
            {
              "id": "card-sheet-only",
              "type": "card",
              "x": 460, "y": 20, "width": 260, "height": 180,
              "cardKind": "spreadsheet",
              "docId": "sheet-1",
              "card": {
                "status": "ok",
                "fileKind": "spreadsheet",
                "fileTitle": "Finance Workbook",
                "sheetName": "Flows",
                "rangeRef": "A1:C4"
              }
            }
          ]
        }
        """.trimIndent()

        val board = parseCanvasBoardJson(raw)
        val sankeyCard = board.byId["card-sankey"]!!
        val info = sankeyCard.card!!
        assertEquals("ch-sankey", info.chartId)
        assertEquals("sankey", info.chartType)
        assertEquals("Funding Flow", info.chartTitle)
        assertTrue(info.chartSvg.startsWith("<svg"))
        assertTrue(info.isChart)
        // Prefers chartTitle over fileTitle when card.title is empty
        assertEquals("Funding Flow", sankeyCard.primaryTitle())
        // Explicit card.title still wins when set
        assertEquals("Custom Card Title", sankeyCard.copy(title = "Custom Card Title").primaryTitle())

        val sheetOnly = board.byId["card-sheet-only"]!!
        assertFalse(sheetOnly.card!!.isChart)
        assertEquals("Finance Workbook", sheetOnly.primaryTitle())
    }

    @Test fun normalizeChartSvgForAndroidSanitizesAndValidates() {
        val withReverse = """
            <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 840 560">
              <defs><marker id="graph-arrow" orient="auto-start-reverse"><path d="M0 1 L10 5 L0 9 Z"/></marker></defs>
              <defs><marker id="arc-arrow" orient='auto-start-reverse'><path d="M0 1 L10 5 L0 9 Z"/></marker></defs>
            </svg>
        """.trimIndent()
        val normalized = normalizeChartSvgForAndroid("  $withReverse  ")
        assertTrue(normalized.startsWith("<svg"))
        assertFalse(normalized.contains("auto-start-reverse"))
        assertTrue(normalized.contains("""orient="auto""""))
        assertTrue(normalized.contains("orient='auto'"))

        // Rejects empty, blank, non-<svg, and oversized (>256 KiB) inputs
        assertEquals("", normalizeChartSvgForAndroid(""))
        assertEquals("", normalizeChartSvgForAndroid("   \n\t  "))
        assertEquals("", normalizeChartSvgForAndroid("<html><body>not svg</body></html>"))
        assertEquals("", normalizeChartSvgForAndroid("plain text"))
        val oversized = "<svg>" + "a".repeat(MAX_CHART_SVG_CHARS) + "</svg>"
        assertEquals("", normalizeChartSvgForAndroid(oversized))
    }
}
