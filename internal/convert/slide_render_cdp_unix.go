//go:build unix

package convert

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// renderHTMLBatchCDP renders multiple HTML slides to PNGs in a single headless
// Chromium process using Chrome DevTools Protocol over --remote-debugging-pipe
// (no TCP port, strictly headless, isolated throwaway profile).
func renderHTMLBatchCDP(ctx context.Context, markups []string, width, height int) ([][]byte, error) {
	browser, err := findHeadlessBrowser()
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "edzet-slide-batch-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)

	profile := filepath.Join(dir, "profile")
	if err := os.Mkdir(profile, 0700); err != nil {
		return nil, err
	}

	inR, inW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		_ = inR.Close()
		_ = inW.Close()
		return nil, err
	}

	timeout := max(slideRenderTimeout, time.Duration(len(markups))*10*time.Second)
	if timeout > 5*time.Minute {
		timeout = 5 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	args := []string{
		"--headless",
		"--disable-gpu",
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-extensions",
		"--disable-sync",
		"--disable-background-networking",
		"--disable-component-update",
		"--mute-audio",
		"--hide-scrollbars",
		"--force-device-scale-factor=1",
		fmt.Sprintf("--window-size=%d,%d", width, height),
		"--user-data-dir=" + profile,
		"--remote-debugging-pipe",
		"about:blank",
	}

	cmd := exec.CommandContext(ctx, browser, args...)
	cmd.Dir = dir
	cmd.Env = headlessBrowserEnv(dir)
	cmd.ExtraFiles = []*os.File{inR, outW}
	cmd.WaitDelay = 5 * time.Second

	if err := cmd.Start(); err != nil {
		_ = inR.Close()
		_ = inW.Close()
		_ = outR.Close()
		_ = outW.Close()
		return nil, err
	}
	// Close child ends in parent immediately.
	_ = inR.Close()
	_ = outW.Close()

	stopKill := context.AfterFunc(ctx, func() {
		_ = inW.Close()
		_ = outR.Close()
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	})
	defer func() {
		stopKill()
		_ = inW.Close()
		_ = outR.Close()
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	}()

	reader := bufio.NewReaderSize(outR, 256<<10)
	nextID := 0
	call := func(sessionID, method string, params any) (json.RawMessage, error) {
		nextID++
		id := nextID
		req := struct {
			ID        int    `json:"id"`
			SessionID string `json:"sessionId,omitempty"`
			Method    string `json:"method"`
			Params    any    `json:"params,omitempty"`
		}{ID: id, SessionID: sessionID, Method: method, Params: params}
		payload, err := json.Marshal(req)
		if err != nil {
			return nil, err
		}
		payload = append(payload, 0)
		if _, err := inW.Write(payload); err != nil {
			return nil, err
		}
		for {
			msg, err := reader.ReadBytes(0)
			if err != nil {
				return nil, err
			}
			if len(msg) > 0 && msg[len(msg)-1] == 0 {
				msg = msg[:len(msg)-1]
			}
			var resp struct {
				ID     int             `json:"id"`
				Result json.RawMessage `json:"result"`
				Error  *struct {
					Code    int    `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			if err := json.Unmarshal(msg, &resp); err != nil {
				continue
			}
			if resp.ID != id {
				continue
			}
			if resp.Error != nil {
				return nil, fmt.Errorf("cdp %s: %s", method, resp.Error.Message)
			}
			return resp.Result, nil
		}
	}

	rawTarget, err := call("", "Target.createTarget", map[string]any{
		"url":    "about:blank",
		"width":  width,
		"height": height,
	})
	if err != nil {
		return nil, err
	}
	var targetRes struct {
		TargetID string `json:"targetId"`
	}
	if err := json.Unmarshal(rawTarget, &targetRes); err != nil || targetRes.TargetID == "" {
		return nil, errors.New("cdp createTarget returned empty targetId")
	}

	rawAttach, err := call("", "Target.attachToTarget", map[string]any{
		"targetId": targetRes.TargetID,
		"flatten":  true,
	})
	if err != nil {
		return nil, err
	}
	var attachRes struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(rawAttach, &attachRes); err != nil || attachRes.SessionID == "" {
		return nil, errors.New("cdp attachToTarget returned empty sessionId")
	}
	sid := attachRes.SessionID

	if _, err := call(sid, "Emulation.setDeviceMetricsOverride", map[string]any{
		"width":             width,
		"height":            height,
		"deviceScaleFactor": 1,
		"mobile":            false,
	}); err != nil {
		return nil, err
	}

	results := make([][]byte, len(markups))
	for i, markup := range markups {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if _, err := call(sid, "Page.setDocumentContent", map[string]any{
			"frameId": targetRes.TargetID,
			"html":    markup,
		}); err != nil {
			return nil, err
		}
		rawShot, err := call(sid, "Page.captureScreenshot", map[string]any{
			"format": "png",
		})
		if err != nil {
			return nil, err
		}
		var shotRes struct {
			Data string `json:"data"`
		}
		if err := json.Unmarshal(rawShot, &shotRes); err != nil || shotRes.Data == "" {
			return nil, errors.New("cdp captureScreenshot returned empty data")
		}
		pngBytes, err := base64.StdEncoding.DecodeString(shotRes.Data)
		if err != nil || len(pngBytes) < len(pngSignature) || !bytes.HasPrefix(pngBytes, pngSignature) {
			return nil, errors.New("cdp captureScreenshot returned invalid PNG")
		}
		results[i] = pngBytes
	}

	_, _ = call("", "Browser.close", nil)
	return results, nil
}
