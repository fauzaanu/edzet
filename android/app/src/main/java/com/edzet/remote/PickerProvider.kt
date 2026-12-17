package com.edzet.remote

import android.widget.ImageView
import android.widget.LinearLayout

// Rasterized from the same @lobehub/icons-static-svg assets as ProviderIcon.svelte.
// See android/PICKER-LOBEHUB-LICENSE. Remote doesn't transport plugin SVG markup.
internal fun StudioUi.providerIcon(
    id: String, size: Int = 14, colored: Boolean = true, source: String = "", tint: Int = p.muted,
): ImageView {
    val mark = when (id.takeUnless { source == "plugin" }) {
        "claude" -> R.drawable.picker_claude
        "codex" -> R.drawable.picker_openai
        "antigravity" -> R.drawable.picker_antigravity
        else -> R.drawable.picker_bot
    }
    return ImageView(ctx).apply {
        setImageDrawable(ctx.getDrawable(mark)!!.mutate().apply {
            if (!colored || mark == R.drawable.picker_openai || mark == R.drawable.picker_bot) setTint(tint)
            setBounds(0, 0, dp(size), dp(size))
        })
        layoutParams = LinearLayout.LayoutParams(dp(size), dp(size))
    }
}
