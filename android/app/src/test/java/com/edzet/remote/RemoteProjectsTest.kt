package com.edzet.remote

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class RemoteProjectsTest {
    private val active = Project(id = "proj-1", name = "Drafts", files = emptyList())
    private val doc = Document(id = "doc-1", title = "Intro", kind = "note")

    @Test fun clientCapabilitiesIncludeProjects() {
        assertTrue("projects" in CLIENT_CAPS)
    }

    @Test fun projectDefaultsAndNoProjectFlag() {
        assertFalse(active.noProject)
        val empty = Project(id = "", name = "", files = emptyList(), noProject = true)
        assertTrue(empty.noProject)
        assertTrue(empty.files.isEmpty())
    }

    @Test fun desktopProjectStoresOpaqueMetadataOnly() {
        val item = DesktopProject(id = "v:0123456789abcdef", name = "Notes", documents = 4, active = true)
        assertEquals("v:0123456789abcdef", item.id)
        assertEquals("Notes", item.name)
        assertEquals(4, item.documents)
        assertTrue(item.active)
    }

    @Test fun buildRemoteRequestFieldsOmitsAutoProjectIdForDeviceLevelOps() {
        val listFields = buildRemoteRequestFields("list", active, null, mapOf("rev" to "abc"))
        assertEquals("list", listFields["op"])
        assertEquals("abc", listFields["rev"])
        assertFalse("projectId" in listFields)

        val projectsFields = buildRemoteRequestFields("projects", active, null, emptyMap())
        assertEquals(mapOf("op" to "projects"), projectsFields)

        val switchFields = buildRemoteRequestFields(
            "switchProject",
            active,
            null,
            mapOf("projectId" to "proj-2"),
        )
        assertEquals("switchProject", switchFields["op"])
        assertEquals("proj-2", switchFields["projectId"])

        val switchWithoutTarget = buildRemoteRequestFields("switchProject", active, null, emptyMap())
        assertFalse("projectId" in switchWithoutTarget)
    }

    @Test fun buildRemoteRequestFieldsIncludesProjectAndDocumentForScopedOps() {
        val sidebarFields = buildRemoteRequestFields("sidebar", active, null, mapOf("rev" to "r1"))
        assertEquals("sidebar", sidebarFields["op"])
        assertEquals("proj-1", sidebarFields["projectId"])
        assertEquals("r1", sidebarFields["rev"])

        val openFields = buildRemoteRequestFields("open", active, doc, emptyMap())
        assertEquals("open", openFields["op"])
        assertEquals("proj-1", openFields["projectId"])
        assertEquals("doc-1", openFields["documentId"])
    }
}
