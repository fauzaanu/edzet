package com.edzet.remote

internal class ComposerController {
    private val cursors = mutableMapOf<String, Pair<Int, Int>>()
    fun remember(thread: String, start: Int, end: Int) { cursors[thread] = start to end }
    fun cursor(thread: String, length: Int): Pair<Int, Int> {
        val range = cursors[thread] ?: return length to length
        return range.first.coerceIn(0, length) to range.second.coerceIn(0, length)
    }
    fun canQueue(text: String, attachments: Int, options: Boolean) =
        text.isNotBlank() && attachments == 0 && !options && text.toByteArray().size <= 60 * 1024
    fun acknowledged(sent: String, current: String) = sent == current
}
