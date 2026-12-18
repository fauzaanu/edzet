package com.edzet.remote

import org.junit.Assert.*
import org.junit.Test

class RemoteCacheTest {
    @Test fun boundedLruEvictsLeastRecentlyUsedAndRespectsTouch() {
        val cache = RemoteCache(maxBytes = 1000)
        val k1 = RemoteCache.Key("p1", "d1", 1, "pages", "page:0")
        val k2 = RemoteCache.Key("p1", "d1", 1, "pages", "page:1")
        val k3 = RemoteCache.Key("p1", "d1", 1, "pages", "page:2")

        cache.put(k1, RemoteCache.Entry.Bytes(ByteArray(400)))
        cache.put(k2, RemoteCache.Entry.Bytes(ByteArray(400)))
        assertEquals(800, cache.sizeBytes())
        assertEquals(2, cache.entryCount())

        // Touch k1 so k2 becomes least-recently-used
        assertNotNull(cache.getBytes(k1))

        cache.put(k3, RemoteCache.Entry.Bytes(ByteArray(400)))
        assertEquals(800, cache.sizeBytes())
        assertNotNull(cache.getBytes(k1))
        assertNull(cache.getBytes(k2))
        assertNotNull(cache.getBytes(k3))
    }

    @Test fun versionSeparationAndInvalidationOnDocProjectAndClear() {
        val cache = RemoteCache(maxBytes = 4096)
        val v1 = RemoteCache.Key("p1", "docA", 1, "source")
        val v2 = RemoteCache.Key("p1", "docA", 2, "source")
        val otherDoc = RemoteCache.Key("p1", "docB", 1, "html")
        val otherProj = RemoteCache.Key("p2", "docC", 1, "html")

        cache.put(v1, RemoteCache.Entry.Json("""{"ok":true,"v":1}"""))
        cache.put(v2, RemoteCache.Entry.Json("""{"ok":true,"v":2}"""))
        cache.put(otherDoc, RemoteCache.Entry.Json("""{"ok":true,"doc":"B"}"""))
        cache.put(otherProj, RemoteCache.Entry.Json("""{"ok":true,"proj":"p2"}"""))

        assertNotEquals(cache.getJson(v1), cache.getJson(v2))

        cache.invalidateDocument("p1", "docA")
        assertNull(cache.getJson(v1))
        assertNull(cache.getJson(v2))
        assertNotNull(cache.getJson(otherDoc))

        cache.invalidateProject("p1")
        assertNull(cache.getJson(otherDoc))
        assertNotNull(cache.getJson(otherProj))

        cache.clear()
        assertEquals(0, cache.sizeBytes())
        assertEquals(0, cache.entryCount())
    }

    @Test fun skipsOversizedSingleEntry() {
        val cache = RemoteCache(maxBytes = 1000)
        val huge = RemoteCache.Key("p1", "d1", 1, "pages", "page:0")
        cache.put(huge, RemoteCache.Entry.Bytes(ByteArray(600)))
        assertNull(cache.getBytes(huge))
        assertEquals(0, cache.sizeBytes())
    }
}
