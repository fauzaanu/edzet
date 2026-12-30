package com.edzet.remote

import android.view.View
import android.widget.CheckBox
import android.widget.EditText
import android.widget.RadioButton
import android.widget.TextView
import androidx.core.view.descendants
import androidx.core.view.doOnLayout
import org.json.JSONArray
import org.json.JSONObject
import org.junit.Test

class DesignSystemTest {
    @Test fun chatOptions() {
        val names = listOf("island-notes", "ދިވެހި ލިޔުން", "copy-edit", "citations", "layout", "summaries")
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
