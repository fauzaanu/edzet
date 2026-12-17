package com.edzet.remote

import android.content.Context
import android.os.Build
import android.util.Base64
import android.view.View
import android.webkit.WebResourceRequest
import android.webkit.WebResourceResponse
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebViewClient
import java.io.ByteArrayInputStream

// Keep the reader on an opaque data origin with no bridge, base URL or
// external intents. Embedded raster images need no resource requests.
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
    val payload = Base64.encodeToString(html.toByteArray(), Base64.NO_WRAP)
    webViewClient = object : WebViewClient() {
        override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest) = true
        override fun shouldOverrideUrlLoading(view: WebView, url: String) = true

        override fun shouldInterceptRequest(view: WebView, request: WebResourceRequest): WebResourceResponse? {
            val url = request.url.toString()
            if (request.isForMainFrame && url == "data:text/html;base64,$payload") return null
            if (!request.isForMainFrame && (url.startsWith("data:image/png;base64,") ||
                    url.startsWith("data:image/jpeg;base64,"))) return null
            return WebResourceResponse("text/plain", "UTF-8", ByteArrayInputStream(ByteArray(0)))
        }
    }
    setDownloadListener { _, _, _, _, _ -> }
    setOnLongClickListener { true }
    loadData(payload, "text/html", "base64")
}
