package com.edzet.remote

import org.junit.Assert.assertEquals
import org.junit.Test

class WorkbookTest {
    @Test fun columnLabels() {
        assertEquals(listOf("A", "Z", "AA", "AZ", "BA", "XFD"),
            listOf(0, 25, 26, 51, 52, 16383).map(::workbookColumn))
    }

    @Test fun preserveAddressesAcrossSparseGaps() {
        assertEquals(listOf(0, 1, 2, 3, 4, 5, 6, 1048575),
            workbookAxis(setOf(1048575, 6, 0), 5))
        assertEquals((0..24).toList(), workbookAxis(setOf(24), 24))
    }

    @Test fun progressiveSliceMergeAndSheetCaching() {
        val sheets = listOf(
            SheetSliceData(index = 0, name = "Budget", rtl = false, totalRows = 300),
            SheetSliceData(index = 1, name = "Summary", rtl = true, totalRows = 50),
        )
        val state = WorkbookSliceState(version = 7, activeIndex = 0, sheets = sheets)
        assertEquals(false, state.isLoaded(0))
        assertEquals(false, state.isLoaded(1))

        // First slice: rows 0..149
        state.mergeSlice(
            sheetIndex = 0,
            rowStart = 0,
            rowCount = 150,
            totalRows = 300,
            hasMore = true,
            incomingCells = listOf(SliceCell(0, 0, "Item", 0), SliceCell(149, 2, "42", 1)),
            incomingWidths = mapOf(0 to 160),
            incomingHeights = mapOf(0 to 30),
        )
        assertEquals(true, state.isLoaded(0))
        assertEquals(false, state.isLoaded(1))
        assertEquals(150, state.nextRowStart(0))
        assertEquals(true, state.sheet(0).hasMore)
        assertEquals("Item", state.sheet(0).cells[0]?.get(0)?.text)
        assertEquals(160, state.sheet(0).widths[0])

        // Second slice: rows 150..299 with style offset remapping
        state.mergeSlice(
            sheetIndex = 0,
            rowStart = 150,
            rowCount = 150,
            totalRows = 300,
            hasMore = false,
            incomingCells = listOf(SliceCell(299, 1, "Total", 0)),
            styleOffset = 5,
        )
        assertEquals(300, state.nextRowStart(0))
        assertEquals(false, state.sheet(0).hasMore)
        assertEquals(5, state.sheet(0).cells[299]?.get(1)?.styleIndex)
        assertEquals("Item", state.sheet(0).cells[0]?.get(0)?.text)

        // Lazy load tab 1 without losing cached tab 0
        state.mergeSlice(
            sheetIndex = 1,
            rowStart = 0,
            rowCount = 50,
            totalRows = 50,
            hasMore = false,
            incomingCells = listOf(SliceCell(0, 0, "ޖުމްލަ", 0)),
        )
        assertEquals(true, state.isLoaded(0))
        assertEquals(true, state.isLoaded(1))
        assertEquals("ޖުމްލަ", state.sheet(1).cells[0]?.get(0)?.text)
    }
}
