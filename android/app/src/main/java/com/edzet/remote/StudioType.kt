package com.edzet.remote

import android.view.View
import android.widget.TextView

internal enum class TypeScale(val size: Float, val weight: Int = 400) {
    BodySmall(EdzetUi.FS_12), BodyMedium(EdzetUi.FS_14), BodyLarge(EdzetUi.FS_15), LabelLarge(EdzetUi.FS_12, 500),
    TitleMedium(EdzetUi.FS_15, 600), TitleLarge(EdzetUi.FS_17, 600), HeadlineSmall(EdzetUi.FS_18, 600),
    HeadlineMedium(EdzetUi.FS_22, 600), HeadlineLarge(EdzetUi.FS_28, 600)
}

internal fun TextView.userText() {
    textDirection = View.TEXT_DIRECTION_FIRST_STRONG
    textAlignment = View.TEXT_ALIGNMENT_TEXT_START
    includeFontPadding = true
    isSaveEnabled = false
}

internal fun TextView.literalText() {
    textDirection = View.TEXT_DIRECTION_LTR
    textAlignment = View.TEXT_ALIGNMENT_VIEW_START
}
