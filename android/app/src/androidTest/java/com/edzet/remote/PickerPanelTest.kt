package com.edzet.remote

import android.content.res.Configuration
import android.graphics.Bitmap
import android.graphics.Canvas
import android.view.ContextThemeWrapper
import android.view.View
import android.view.ViewGroup
import android.widget.TextView
import androidx.test.platform.app.InstrumentationRegistry
import java.io.File
import org.junit.Test

class PickerPanelTest {
    private fun View.tree(): List<View> = listOf(this) + if (this is ViewGroup)
        (0 until childCount).flatMap { getChildAt(it).tree() } else emptyList()

    @Test fun pickerStates() {
        val runner = InstrumentationRegistry.getInstrumentation()
        runner.runOnMainSync {
            for ((name, width) in listOf("light" to 412, "dark" to 320)) {
                val config = Configuration(runner.targetContext.resources.configuration)
                config.screenWidthDp = width
                config.uiMode = if (name == "light") Configuration.UI_MODE_NIGHT_NO else Configuration.UI_MODE_NIGHT_YES
                val context = runner.targetContext.createConfigurationContext(config)
                val isolated = object : ContextThemeWrapper(context, R.style.AppTheme) {
                    override fun getSharedPreferences(key: String, mode: Int) =
                        super.getSharedPreferences("picker_test_$key", mode)
                }
                isolated.getSharedPreferences("edzet_chat_models", 0).edit().clear().apply()
                with(StudioUi(isolated)) {
                    val gemini = ChatChoice("antigravity", "Antigravity", quotaLeft = 88)
                    val claude = ChatChoice("claude", "Claude Code", quotaLeft = 15)
                    val codex = ChatChoice("codex", "Codex", quotaLeft = 4)
                    val other = ChatChoice("plugin", "OpenRouter", available = false, source = "plugin")
                    val providers = listOf(gemini, claude, codex, other)
                    val search = field("")
                    var chosen: ChatSettings? = null
                    val picker = ChatPicker(ctx, providers, ChatSettings("codex", "gpt", "low"), search) { option, level ->
                        chosen = option.choice(level)
                    }
                    val panel = picker.panel
                    fun capture(state: String) {
                        panel.measure(View.MeasureSpec.makeMeasureSpec(dp(width - 16), View.MeasureSpec.EXACTLY),
                            View.MeasureSpec.makeMeasureSpec(dp(600), View.MeasureSpec.AT_MOST))
                        panel.layout(0, 0, panel.measuredWidth, panel.measuredHeight)
                        // Detached EditText normally scrolls its RTL layout into view in this pass.
                        search.onPreDraw()
                        val bitmap = Bitmap.createBitmap(panel.width, panel.height, Bitmap.Config.ARGB_8888)
                        panel.draw(Canvas(bitmap))
                        File(ctx.filesDir, "picker-$name-$state.png").outputStream().use {
                            check(bitmap.compress(Bitmap.CompressFormat.PNG, 100, it))
                        }
                        bitmap.recycle()
                    }
                    fun click(title: String) {
                        check(panel.tree().firstOrNull { it.isClickable &&
                            (it.contentDescription == title || (it is TextView && it.text == title)) }?.performClick() == true) {
                            "Cannot find $title"
                        }
                    }
                    capture("loading")
                    val levels = listOf("low", "medium", "high", "extra", "max")
                    val default = ChatModel("", "Default", emptyList())
                    picker.catalog.append(gemini, "", listOf(default,
                        ChatModel("gemini-hydrogen", "Gemini 4 Hydrogen", levels),
                        ChatModel("gemini-flash", "Gemini 3.5 Flash", emptyList())), "")
                    picker.catalog.append(claude, "", listOf(default, ChatModel("haiku", "Haiku", levels.take(3))), "")
                    picker.catalog.append(codex, "", listOf(default, ChatModel("gpt", "GPT-6.3-Astra", levels, pinned = true)), "")
                    picker.render()
                    capture("all")
                    val list = panel.tree().filterIsInstance<android.widget.ListView>().single()
                    check(list.height >= dp(80) && list.childCount >= 3)
                    check(panel.tree().filterIsInstance<TextView>().any { it.text == "Best Dhivehi" })
                    click("Picks")
                    capture("picks")
                    click("Pinned")
                    capture("pinned")
                    click("Unpin GPT-6.3-Astra")
                    capture("unpinned")
                    click("Dhivehi")
                    capture("dhivehi")
                    click("Claude Code models")
                    capture("provider")
                    click("OpenRouter models")
                    capture("setup")
                    click("All")
                    search.setText("cheapest")
                    capture("search")
                    click("High")
                    check(chosen == ChatSettings("claude", "haiku", "high", true))
                    capture("selected")
                    click("Pin Haiku")
                    click("Pinned")
                    capture("favorite")
                    check(panel.tree().any { it.contentDescription == "Unpin Haiku" })
                    click("Clear search")
                    search.setText("ދިވެހި")
                    capture("empty")
                    click("Show all")
                    picker.refresh(providers, chosen!!, force = true)
                    for (source in providers.filter { it.available }) picker.catalog.append(source, "", null, "")
                    picker.render()
                    capture("error")
                    picker.beginRefresh()
                    capture("refresh")
                    picker.refresh(listOf(codex), chosen!!, force = true)
                    picker.catalog.append(codex, "", listOf(default) + (1..12).map {
                        ChatModel("model-$it", "Very long model name for a research project $it", emptyList())
                    }, "")
                    picker.render()
                    capture("shortlist")
                    list.setSelection(list.count - 1)
                    capture("shortlist-end")
                    val more = list.childCount - 1
                    check((list.getChildAt(more) as TextView).text == "7 more models")
                    search.dispatchKeyEvent(android.view.KeyEvent(0L, 0L, android.view.KeyEvent.ACTION_DOWN,
                        android.view.KeyEvent.KEYCODE_7, 0, android.view.KeyEvent.META_CTRL_ON))
                    capture("expanded")
                    check(list.count == 14)
                    val enter = android.view.KeyEvent.KEYCODE_ENTER
                    search.dispatchKeyEvent(android.view.KeyEvent(android.view.KeyEvent.ACTION_DOWN, enter))
                    check(chosen == ChatSettings("codex", "", "", true))
                    search.setText("12")
                    capture("hidden")
                    search.dispatchKeyEvent(android.view.KeyEvent(android.view.KeyEvent.ACTION_DOWN, enter))
                    check(chosen == ChatSettings("codex", "model-12", "", true))
                    search.text.clear()
                    picker.refresh(emptyList(), chosen!!, force = true)
                    capture("none")
                }
            }
        }
    }
}
