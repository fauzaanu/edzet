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
}
