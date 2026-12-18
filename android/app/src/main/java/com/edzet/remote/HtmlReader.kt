package com.edzet.remote

import android.content.Context
import android.os.Build
import android.view.View
import android.webkit.WebResourceRequest
import android.webkit.WebResourceResponse
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebViewClient
import java.io.ByteArrayInputStream

private const val VIRTUAL_PREVIEW_URL = "https://edzet.local/preview"

// Serve HTML cleanly via an intercepted virtual origin with no bridge,
// external intents, or network access. Avoids main-thread Base64 inflation.
@Suppress("DEPRECATION")
internal fun htmlView(context: Context, html: String): View = WebView(context).apply {
    if (Build.VERSION.SDK_INT >= 29) isForceDarkAllowed = false
    isSaveEnabled = false
    importantForAutofill = View.IMPORTANT_FOR_AUTOFILL_NO_EXCLUDE_DESCENDANTS
    settings.apply {
        javaScriptEnabled = false
        javaScriptCanOpenWindowsAutomatically = false
        allowFileAccess = false
        allowContentAccess = false
        allowFileAccessFromFileURLs = false
        allowUniversalAccessFromFileURLs = false
        blockNetworkLoads = true
        mixedContentMode = WebSettings.MIXED_CONTENT_NEVER_ALLOW
        domStorageEnabled = false
        cacheMode = WebSettings.LOAD_NO_CACHE
        builtInZoomControls = true
        displayZoomControls = false
    }
    val htmlBytes = html.toByteArray(Charsets.UTF_8)
    webViewClient = object : WebViewClient() {
        override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest) = true
        override fun shouldOverrideUrlLoading(view: WebView, url: String) = true

        override fun shouldInterceptRequest(view: WebView, request: WebResourceRequest): WebResourceResponse? {
            val url = request.url.toString()
            if (request.isForMainFrame && url == VIRTUAL_PREVIEW_URL) {
                return WebResourceResponse("text/html", "utf-8", ByteArrayInputStream(htmlBytes))
            }
            if (!request.isForMainFrame && (url.startsWith("data:image/png;base64,") ||
                    url.startsWith("data:image/jpeg;base64,") ||
                    url.startsWith("data:image/webp;base64,"))) return null
            return WebResourceResponse("text/plain", "UTF-8", ByteArrayInputStream(ByteArray(0)))
        }
    }
    setDownloadListener { _, _, _, _, _ -> }
    setOnLongClickListener { true }
    loadUrl(VIRTUAL_PREVIEW_URL)
}
