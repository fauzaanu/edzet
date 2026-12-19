package convert

import (
	"bytes"
	"context"
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"edzet/internal/model"
)

// RenderDesignImage uses the same isolated Chromium setup as slides. Dump
// the browser-encoded canvas instead of capturing the viewport so alpha,
// exact pixel dimensions and WebP also work without a native encoder.
func RenderDesignImage(ctx context.Context, markup []byte, format string) ([]byte, error) {
	browser, err := findHeadlessBrowser()
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "edzet-design-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	source := filepath.Join(dir, "artboard.html")
	if err = os.WriteFile(source, markup, 0600); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, slideRenderTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, browser, "--headless", "--disable-gpu", "--no-first-run", "--no-default-browser-check", "--disable-extensions", "--disable-sync", "--disable-background-networking", "--disable-component-update", "--mute-audio", "--user-data-dir="+filepath.Join(dir, "profile"), "--virtual-time-budget=5000", "--dump-dom", slideFileURL(source))
	cmd.Dir = dir
	cmd.Env = headlessBrowserEnv(dir)
	cmd.WaitDelay = 5 * time.Second
	raw, err := cmd.Output()
	_, payload, start := bytes.Cut(raw, []byte("<output>data:image/"+format+";base64,"))
	payload, _, end := bytes.Cut(payload, []byte("</output>"))
	if err != nil || !start || !end || len(payload) == 0 || len(payload) > 70<<20 {
		return nil, &model.Error{Code: model.ErrUnavailable, Message: "Headless Chromium could not render this design. Check images and export size."}
	}
	return base64.StdEncoding.DecodeString(string(payload))
}
