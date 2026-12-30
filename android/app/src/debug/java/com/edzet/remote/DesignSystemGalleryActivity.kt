package com.edzet.remote

import android.os.Bundle
import android.view.View
import android.widget.RadioButton
import androidx.appcompat.app.AppCompatActivity
import androidx.appcompat.app.AppCompatDelegate
import androidx.core.view.ViewCompat
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.descendants

/** Launch with adb shell am start -n com.edzet.remote/.DesignSystemGalleryActivity */
class DesignSystemGalleryActivity : AppCompatActivity() {
    private var bilingual = false

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        WindowCompat.setDecorFitsSystemWindows(window, false)
        bilingual = savedInstanceState?.getBoolean("bilingual") ?: false
        with(GalleryComponents(this, bilingual)) {
            val root = column().apply {
                setBackgroundColor(p.canvas)
                addView(toolbar("Edzet components") { finish() }, FULL, WRAP)
                addView(row().apply {
                    inset(12)
                    addView(segmentedControl("Theme", listOf("Light", "Dark"), if (p.dark) 1 else 0) {
                        delegate.localNightMode = if (it == 1) AppCompatDelegate.MODE_NIGHT_YES
                            else AppCompatDelegate.MODE_NIGHT_NO
                    })
                    fill(column())
                    addView(segmentedControl("Sample text", listOf("English", "Bilingual"), if (bilingual) 1 else 0) {
                        bilingual = it == 1
                        recreate()
                    })
                    descendants.filterIsInstance<RadioButton>().forEach {
                        it.setPaddingRelative(dp(8), 0, dp(8), 0)
                    }
                }, FULL, WRAP)
                addView(divider())
                scroll(12).apply {
                    // Let Android restore the scroll position when either selector recreates the activity.
                    (parent as View).id = android.R.id.list
                    for (component in GalleryComponent.entries) {
                        space(16)
                        label(component.label, TypeScale.TitleMedium).isAccessibilityHeading = true
                        space(EdzetUi.UI_SPACING)
                        addView(sample(component), FULL, WRAP)
                    }
                    space(16)
                    label("Loading", TypeScale.TitleMedium).isAccessibilityHeading = true
                    addView(skeletonCanvas(), FULL, WRAP)
                }
            }
            // Unstyled native RadioButtons default to non-clickable on API 35.
            root.descendants.filterIsInstance<RadioButton>().filter { it.isEnabled }.forEach {
                it.isClickable = true
                it.isFocusable = true
            }
            ViewCompat.setOnApplyWindowInsetsListener(root) { view, insets ->
                val safe = insets.getInsets(WindowInsetsCompat.Type.systemBars() or
                    WindowInsetsCompat.Type.displayCutout() or WindowInsetsCompat.Type.ime())
                view.setPadding(safe.left, safe.top, safe.right, safe.bottom)
                insets
            }
            setContentView(root)
        }
    }

    override fun onSaveInstanceState(outState: Bundle) {
        outState.putBoolean("bilingual", bilingual)
        super.onSaveInstanceState(outState)
    }
}
