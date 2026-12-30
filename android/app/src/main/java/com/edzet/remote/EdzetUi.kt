// Edzet Design System · run npm run sync:ui from frontend to regenerate.
package com.edzet.remote

// Base dp and sp before device density and accessibility scaling.
internal object EdzetUi {
    const val UI_SPACING = 8
    const val UI_RADIUS = 8
    const val RADIUS_CHIP = 6
    const val RADIUS_CARD = 12
    const val RADIUS_MODAL = 14
    const val RADIUS_PAPER = 4
    const val H_COMPACT = 28
    const val H_CONTROL = 32
    const val H_PRIMARY = 36
    const val UI_CHOICE_HEIGHT = 24
    const val FS_10 = 10f
    const val FS_BADGE = 10.5f
    const val FS_11 = 11f
    const val FS_11_5 = 11.5f
    const val FS_12 = 12f
    const val FS_12_5 = 12.5f
    const val FS_13 = 13f
    const val FS_CONTROL = 13.5f
    const val FS_14 = 14f
    const val FS_15 = 15f
    const val FS_16 = 16f
    const val FS_17 = 17f
    const val FS_18 = 18f
    const val FS_20 = 20f
    const val FS_22 = 22f
    const val FS_28 = 28f
}

internal object ChatOptionsCopy {
    const val title = "Chat options"
    const val skills = "Skills"
    const val mode = "Skills mode"
    const val manual = "Manual"
    const val auto = "Auto"
    const val autoHint = "AI reads enabled skills on demand."
    const val manualHint = "Only checked skills are sent. AI cannot read other skills."
    const val all = "All"
    const val none = "None"
    const val filter = "Filter skills"
    const val filterThreshold = 5
    const val empty = "No skills are enabled. Turn skills on in Plugins Studio or Settings."
    const val noMatch = "No skills match."
    const val agents = "Sub-agents"
    const val agentsHint = "Allow this chat to delegate image generation, research, and reviews."
    const val on = "On"
    const val off = "Off"
    const val done = "Done"
}
