package com.edzet.remote

import android.content.res.ColorStateList
import androidx.appcompat.widget.SwitchCompat

/** Keep the native switch's touch handling and accessibility, with Edzet state colors. */
internal fun StudioUi.studioSwitch(label: String, checked: Boolean) = SwitchCompat(ctx).apply {
    text = label
    textSize = TypeScale.BodyMedium.size
    setTextColor(p.ink)
    minHeight = dp(48)
    val states = arrayOf(intArrayOf(android.R.attr.state_checked), intArrayOf())
    thumbTintList = ColorStateList(states, intArrayOf(p.accentSolid, p.quiet))
    trackTintList = ColorStateList(states, intArrayOf(p.tint, p.fieldLine))
    isChecked = checked
}
