package browser

import "github.com/wailsapp/go-webview2/webviewloader"

func webView2Version() (string, error) {
	return webviewloader.GetAvailableCoreWebView2BrowserVersionString("")
}
