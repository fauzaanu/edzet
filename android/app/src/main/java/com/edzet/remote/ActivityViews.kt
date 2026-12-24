package com.edzet.remote

import android.content.Context
import android.view.View

internal class ActivityViews(context: Context, private val expanded: MutableSet<String>) : StudioUi(context) {
    fun render(events: List<ChatActivity>) = column().apply {
        layoutDirection = View.LAYOUT_DIRECTION_LTR
        for (group in compactGroups(events)) {
            val key = group.calls.firstOrNull()?.id.orEmpty()
            addView(CompactToolGroupView(ctx, group, key in expanded) { open ->
                if (open) expanded.add(key) else expanded.remove(key)
            }, FULL, WRAP)
        }
    }
}
