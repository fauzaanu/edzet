package com.edzet.remote

import android.content.Context
import android.graphics.Color
import android.graphics.drawable.ColorDrawable
import android.view.Gravity
import android.view.View
import android.view.WindowManager
import android.widget.LinearLayout
import androidx.appcompat.app.AlertDialog

/** Keep AlertDialog ownership for callers that install listeners before showing the sheet. */
internal class SheetHost(context: Context) : StudioUi(context) {
    private val sheets = BottomSheetHost(ctx)
    private val phone get() = !WorkspaceState(width = ctx.resources.configuration.screenWidthDp).rail

    fun create(content: View): AlertDialog = titled("", content)

    fun titled(title: String, content: View): AlertDialog {
        val dialog = AlertDialog.Builder(ctx).create()
        val body = sheets.body(title, content, dialog::dismiss)
        if (title.isEmpty()) {
            // History and options own their title, close actions and content insets.
            // Retain the draggable handle from the sheet's header.
            val header = body.getChildAt(0) as LinearLayout
            header.removeViewAt(header.childCount - 1)
            body.removeViewAt(1) // divider
            (content.layoutParams as LinearLayout.LayoutParams).setMargins(0, 0, 0, 0)
        }
        dialog.setView(body)
        dialog.setCanceledOnTouchOutside(true)
        return dialog
    }

    fun show(dialog: AlertDialog) {
        dialog.show()
        dialog.window?.apply {
            setBackgroundDrawable(ColorDrawable(Color.TRANSPARENT))
            decorView.setPadding(0, 0, 0, 0)
            setGravity(if (phone) Gravity.BOTTOM else Gravity.CENTER)
            setLayout(if (phone) FULL else minOf(dp(620), dp(ctx.resources.configuration.screenWidthDp - 32)), WRAP)
            setSoftInputMode(WindowManager.LayoutParams.SOFT_INPUT_ADJUST_RESIZE)
            setDimAmount(if (p.dark) .44f else .22f)
        }
    }

    fun open(title: String, content: View) = titled(title, content).also(::show)
}
