package com.edzet.remote

import android.view.View
import android.widget.TextView

internal enum class TypeScale(val size: Float, val weight: Int = 400) {
    BodySmall(12f), BodyMedium(14f), BodyLarge(15f), LabelLarge(12f, 500),
    TitleMedium(15f, 600), TitleLarge(17f, 600), HeadlineSmall(18f, 600),
    HeadlineMedium(22f, 600), HeadlineLarge(28f, 600)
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
