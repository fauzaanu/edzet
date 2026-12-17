package com.edzet.remote

import android.content.Intent
import android.os.Bundle
import android.speech.RecognitionListener
import android.speech.RecognizerIntent
import android.speech.SpeechRecognizer
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.Test

class DictationTest {
    private class Engine : OfflineSpeech {
        lateinit var listener: RecognitionListener
        var closed = false
        var stopped = false
        override fun start(listener: RecognitionListener, intent: Intent) {
            check(intent.getBooleanExtra(RecognizerIntent.EXTRA_PREFER_OFFLINE, false))
            this.listener = listener
        }
        override fun stop() { stopped = true }
        override fun close() { closed = true }
        fun result() = listener.onResults(Bundle().apply {
            putStringArrayList(SpeechRecognizer.RESULTS_RECOGNITION, arrayListOf("Coral reef"))
        })
    }

    @Test fun offlineLifecycle() {
        val runner = InstrumentationRegistry.getInstrumentation()
        runner.runOnMainSync {
            val engines = mutableListOf<Engine>()
            val results = mutableListOf<String>()
            var state = ""
            val voice = Dictation(runner.targetContext, { state = it }, { words, error ->
                results.add(words ?: checkNotNull(error))
            }) { Engine().also(engines::add) }
            voice.start()
            check(state == "Listening…" && voice.active)
            voice.stop()
            check(state == "Transcribing…" && engines.single().stopped)
            engines.single().result()
            check(results.single() == "Coral reef" && engines.single().closed && !voice.active)
            voice.start()
            voice.cancel()
            check(engines.last().closed)
            voice.start()
            engines[1].result()
            check(results.size == 1 && voice.active)
            engines.last().listener.onError(SpeechRecognizer.ERROR_INSUFFICIENT_PERMISSIONS)
            check(results.last().contains("microphone") && !voice.active)
            Dictation(runner.targetContext, {}, { _, error -> check(error!!.contains("unavailable")) }) { null }.start()
        }
    }
}
