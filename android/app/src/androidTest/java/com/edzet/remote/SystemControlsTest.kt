package com.edzet.remote

import android.content.res.Configuration
import android.graphics.Bitmap
import android.graphics.Canvas
import android.view.ContextThemeWrapper
import android.view.View
import androidx.appcompat.app.AlertDialog
import androidx.appcompat.app.AppCompatDelegate
import androidx.test.platform.app.InstrumentationRegistry
import java.io.File
import org.junit.Test

class SystemControlsTest {
    @Test fun sharedControls() {
        val runner = InstrumentationRegistry.getInstrumentation()
        runner.runOnMainSync {
            for (night in listOf(false, true)) {
                val config = Configuration(runner.targetContext.resources.configuration).apply {
                    fontScale = 1f
                    uiMode = (uiMode and Configuration.UI_MODE_NIGHT_MASK.inv()) or
                        if (night) Configuration.UI_MODE_NIGHT_YES else Configuration.UI_MODE_NIGHT_NO
                }
                val context = runner.targetContext.createConfigurationContext(config)
                with(StudioUi(ContextThemeWrapper(context, R.style.AppTheme))) {
                    check(p.dark == night)
                    val disabled = button("Send", R.drawable.ic_send) {}.apply { isEnabled = false }
                    check(disabled.alpha == 1f && disabled.currentTextColor == p.quiet)
                    val search = studioInput("Search files", EdzetUi.FS_13, singleLine = true, hintColor = p.muted)
                    check(search.background == null && search.maxLines == 1 && search.minHeight == dp(48))
                    check(search.currentHintTextColor == p.muted && search.currentTextColor == p.ink)
                    check(!search.isSaveEnabled && search.textDirection == View.TEXT_DIRECTION_FIRST_STRONG)
                    val name = field("Name").apply { setText("ދިވެހި · Field notes") }
                    val bar = toolbar("Chat") {}.apply {
                        action(R.drawable.ic_history, "Chat history") {}
                        action(R.drawable.ic_new_chat, "New chat") {}
                    }
                    val controls = column().apply {
                        addView(bar, FULL, WRAP)
                        addView(toolbar("ދިވެހި · Field notes and research from the islands") {})
                        addView(toolbar("Edzet Remote"))
                        addView(column().apply {
                            inset(14)
                            for (kind in ButtonKind.entries) {
                                addView(row().apply {
                                    addView(button("Save", R.drawable.ic_check, kind) {})
                                    addView(button("Hover", 0, kind) {}.apply { isHovered = true })
                                    addView(button("Press", 0, kind) {}.apply { isPressed = true })
                                })
                            }
                            addView(row().apply {
                                addView(disabled)
                                addView(button("Cancel", 0, ButtonKind.Secondary) {}.apply { isEnabled = false })
                                addView(button("More", 0, ButtonKind.Quiet) {}.apply { isEnabled = false })
                            })
                            addView(row().apply {
                                addView(button("Active", 0, ButtonKind.Quiet) {}.apply { isSelected = true })
                                for (id in listOf(R.drawable.ic_folder, R.drawable.ic_thinking, R.drawable.ic_tool,
                                    R.drawable.ic_send, R.drawable.ic_stop)) addView(icon(id, p.muted, 32, pad = 8))
                            })
                            addView(row().apply {
                                background = surface(p.container, EdzetUi.UI_RADIUS)
                                inset(EdzetUi.UI_SPACING)
                                addView(icon(R.drawable.ic_search, p.muted))
                                fill(search)
                            })
                            addView(field("Hover").apply { isHovered = true })
                            addView(name)
                            addView(field("Unavailable").apply { isEnabled = false })
                            addView(card(column().apply {
                                inset(10, 6, 6)
                                label("Project", TypeScale.TitleMedium)
                                label("ދިވެހި · Field notes", TypeScale.BodyMedium)
                                label("Last updated", TypeScale.BodySmall, p.muted)
                            }))
                            space(8)
                            addView(column().apply {
                                background = ctx.getDrawable(R.drawable.panel)
                                for (label in listOf("Rename", "Move to…")) addView(android.widget.TextView(ctx).apply {
                                    setTextAppearance(R.style.EdzetMenuLabel)
                                    text = label
                                    isEnabled = label == "Rename"
                                    setPadding(dp(8), dp(6), dp(8), dp(6))
                                }, rowParams(UI_ROW_GAP_COMPACT))
                            })
                        })
                    }
                    name.requestFocus()
                    val sheet = studioDialog(ctx).setTitle("Rename chat")
                        .setView(fieldPanel(field("Chat title"))).setNegativeButton("Cancel", null)
                        .setPositiveButton("Save", null).create()
                    sheet.delegate.localNightMode = if (night) AppCompatDelegate.MODE_NIGHT_YES
                        else AppCompatDelegate.MODE_NIGHT_NO
                    sheet.create()
                    check(Palette(sheet.context).dark == night)
                    sheet.getButton(AlertDialog.BUTTON_POSITIVE).isEnabled = false
                    val focus = button("Keyboard focus", R.drawable.ic_check, ButtonKind.Secondary) {}
                    val type = column().apply {
                        inset(16, 8, 8)
                        addView(focus)
                        for (style in TypeScale.entries) label("Edzet · ދިވެހި", style)
                        for (state in listOf("Hover", "Pressed", "Disabled")) {
                            addView(text(state).apply {
                                isClickable = true
                                isEnabled = state != "Disabled"
                                isHovered = state == "Hover"
                                isPressed = state != "Hover"
                                foreground = feedback()
                                setPadding(dp(8), dp(8), dp(8), dp(8))
                            }, rowParams(UI_ROW_GAP))
                        }
                    }
                    focus.isFocusableInTouchMode = true
                    check(focus.requestFocus())
                    for (width in listOf(320, 412)) {
                        fun capture(label: String, view: View, size: Int) {
                            view.measure(View.MeasureSpec.makeMeasureSpec(dp(size), View.MeasureSpec.EXACTLY),
                                View.MeasureSpec.makeMeasureSpec(0, View.MeasureSpec.UNSPECIFIED))
                            view.layout(0, 0, view.measuredWidth, view.measuredHeight)
                            val bitmap = Bitmap.createBitmap(view.width, view.height, Bitmap.Config.ARGB_8888)
                            val canvas = Canvas(bitmap)
                            canvas.drawColor(p.canvas)
                            view.draw(canvas)
                            File(ctx.filesDir, "system-$label-$night-$width.png").outputStream().use {
                                check(bitmap.compress(Bitmap.CompressFormat.PNG, 100, it))
                            }
                            bitmap.recycle()
                        }
                        capture("controls", controls, width)
                        check(bar.height == dp(48)) { "Toolbar was ${bar.height}px" }
                        check(disabled.height >= dp(48) && name.height >= dp(48))
                        check(name.layout.getParagraphDirection(0) == -1)
                        check(bar.menu.getItem(0).icon!!.intrinsicWidth == dp(16))
                        capture("type", type, width)
                        check(focus.compoundDrawables[0].bounds.left > dp(30))
                        capture("dialog", sheet.window!!.decorView, width - 28)
                    }
                }
            }
        }
    }
}
