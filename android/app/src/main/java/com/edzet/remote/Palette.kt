package com.edzet.remote

import android.content.Context

internal class Palette(context: Context) {
    val dark = !context.resources.getBoolean(R.bool.light_chrome)
    val canvas = context.getColor(R.color.canvas)
    val paper = context.getColor(R.color.paper)
    val elevated = context.getColor(R.color.elevated)
    val ink = context.getColor(R.color.ink)
    val muted = context.getColor(R.color.muted)
    val accent = context.getColor(R.color.accent)
    val line = context.getColor(R.color.line)
    val tint = context.getColor(R.color.tint)
    val onTint = context.getColor(R.color.on_tint)
    val container = context.getColor(R.color.container)
    val danger = context.getColor(R.color.danger)
}
