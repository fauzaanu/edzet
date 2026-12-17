package com.edzet.remote

import android.content.res.Configuration
import android.graphics.Bitmap
import android.graphics.Canvas
import android.view.ContextThemeWrapper
import android.view.View
import android.view.ViewGroup
import android.widget.Button
import android.widget.TextView
import androidx.core.view.descendants
import androidx.test.platform.app.InstrumentationRegistry
import java.io.File
import org.junit.Test

// Never launch the camera, load a saved pairing, or capture an actual invitation.
class PairingScreensTest {
    @Test fun pairingStates() {
        val runner = InstrumentationRegistry.getInstrumentation()
        runner.runOnMainSync {
            for (night in listOf(false, true)) for (width in listOf(320, 360, 390)) {
                val config = Configuration(runner.targetContext.resources.configuration).apply {
                    uiMode = (uiMode and Configuration.UI_MODE_NIGHT_MASK.inv()) or
                        if (night) Configuration.UI_MODE_NIGHT_YES else Configuration.UI_MODE_NIGHT_NO
                    fontScale = if (width == 360) 1.3f else 1f
                    screenWidthDp = width
                    screenHeightDp = if (width == 320) 580 else 780
                }
                val context = runner.targetContext.createConfigurationContext(config)
                with(Screens(ContextThemeWrapper(context, R.style.AppTheme))) {
                    check(p.dark == night)
                    fun render(name: String, view: ViewGroup) {
                        fun exact(n: Int) = View.MeasureSpec.makeMeasureSpec(dp(n), View.MeasureSpec.EXACTLY)
                        view.measure(exact(width), exact(config.screenHeightDp))
                        view.layout(0, 0, view.measuredWidth, view.measuredHeight)
                        val labels = view.descendants.filterIsInstance<TextView>().toList()
                        check(labels.none { it.text.contains("example.invalid") })
                        labels.filterIsInstance<Button>().forEach {
                            check(it.height >= dp(48) && it.width >= dp(48))
                        }
                        if (name.startsWith("offline") || name == "retry") {
                            check(labels.single { it.text == "Retry now" }.isEnabled == (name != "retry"))
                        }
                        val bitmap = Bitmap.createBitmap(view.width, view.height, Bitmap.Config.ARGB_8888)
                        val canvas = Canvas(bitmap)
                        canvas.drawColor(p.canvas)
                        view.draw(canvas)
                        val theme = if (night) "dark" else "light"
                        File(ctx.filesDir, "pairing-$width-$theme-$name.png").outputStream().use {
                            check(bitmap.compress(Bitmap.CompressFormat.PNG, 100, it))
                        }
                        val scroll = view.descendants.filterIsInstance<android.widget.ScrollView>().firstOrNull()
                        if (scroll != null && scroll.canScrollVertically(1)) {
                            scroll.scrollTo(0, scroll.getChildAt(0).height)
                            canvas.drawColor(p.canvas)
                            view.draw(canvas)
                            File(ctx.filesDir, "pairing-$width-$theme-$name-bottom.png").outputStream().use {
                                check(bitmap.compress(Bitmap.CompressFormat.PNG, 100, it))
                            }
                        }
                        bitmap.recycle()
                    }
                    val local = Pairing("ws://example.invalid", "test", "ދިވެހި · Field notes", ByteArray(32))
                    val relay = Pairing("wss://example.invalid", "test", "ދިވެހި · Field notes", ByteArray(32))
                    render("welcome", welcome("") {})
                    render("permission", welcome("Allow camera access to scan the code. You can change this in Android settings.") {})
                    render("invalid", welcome("This code isn’t valid. Scan the QR code shown in Edzet.") {})
                    if (width == 320) {
                        render("camera", welcome("Camera unavailable. Close other camera apps and try again.") {})
                        render("network", welcome("Couldn’t reach or verify Edzet. Check your connection and scan a fresh code.") {})
                        render("save-error", welcome("Couldn’t save this connection securely. Try pairing again.") {})
                        render("load-error", welcome("Couldn’t read the saved connection. Scan a new code.") {})
                        render("remove-error", welcome("Couldn’t remove the saved connection. Revoke it on your desktop.") {})
                        render("auth-error", welcome("Pairing failed. Request a fresh code on your computer.") {})
                    }
                    render("scan", scanFrame(View(ctx)) {})
                    render("connecting", waiting("Connecting…") {})
                    render("saving", waiting("Saving connection…") {})
                    render("online", connection(local, true, false, "", {}, {}, {}))
                    render("offline", connection(relay, false, false, "", null, {}, {}))
                    render("offline-warning", connection(relay, false, false, "Open wasn’t confirmed. Check your desktop.", null, {}, {}))
                    render("retry", connection(local, false, true, "", null, {}, {}))
                    render("forget", confirmForget({}, {}))
                }
            }
        }
    }
}
