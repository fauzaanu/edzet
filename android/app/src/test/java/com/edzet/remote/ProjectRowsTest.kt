package com.edzet.remote

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ProjectRowsTest {
    private val project = Project("id", "Project", listOf("a", "b", "c", "d").map {
        Document(it, it, "note")
    }, activeId = "b")

    private fun List<ProjectRow>.ids() = filterIsInstance<ProjectRow.File>().map { it.doc.id }

    @Test fun focusedFilesKeepPinsThenWorkThenActiveWithoutDuplicates() {
        val rows = project.rows(Filter(), setOf("d"), true, emptyMap(), setOf("c", "d"))
        assertEquals(listOf("d", "c", "b"), rows.ids())
        assertEquals(ProjectRow.ShowAll, rows.last())
        assertEquals(listOf("a", "b", "c", "d"), project.rows(Filter(), emptySet(), false, emptyMap()).ids())
    }

    @Test fun searchGroupsTitlesAndOrdersBodyByProject() {
        val hits = linkedMapOf("c" to "b", "a" to "b", "b" to "b", "foreign" to "b")
        val rows = project.rows(Filter("b"), setOf("c"), true, hits)
        assertEquals(listOf("b", "a", "c"), rows.ids())
    }

    @Test fun canvasFileTypeAndNonPagedBehavior() {
        val canvasDoc = Document("c1", "Mind map", "canvas")
        val noteDoc = Document("n1", "Field notes", "note")
        assertEquals(ProjectFileType.CANVAS, canvasDoc.fileType)
        assertEquals("Canvas", canvasDoc.fileType.label)
        assertEquals("canvas", canvasDoc.fileType.kind)
        assertFalse(canvasDoc.paged)
        assertTrue(noteDoc.paged)
    }
}
