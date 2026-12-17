package com.edzet.remote

import android.graphics.Bitmap
import android.graphics.Canvas
import android.view.ContextThemeWrapper
import android.view.View.MeasureSpec
import androidx.test.platform.app.InstrumentationRegistry
import java.io.File
import org.junit.Test

class ChatModelButtonTest {
    @Test fun selectionFitsBesideActions() {
        val runner = InstrumentationRegistry.getInstrumentation()
        runner.runOnMainSync {
            with(StudioUi(ContextThemeWrapper(runner.targetContext, R.style.AppTheme))) {
                val picker = ChatModelButton(ctx)
                val action = button("Send", 0) {}
                val frame = row().apply {
                    isBaselineAligned = false
                    setBackgroundColor(p.paper)
                    inset(16)
                    fill(picker)
                    addView(action)
                }
                for (width in listOf(320, 412)) for (long in listOf(false, true)) {
                    val provider = if (long) "A very long provider name" else "OpenRouter"
                    val model = if (long) "Research model with extended context v3" else "Gemini Survey"
                    picker.selection(provider, model, "Medium")
                    action.text = if (long) "Stopping…" else "Send"
                    frame.measure(MeasureSpec.makeMeasureSpec(dp(width), MeasureSpec.EXACTLY),
                        MeasureSpec.makeMeasureSpec(0, MeasureSpec.UNSPECIFIED))
                    frame.layout(0, 0, frame.measuredWidth, frame.measuredHeight)
                    check(picker.contentDescription == "$provider · $model · Medium")
                    check(picker.text.contains("Medium"))
                    check(if (long) picker.text.contains("Research") && picker.text.endsWith("v3")
                        else picker.text.contains(model) && picker.text.contains(provider)) { "$width $long ${picker.text}" }
                    check(picker.lineCount in 1..2 && picker.layout.height <= picker.height)
                    check(action.right <= frame.width - frame.paddingRight && action.lineCount == 1)
                    val bitmap = Bitmap.createBitmap(frame.width, frame.height, Bitmap.Config.ARGB_8888)
                    frame.draw(Canvas(bitmap))
                    File(ctx.filesDir, "composer-$width-$long.png").outputStream().use {
                        check(bitmap.compress(Bitmap.CompressFormat.PNG, 100, it))
                    }
                    bitmap.recycle()
                }
            }
        }
    }
}
