package com.edzet.remote

import android.content.res.Configuration
import android.graphics.Bitmap
import android.graphics.Canvas
import android.view.ContextThemeWrapper
import android.view.KeyEvent
import android.view.View
import android.view.View.MeasureSpec
import android.view.inputmethod.BaseInputConnection
import androidx.test.platform.app.InstrumentationRegistry
import java.io.File
import org.junit.Test

class ChatModelButtonTest {
    @Test fun composerStates() {
        val runner = InstrumentationRegistry.getInstrumentation()
        runner.runOnMainSync {
            for ((theme, mode) in mapOf("day" to Configuration.UI_MODE_NIGHT_NO, "night" to Configuration.UI_MODE_NIGHT_YES)) {
                val context = runner.targetContext.createConfigurationContext(Configuration().apply { uiMode = mode })
                with(StudioUi(ContextThemeWrapper(context, R.style.AppTheme))) {
                    for (width in listOf(320, 360, 412)) {
                        val input = composerField()
                        val picker = ChatModelButton(ctx)
                        val submit = ComposerAction(ctx)
                        val notice = text("Choose an available provider to continue.", color = p.danger).apply {
                            textSize = 13f
                            setPadding(dp(2), dp(6), dp(2), dp(2))
                            visibility = View.GONE
                        }
                        val retry = button("Retry", R.drawable.ic_refresh, ButtonKind.Secondary) {}.apply { visibility = View.GONE }
                        val frame = composerPanel(input, notice, retry, picker, submit, ComposerTools(ctx, {}, {}, {}, {}))
                        frame.setBackgroundColor(p.canvas)
                        fun capture(state: String) {
                            frame.measure(MeasureSpec.makeMeasureSpec(dp(width), MeasureSpec.EXACTLY),
                                MeasureSpec.makeMeasureSpec(0, MeasureSpec.UNSPECIFIED))
                            frame.layout(0, 0, frame.measuredWidth, frame.measuredHeight)
                            check(picker.lineCount == 1 && picker.width <= (picker.parent as View).width)
                            check(submit.height == dp(48) && picker.height == dp(48) && submit.width == dp(48))
                            check(input.height in dp(56)..dp(168))
                            if (state == "idle") check(kotlin.math.abs(frame.height - dp(131)) <= 2)
                            val bitmap = Bitmap.createBitmap(frame.width, frame.height, Bitmap.Config.ARGB_8888)
                            frame.draw(Canvas(bitmap))
                            File(ctx.filesDir, "composer-$theme-$width-$state.png").outputStream().use {
                                check(bitmap.compress(Bitmap.CompressFormat.PNG, 100, it))
                            }
                            bitmap.recycle()
                        }
                        val codex = ChatChoice("codex", "Codex")
                        picker.selection(codex, "GPT-6.3-Astra", "Low")
                        check(picker.contentDescription == "Codex · GPT-6.3-Astra · Low")
                        check(!submit.isEnabled)
                        capture("idle")
                        input.requestFocus()
                        input.setText("ދިވެހި ލިޔުމެއް")
                        submit.update(false, false, false, true)
                        capture("ready")
                        var opens = 0
                        picker.setOnClickListener { opens++ }
                        input.dispatchKeyEvent(KeyEvent(0, 0, KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_SLASH, 0, KeyEvent.META_CTRL_ON))
                        check(opens == 1)
                        var clicks = 0
                        submit.setOnClickListener { clicks++ }
                        fun enter(flags: Int = 0, repeat: Int = 0) {
                            input.dispatchKeyEvent(KeyEvent(0, 0, KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_ENTER, repeat, flags))
                        }
                        enter()
                        enter(repeat = 1)
                        enter(KeyEvent.META_SHIFT_ON)
                        BaseInputConnection.setComposingSpans(input.text)
                        enter()
                        BaseInputConnection.removeComposingSpans(input.text)
                        check(clicks == 1)
                        input.text.clear()
                        picker.isEnabled = false
                        submit.update(false, true, false, false)
                        capture("sending")
                        submit.update(true, false, false, false)
                        enter()
                        check(clicks == 1 && submit.isEnabled && submit.contentDescription == "Stop")
                        capture("running")
                        submit.update(true, false, true, false)
                        check(!submit.isEnabled)
                        capture("stopping")
                        picker.isEnabled = true
                        picker.selection(ChatChoice("claude", "Claude", quotaLeft = 12), "Research model with extended context", "Medium")
                        // Detached views start in touch mode. Simulate keyboard traversal.
                        picker.isFocusableInTouchMode = true
                        check(picker.requestFocus())
                        input.setText("A draft with several lines.\n".repeat(14))
                        submit.update(false, false, false, true)
                        capture("long")
                        check(input.height == dp(168))
                        picker.selection(ChatChoice("plugin", "Another provider", quotaLeft = 4), "Survey", "")
                        input.setText("Check the reef")
                        submit.isFocusableInTouchMode = true
                        check(submit.requestFocus())
                        capture("quota")
                        picker.isPressed = true
                        submit.isPressed = true
                        capture("pressed")
                        picker.isPressed = false
                        submit.isPressed = false
                        input.requestFocus()
                        picker.selection(null, "Default", "")
                        submit.update(false, false, false, false)
                        notice.visibility = View.VISIBLE
                        retry.visibility = View.VISIBLE
                        capture("retry")
                    }
                }
            }
        }
    }
}
