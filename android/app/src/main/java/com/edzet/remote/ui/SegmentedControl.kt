package com.edzet.remote

import android.graphics.Color
import android.graphics.Typeface
import android.graphics.drawable.InsetDrawable
import android.graphics.drawable.StateListDrawable
import android.view.Gravity
import android.view.View
import android.widget.RadioButton
import android.widget.RadioGroup

/** Same choice semantics and visible track as the Svelte radiogroup, with native touch targets. */
internal fun StudioUi.segmentedControl(
    label: String,
    choices: List<String>,
    selected: Int,
    change: (Int) -> Unit,
): RadioGroup = RadioGroup(ctx).apply {
    orientation = RadioGroup.HORIZONTAL
    contentDescription = label
    val inset = dp(EdzetUi.UI_SPACING / 4)
    val gap = dp((48 - EdzetUi.UI_CHOICE_HEIGHT) / 2)
    val radius = EdzetUi.RADIUS_CHIP
    background = InsetDrawable(surface(ctx.getColor(R.color.ui_choice_bg), EdzetUi.UI_RADIUS), 0, gap - inset, 0, gap - inset)
    setPadding(inset, 0, inset, 0)
    choices.forEachIndexed { index, name ->
        val option = RadioButton(ctx, null, 0).apply {
            id = View.generateViewId()
            text = name
            typeface = Typeface.create(Typeface.DEFAULT, 500, false)
            textSize = EdzetUi.FS_13
            buttonDrawable = null
            gravity = Gravity.CENTER
            minHeight = dp(48)
            minWidth = dp(48)
            setPadding(dp(EdzetUi.UI_SPACING), 0, dp(EdzetUi.UI_SPACING), 0)
            background = InsetDrawable(StateListDrawable().apply {
                addState(intArrayOf(android.R.attr.state_focused), surface(p.tint, radius))
                addState(intArrayOf(android.R.attr.state_pressed), surface(p.pressed, radius))
                addState(intArrayOf(android.R.attr.state_checked), surface(ctx.getColor(R.color.ui_choice_selected), radius, p.line))
                addState(intArrayOf(), surface(Color.TRANSPARENT, radius))
            }, 0, gap, 0, gap)
            setTextColor(if (index == selected) p.ink else p.muted)
        }
        addView(option)
        if (index == selected) check(option.id)
    }
    setOnCheckedChangeListener { _, id ->
        val index = indexOfChild(findViewById(id))
        if (index >= 0) {
            for (i in 0 until childCount) (getChildAt(i) as RadioButton).setTextColor(if (i == index) p.ink else p.muted)
            change(index)
        }
    }
}
