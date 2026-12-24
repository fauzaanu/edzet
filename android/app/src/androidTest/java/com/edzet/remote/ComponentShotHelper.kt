package com.edzet.remote

import android.content.Context
import android.content.res.Configuration
import android.graphics.Bitmap
import android.graphics.Canvas
import android.view.ContextThemeWrapper
import android.view.View
import androidx.test.platform.app.InstrumentationRegistry
import java.io.File

/**
 * Shared headless screenshot helper for isolated Android component visual review.
 * Renders detached Views at realistic phone (412x892dp) or custom dimensions in
 * both light and dark themes and saves PNGs under `filesDir/component-shots/`.
 */
internal object ComponentShotHelper {
    fun captureBothThemes(
        name: String,
        widthDp: Int = 412,
        heightDp: Int = 892,
        build: (ctx: Context, dark: Boolean) -> View,
    ) {
        val runner = InstrumentationRegistry.getInstrumentation()
        runner.runOnMainSync {
            val base = runner.targetContext
            val outDir = File(base.filesDir, "component-shots").apply { mkdirs() }
            for (dark in listOf(false, true)) {
                val config = Configuration(base.resources.configuration).apply {
                    uiMode = (uiMode and Configuration.UI_MODE_NIGHT_MASK.inv()) or
                        if (dark) Configuration.UI_MODE_NIGHT_YES else Configuration.UI_MODE_NIGHT_NO
                    screenWidthDp = widthDp
                    screenHeightDp = heightDp
                }
                val ctx = ContextThemeWrapper(base.createConfigurationContext(config), R.style.AppTheme)
                val palette = Palette.of(ctx)
                check(palette.dark == dark) { "Expected dark=$dark palette" }
                val density = ctx.resources.displayMetrics.density
                val wPx = (widthDp * density + 0.5f).toInt()
                val hPx = (heightDp * density + 0.5f).toInt()
                val view = build(ctx, dark)
                view.measure(
                    View.MeasureSpec.makeMeasureSpec(wPx, View.MeasureSpec.EXACTLY),
                    View.MeasureSpec.makeMeasureSpec(hPx, View.MeasureSpec.EXACTLY),
                )
                view.layout(0, 0, view.measuredWidth, view.measuredHeight)
                val bitmap = Bitmap.createBitmap(
                    view.width.coerceAtLeast(1),
                    view.height.coerceAtLeast(1),
                    Bitmap.Config.ARGB_8888,
                )
                val canvas = Canvas(bitmap)
                canvas.drawColor(palette.chrome)
                view.draw(canvas)
                val theme = if (dark) "dark" else "light"
                File(outDir, "$name-$theme.png").outputStream().use {
                    check(bitmap.compress(Bitmap.CompressFormat.PNG, 100, it))
                }
                bitmap.recycle()
            }
        }
    }
}
