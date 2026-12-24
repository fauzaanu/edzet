package com.edzet.remote

import android.content.Context
import android.content.res.Configuration

internal class Palette(context: Context) {
    val dark = !context.resources.getBoolean(R.bool.light_chrome)
    val frame = context.getColor(R.color.frame)
    val warning = context.getColor(R.color.warning)
    val aiLime = context.getColor(R.color.ai_lime)
    val aiGreen = context.getColor(R.color.ai_green)
    val aiTeal = context.getColor(R.color.ai_teal)
    val aiHalo = context.getColor(R.color.ai_halo)
    val activeProject = context.getColor(R.color.active_project)
    val accentTint = context.getColor(R.color.accent_tint)
    val success = context.getColor(R.color.success)
    val onAccent = context.getColor(R.color.on_accent)
    val accentSolid = context.getColor(R.color.solid)
    val chrome = context.getColor(R.color.canvas)
    val surface = context.getColor(R.color.container)
    val canvas = context.getColor(R.color.canvas)
    val paper = context.getColor(R.color.paper)
    val elevated = context.getColor(R.color.elevated)
    val ink = context.getColor(R.color.ink)
    val muted = context.getColor(R.color.muted)
    val quiet = context.getColor(R.color.quiet)
    val bezel = context.getColor(R.color.bezel)
    val fieldLine = context.getColor(R.color.field_line)
    val hover = context.getColor(R.color.hover)
    val pressed = context.getColor(R.color.pressed)
    val focusRing = context.getColor(R.color.focus_ring)
    val pill = context.getColor(R.color.pill)
    val accent = context.getColor(R.color.accent)
    val line = context.getColor(R.color.line)
    val tint = context.getColor(R.color.tint)
    val onTint = context.getColor(R.color.on_tint)
    val container = context.getColor(R.color.container)
    val danger = context.getColor(R.color.danger)

    companion object {
        @Volatile private var lightCache: Palette? = null
        @Volatile private var darkCache: Palette? = null

        fun of(context: Context): Palette {
            val nightBits = context.resources.configuration.uiMode and Configuration.UI_MODE_NIGHT_MASK
            val isDark = if (nightBits == Configuration.UI_MODE_NIGHT_YES) true
            else if (nightBits == Configuration.UI_MODE_NIGHT_NO) false
            else !context.resources.getBoolean(R.bool.light_chrome)
            return if (isDark) {
                darkCache ?: Palette(context).also { darkCache = it }
            } else {
                lightCache ?: Palette(context).also { lightCache = it }
            }
        }
    }
}
