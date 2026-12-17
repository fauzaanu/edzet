package com.edzet.remote

import android.content.Context
import android.content.Intent
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.speech.RecognitionListener
import android.speech.RecognizerIntent
import android.speech.SpeechRecognizer

internal interface OfflineSpeech {
    fun start(listener: RecognitionListener, intent: Intent)
    fun stop()
    fun close()
}

private fun onDevice(ctx: Context): OfflineSpeech? {
    if (Build.VERSION.SDK_INT < 31 || !SpeechRecognizer.isOnDeviceRecognitionAvailable(ctx)) return null
    val recognizer = SpeechRecognizer.createOnDeviceSpeechRecognizer(ctx)
    return object : OfflineSpeech {
        override fun start(listener: RecognitionListener, intent: Intent) {
            recognizer.setRecognitionListener(listener)
            recognizer.startListening(intent)
        }
        override fun stop() = recognizer.stopListening()
        override fun close() {
            try { recognizer.cancel() } finally { recognizer.destroy() }
        }
    }
}

// Never fall back to a network recognition service or record audio to disk.
internal class Dictation(private val ctx: Context, private val state: (String) -> Unit,
                         private val finish: (String?, String?) -> Unit,
                         private val create: (Context) -> OfflineSpeech? = ::onDevice) {
    private var current: OfflineSpeech? = null
    private val timer = Handler(Looper.getMainLooper())
    val active get() = current != null

    fun start() {
        if (active) return
        val unavailable = "On-device dictation is unavailable. Check your offline speech language pack."
        try {
            val recognizer = create(ctx) ?: return finish(null, unavailable)
            current = recognizer
            val listener = object : RecognitionListener {
                override fun onReadyForSpeech(params: Bundle?) {}
                override fun onBeginningOfSpeech() {}
                override fun onRmsChanged(rmsdB: Float) {}
                override fun onBufferReceived(buffer: ByteArray?) {}
                override fun onPartialResults(partialResults: Bundle?) {}
                override fun onEvent(eventType: Int, params: Bundle?) {}
                override fun onEndOfSpeech() {
                    if (current === recognizer) state("Transcribing…")
                }
                override fun onResults(results: Bundle?) {
                    if (current !== recognizer) return
                    val text = results?.getStringArrayList(SpeechRecognizer.RESULTS_RECOGNITION)?.firstOrNull()?.trim()
                    cancel()
                    if (text.isNullOrBlank()) finish(null, "No speech detected.") else finish(text, null)
                }
                override fun onError(error: Int) {
                    if (current !== recognizer) return
                    cancel()
                    finish(null, when (error) {
                        SpeechRecognizer.ERROR_INSUFFICIENT_PERMISSIONS -> "Allow microphone access to dictate."
                        SpeechRecognizer.ERROR_NO_MATCH, SpeechRecognizer.ERROR_SPEECH_TIMEOUT -> "No speech detected."
                        else -> unavailable
                    })
                }
            }
            state("Listening…")
            timer.postDelayed({ cancel(); finish(null, "Dictation timed out.") }, 65000)
            recognizer.start(listener, Intent(RecognizerIntent.ACTION_RECOGNIZE_SPEECH)
                .putExtra(RecognizerIntent.EXTRA_LANGUAGE_MODEL, RecognizerIntent.LANGUAGE_MODEL_FREE_FORM)
                .putExtra(RecognizerIntent.EXTRA_PREFER_OFFLINE, true))
        } catch (_: RuntimeException) {
            cancel()
            finish(null, unavailable)
        }
    }

    fun stop() {
        state("Transcribing…")
        try { current?.stop() } catch (_: RuntimeException) {
            cancel()
            finish(null, "Couldn’t finish dictation.")
        }
    }

    fun cancel() {
        timer.removeCallbacksAndMessages(null)
        val old = current
        current = null
        runCatching { old?.close() }
        state("")
    }
}
