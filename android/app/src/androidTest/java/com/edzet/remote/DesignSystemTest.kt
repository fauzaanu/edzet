package com.edzet.remote

import android.view.View
import android.widget.CheckBox
import android.widget.EditText
import android.widget.RadioButton
import android.widget.TextView
import androidx.core.view.descendants
import androidx.core.view.doOnLayout
import androidx.test.core.app.ActivityScenario
import org.json.JSONArray
import org.json.JSONObject
import org.junit.Test

class DesignSystemTest {
    private val names = listOf("island-notes", "ދިވެހި ލިޔުން", "copy-edit", "citations", "layout", "summaries")

    private data class ViewBounds(val x: Int, val y: Int, val w: Int, val h: Int)

    private fun boundsIn(ancestor: View, child: View): ViewBounds {
        var x = child.left
        var y = child.top
        var current = child.parent as? View
        while (current != null && current !== ancestor) {
            x += current.left
            y += current.top
            current = current.parent as? View
        }
        check(current === ancestor) { "Expected $child to be inside $ancestor" }
        return ViewBounds(x, y, child.width, child.height)
    }

    private fun layoutPanel(panel: View, widthPx: Int) {
        panel.measure(
            View.MeasureSpec.makeMeasureSpec(widthPx, View.MeasureSpec.EXACTLY),
            View.MeasureSpec.makeMeasureSpec(0, View.MeasureSpec.UNSPECIFIED),
        )
        panel.layout(0, 0, panel.measuredWidth, panel.measuredHeight)
    }

    @Test fun actionsAndThreshold() {
        // Studio buttons deliberately ignore clicks on detached views.
        ActivityScenario.launch(MainActivity::class.java).use { scenario ->
            scenario.onActivity { ctx ->
                val ui = StudioUi(ctx)
                val five = ui.optionsPanel(names.take(5), null) {}
                check(five.descendants.filterIsInstance<EditText>().single().visibility == View.GONE)
                var closed = false
                val results = mutableListOf<JSONObject>()
                val panel = ui.optionsPanel(names, null, { closed = true }) { results.add(it) }
                ctx.setContentView(panel)
                check(panel.descendants.filterIsInstance<EditText>().single().visibility == View.VISIBLE)
                fun click(label: String) {
                    panel.descendants.filterIsInstance<TextView>().single { it.text == label }.performClick()
                }
                fun done(mode: String, agents: Boolean, expected: List<String>?) {
                    click(ChatOptionsCopy.done)
                    val saved = results.single()
                    results.clear()
                    check(saved.getString("mode") == mode && saved.getBoolean("agents") == agents)
                    if (expected == null) check(saved.get("names") == JSONObject.NULL)
                    else check(saved.getJSONArray("names").toString() == JSONArray(expected).toString())
                }
                click(ChatOptionsCopy.all)
                done("manual", true, names)
                click(ChatOptionsCopy.none)
                click(ChatOptionsCopy.off)
                done("manual", false, emptyList())
                click(ChatOptionsCopy.auto)
                val autoQuick = listOf(ChatOptionsCopy.all, ChatOptionsCopy.none).map { label ->
                    panel.descendants.filterIsInstance<TextView>().single { it.text == label }
                }
                check(autoQuick.all { it.visibility == View.VISIBLE && !it.isEnabled })
                val autoRows = panel.descendants.filterIsInstance<CheckBox>().toList()
                check(autoRows.size == names.size && autoRows.all { it.isChecked && !it.isEnabled && it.currentTextColor == ui.p.muted })
                done("auto", false, null)
                click(ChatOptionsCopy.manual)
                check(autoQuick.all { it.visibility == View.VISIBLE && it.isEnabled })
                check(panel.descendants.filterIsInstance<CheckBox>().all { it.isEnabled && !it.isChecked })
                check(!closed)
                panel.descendants.single { it.contentDescription == "Close" }.performClick()
                check(closed && results.isEmpty())
                val disabled = ui.segmentedControl("Disabled", listOf("Manual", "Auto"), 0, enabled = false) {}
                check(disabled.descendants.all { !it.isEnabled })
                check(disabled.descendants.filterIsInstance<RadioButton>().all { it.currentTextColor == ui.p.quiet })
            }
        }
    }

