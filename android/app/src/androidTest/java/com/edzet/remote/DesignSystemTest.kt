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
                done("auto", false, null)
                check(!closed)
                panel.descendants.single { it.contentDescription == "Close" }.performClick()
                check(closed && results.isEmpty())
                val disabled = ui.segmentedControl("Disabled", listOf("Manual", "Auto"), 0, enabled = false) {}
                check(disabled.descendants.all { !it.isEnabled })
                check(disabled.descendants.filterIsInstance<RadioButton>().all { it.currentTextColor == ui.p.quiet })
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
                    check(panel.descendants.none { it is CheckBox })
                    check(panel.descendants.filterIsInstance<TextView>().any { it.text == names.first() })
                }
                if (state == "filtered") {
                    panel.descendants.filterIsInstance<EditText>().single().setText("missing")
                    check(panel.descendants.filterIsInstance<TextView>().any { it.text == ChatOptionsCopy.noMatch })
                }
                panel.doOnLayout {
                    check(radio("Manual").height >= ui.dp(48))
                    check(radio("Auto").width >= ui.dp(48))
                    if (state == "manual") {
                        val rows = panel.descendants.filterIsInstance<CheckBox>().toList()
                        check(rows.count { it.isChecked } == 1)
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
