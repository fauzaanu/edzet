package com.edzet.remote

import android.view.Gravity
import android.widget.FrameLayout
import android.widget.ScrollView
import android.widget.TextView
import androidx.core.view.descendants
import androidx.core.view.doOnLayout
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.time.Instant

class ComponentShot_UsageTest {
    private val now = Instant.parse("2026-04-03T10:00:00Z").toEpochMilli()

    private fun report() = JSONObject(
        """
        {"ok":true,"entries":[
          {"harness":"codex","label":"Codex","available":true,"quota":[
            {"period":"7d","leftPercent":47,"resetAt":"2026-04-06T14:00:00Z"}
          ]},
          {"harness":"antigravity","label":"Antigravity","available":true,"quota":[
            {"group":"Gemini Models","period":"5h","leftPercent":95,"resetAt":"2026-04-03T12:14:00Z"},
            {"group":"Gemini Models","period":"7d","leftPercent":12,"resetAt":"2026-04-04T17:00:00Z"},
            {"group":"Claude Models","period":"7d","leftPercent":5,"resetAt":"2026-04-03T10:45:00Z"}
          ]},
          {"harness":"claude","label":"Claude Code","available":false,"quota":[]}
        ]}
        """.trimIndent()
    )

    @Test fun collapsed() = capture("usage-collapsed", 260, false)

    @Test fun expanded() = capture("usage-expanded", 640, true)

    private fun capture(name: String, height: Int, expanded: Boolean) {
        ComponentShotHelper.captureBothThemes(name, widthDp = 412, heightDp = height) { ctx, _ ->
            val footer = UsageFooterView(ctx) {}.apply {
                render(report(), now)
                setExpanded(expanded)
            }
            FrameLayout(ctx).apply {
                setBackgroundColor(Palette.of(ctx).chrome)
                addView(footer, FrameLayout.LayoutParams(FULL, WRAP, Gravity.BOTTOM))
                doOnLayout {
                    assertEquals(it.height, footer.bottom)
                    val scroll = footer.descendants.filterIsInstance<ScrollView>().single()
                    assertTrue("All providers should fit", scroll.getChildAt(0).height <= scroll.height)
                    val labels = footer.descendants.filterIsInstance<TextView>().map { label -> label.text.toString() }.toList()
                    assertTrue(labels.containsAll(listOf("Codex", "Antigravity", "Claude Code", "Unavailable")))
                    if (expanded) {
                        assertEquals(4, footer.descendants.filterIsInstance<QuotaMeterBarView>().count())
                        assertTrue(labels.containsAll(listOf("Gemini Models · 5h", "95% left", "2h 14m", "5% left")))
                    } else {
                        assertEquals(2, footer.descendants.filterIsInstance<QuotaRingView>().count())
                        assertTrue(labels.containsAll(listOf("47%", "12%", "3d 4h", "1d 7h")))
                    }
                }
            }
        }
    }

    @Test fun bindingAndTones() {
        val entries = UsageEntryModel.parse(report())
        val provider = entries[1]
        val paused = UsageWindowModel("5h", 0, "Gemini Models", paused = true)
        assertEquals(provider.quota[1], bindingQuota(provider.copy(quota = listOf(paused) + provider.quota)))
        assertEquals(paused, bindingQuota(provider.copy(quota = listOf(paused))))
        assertNull(bindingQuota(entries[2]))
        assertEquals(QuotaTone.None, quotaTone(paused))
        assertEquals(QuotaTone.Healthy, quotaTone(UsageWindowModel("5h", 26)))
        assertEquals(QuotaTone.Warn, quotaTone(UsageWindowModel("5h", 25)))
        assertEquals(QuotaTone.Warn, quotaTone(UsageWindowModel("5h", 11)))
        assertEquals(QuotaTone.Danger, quotaTone(UsageWindowModel("5h", 10)))
        assertEquals("0m", usageCountdown(now - 60_000, now))
        assertEquals("1h 0m", usageCountdown(now + 3_570_000, now))
    }
}
