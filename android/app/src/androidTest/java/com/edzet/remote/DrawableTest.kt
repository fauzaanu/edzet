package com.edzet.remote

import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Color
import androidx.test.platform.app.InstrumentationRegistry
import java.io.File
import org.junit.Test

class DrawableTest {
    @Test fun renderProjectAndTreeIcons() {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val icons = R.drawable::class.java.fields.filter {
            it.name.startsWith("project_card_") || it.name.startsWith("tree_") || it.name.startsWith("ic_")
        }
        check(icons.isNotEmpty())
        val bitmap = Bitmap.createBitmap(96, 96, Bitmap.Config.ARGB_8888)
        val canvas = Canvas(bitmap)
        fun ink(x: Int, y: Int) = Color.alpha(bitmap.getPixel(x * 4, y * 4)) > 0
        val gallery = Bitmap.createBitmap(5 * 120, (icons.size + 4) / 5 * 120, Bitmap.Config.ARGB_8888)
        val thumbnails = Canvas(gallery)
        thumbnails.drawColor(Color.WHITE)
        for ((index, field) in icons.sortedBy { it.name }.withIndex()) {
            val id = field.getInt(null)
            val icon = checkNotNull(context.getDrawable(id))
            icon.setBounds(0, 0, bitmap.width, bitmap.height)
            bitmap.eraseColor(Color.TRANSPARENT)
            icon.draw(canvas)
            thumbnails.drawBitmap(bitmap, (index % 5) * 120f + 12, (index / 5) * 120f + 12, null)
            check((0..23).any { x -> (0..23).any { y -> ink(x, y) } }) { field.name }
            // SVG subpaths merged into a single VectorDrawable path must
            // still start from their own origin.
            when (id) {
                R.drawable.project_card_x -> check(ink(7, 7) && ink(7, 17))
                R.drawable.tree_code_xml -> check(ink(2, 12) && ink(12, 12) && ink(22, 12))
                R.drawable.tree_presentation -> check(ink(8, 20) && ink(16, 20))
                R.drawable.project_card_file_up -> check(ink(10, 14) && ink(14, 14))
            }
        }
        bitmap.recycle()
        File(context.filesDir, "icons.png").outputStream().use {
            gallery.compress(Bitmap.CompressFormat.PNG, 100, it)
        }
        gallery.recycle()
    }
}