    @Test fun zeroLayoutShiftManualAuto() {
        ActivityScenario.launch(MainActivity::class.java).use { scenario ->
            scenario.onActivity { ctx ->
                val ui = StudioUi(ctx)
                for (width in listOf(320, 620)) {
                    val current = JSONObject().put("names", JSONArray(listOf(names.first())))
                    val panel = ui.optionsPanel(names, current) {}
                    val widthPx = ui.dp(width)
                    layoutPanel(panel, widthPx)
                    fun radio(label: String) = panel.descendants.filterIsInstance<RadioButton>().single { it.text == label }
                    fun labelView(label: String) = panel.descendants.filterIsInstance<TextView>().single { it.text == label }
                    val allBtn = labelView(ChatOptionsCopy.all)
                    val noneBtn = labelView(ChatOptionsCopy.none)
                    val doneBtn = labelView(ChatOptionsCopy.done)
                    val manualRows = panel.descendants.filterIsInstance<CheckBox>().toList()
                    check(manualRows.size == names.size && manualRows.all { it.isEnabled })
                    check(manualRows.count { it.isChecked } == 1)
                    check(allBtn.visibility == View.VISIBLE && allBtn.isEnabled)
                    check(noneBtn.visibility == View.VISIBLE && noneBtn.isEnabled)
                    val panelSize = panel.width to panel.height
                    val allBounds = boundsIn(panel, allBtn)
                    val noneBounds = boundsIn(panel, noneBtn)
                    val doneBounds = boundsIn(panel, doneBtn)
                    val rowBounds = manualRows.map { boundsIn(panel, it) }
                    for (i in 1 until rowBounds.size) {
                        val gap = rowBounds[i].y - (rowBounds[i - 1].y + rowBounds[i - 1].h)
                        check(gap >= ui.dp(UI_ROW_GAP_COMPACT)) { "Expected vertical gap between skill rows at ${width}dp, got ${gap}px" }
                    }

                    radio(ChatOptionsCopy.auto).performClick()
                    layoutPanel(panel, widthPx)
                    check(panel.width to panel.height == panelSize) { "Panel shifted at ${width}dp" }
                    check(allBtn.visibility == View.VISIBLE && !allBtn.isEnabled && boundsIn(panel, allBtn) == allBounds)
                    check(noneBtn.visibility == View.VISIBLE && !noneBtn.isEnabled && boundsIn(panel, noneBtn) == noneBounds)
                    check(boundsIn(panel, doneBtn) == doneBounds)
                    val autoRows = panel.descendants.filterIsInstance<CheckBox>().toList()
                    check(autoRows.size == names.size && autoRows.all { it.isChecked && !it.isEnabled && it.currentTextColor == ui.p.muted })
                    check(autoRows.map { boundsIn(panel, it) } == rowBounds) { "Skill rows shifted at ${width}dp" }

                    radio(ChatOptionsCopy.manual).performClick()
                    layoutPanel(panel, widthPx)
                    check(panel.width to panel.height == panelSize) { "Panel shifted returning to Manual at ${width}dp" }
                    check(allBtn.isEnabled && noneBtn.isEnabled)
                    val restoredRows = panel.descendants.filterIsInstance<CheckBox>().toList()
                    check(restoredRows.all { it.isEnabled })
                    check(restoredRows.filter { it.isChecked }.map { it.text.toString() } == listOf(names.first()))
                    check(restoredRows.map { boundsIn(panel, it) } == rowBounds) { "Skill rows shifted returning to Manual at ${width}dp" }
                }
            }
        }
    }

    @Test fun chatOptions() {
        for (width in listOf(320, 620)) for (state in listOf("manual", "auto", "filtered", "empty")) {
            ComponentShotHelper.captureBothThemes("options-$width-$state", width, 672) { ctx, _ ->
                val ui = StudioUi(ctx)
                val current = JSONObject().put("names", JSONArray(listOf(names.first())))
                val panel = ui.optionsPanel(if (state == "empty") emptyList() else names, current) {}
                fun radio(label: String) = panel.descendants.filterIsInstance<RadioButton>().single { it.text == label }
                check(radio("Manual").isChecked && radio("On").isChecked)
                if (state == "auto") {
                    radio("Auto").performClick()
                    radio("Off").performClick()
                    check(radio("Auto").isChecked && radio("Off").isChecked)
                    val autoRows = panel.descendants.filterIsInstance<CheckBox>().toList()
                    check(autoRows.size == names.size && autoRows.all { it.isChecked && !it.isEnabled })
                    check(autoRows.any { it.text == names.first() })
                    val quickButtons = listOf(ChatOptionsCopy.all, ChatOptionsCopy.none).map { label ->
                        panel.descendants.filterIsInstance<TextView>().single { it.text == label }
                    }
                    check(quickButtons.all { it.visibility == View.VISIBLE && !it.isEnabled })
                }
                if (state == "filtered") {
                    panel.descendants.filterIsInstance<EditText>().single().setText("missing")
                    check(panel.descendants.filterIsInstance<TextView>().any { it.text == ChatOptionsCopy.noMatch })
                }
                panel.doOnLayout {
                    check(radio("Manual").height >= ui.dp(48))
                    check(radio("Auto").width >= ui.dp(48))
                    if (state == "manual" || state == "auto") {
                        val rows = panel.descendants.filterIsInstance<CheckBox>().toList()
                        check(rows.all { it.height >= ui.dp(48) })
                        if (state == "manual") check(rows.count { it.isChecked } == 1)
                        else check(rows.all { it.isChecked && !it.isEnabled })
                        check(rows[1].layout.getParagraphDirection(0) == -1)
                    }
                    check(panel.descendants.filterIsInstance<TextView>().any {
                        it.text == "Done" && it.visibility == View.VISIBLE && it.height >= ui.dp(48)
                    })
                }
                ui.column().apply { addView(panel, FULL, WRAP) }
            }
        }
    }
}
