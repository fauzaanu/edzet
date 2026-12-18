package com.edzet.remote

import org.json.JSONArray
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class RemoteProjectsJsonTest {
    @Test fun parsesDesktopProjectsList() {
        val reply = JSONObject()
            .put("ok", true)
            .put("activeProjectId", "p1")
            .put("projects", JSONArray()
                .put(JSONObject().put("id", "p1").put("name", "First").put("documents", 3).put("active", true))
                .put(JSONObject().put("id", "v:deadbeef01234567").put("name", "Second").put("documents", 0).put("active", false)))

        val projects = reply.desktopProjects()
        assertEquals(2, projects.size)
        assertEquals(DesktopProject("p1", "First", 3, true), projects[0])
        assertEquals(DesktopProject("v:deadbeef01234567", "Second", 0, false), projects[1])
    }

    @Test fun parsesNoProjectListResponse() {
        val reply = JSONObject()
            .put("ok", true)
            .put("noProject", true)
            .put("projectId", "")
            .put("projectName", "")
            .put("folders", JSONArray())
            .put("files", JSONArray())

        val project = reply.project()
        assertTrue(project.noProject)
        assertEquals("", project.id)
        assertEquals("", project.name)
        assertTrue(project.files.isEmpty())
    }

    @Test fun buildRemoteRequestJsonMatchesSendRichNowRules() {
        val current = Project("p1", "First", emptyList())
        val projectsMsg = buildRemoteRequestJson("projects", current, null, emptyMap())
        assertEquals("projects", projectsMsg.getString("op"))
        assertFalse(projectsMsg.has("projectId"))

        val switchMsg = buildRemoteRequestJson("switchProject", current, null, mapOf("projectId" to "p2"))
        assertEquals("switchProject", switchMsg.getString("op"))
        assertEquals("p2", switchMsg.getString("projectId"))
    }
}
