//go:build !windows

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/coder/websocket"

	"edzet/internal/desktop/rpc"
)

func TestEdzetCoreSIGTERMExitsPromptlyWithActiveWebSockets(t *testing.T) {
	tmpDir := t.TempDir()
	binPath := filepath.Join(tmpDir, "edzet-core-test")

	buildCmd := exec.Command("go", "build", "-o", binPath, ".")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("build edzet-core test binary: %v\n%s", err, out)
	}

	dataDir := filepath.Join(tmpDir, "data")
	cmd := exec.Command(binPath, "--headless")
	cmd.Env = append(os.Environ(),
		"EDZET_DATA_DIR="+dataDir,
		"EDZET_NO_SHELL=1",
		"EDZET_KEYCHAIN_SERVICE=com.edzet.test.sigterm",
		"EDZET_OAUTH_SCHEME=edzet-electron",
	)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("stdout pipe: %v", err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start edzet-core: %v", err)
	}
	t.Cleanup(func() {
		if cmd.Process != nil && cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})

	handshakeCh := make(chan rpc.Handshake, 1)
	errCh := make(chan error, 1)
	go func() {
		scanner := bufio.NewScanner(stdout)
		if !scanner.Scan() {
			if err := scanner.Err(); err != nil {
				errCh <- err
			} else {
				errCh <- os.ErrClosed
			}
			return
		}
		var hs rpc.Handshake
		if err := json.Unmarshal(scanner.Bytes(), &hs); err != nil {
			errCh <- err
			return
		}
		handshakeCh <- hs
	}()

	var hs rpc.Handshake
	select {
	case hs = <-handshakeCh:
	case err := <-errCh:
		t.Fatalf("read handshake: %v", err)
	case <-time.After(15 * time.Second):
		t.Fatal("timed out waiting for edzet-core startup handshake")
	}
	if hs.URL == "" || hs.ShellWS == "" || hs.ShellToken == "" || hs.CoreCapability == "" {
		t.Fatalf("incomplete handshake: %+v", hs)
	}

	// Open an authenticated /edzet-rpc/events WebSocket and verify the "ready" frame.
	dialCtx, cancelDial := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelDial()
	eventsURL := "ws" + strings.TrimPrefix(hs.URL, "http") + rpc.RPCEventsPath
	eventsConn, _, err := websocket.Dial(dialCtx, eventsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{
			rpc.CoreCapabilityHeader: {hs.CoreCapability},
			rpc.WindowNameHeader:     {"main"},
		},
	})
	if err != nil {
		t.Fatalf("dial /edzet-rpc/events: %v", err)
	}
	defer eventsConn.CloseNow()

	_, readyRaw, err := eventsConn.Read(dialCtx)
	if err != nil {
		t.Fatalf("read /edzet-rpc/events ready frame: %v", err)
	}
	var readyFrame struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(readyRaw, &readyFrame); err != nil || readyFrame.Type != "ready" {
		t.Fatalf("unexpected ready frame: %s (err=%v)", readyRaw, err)
	}

	// Also open an authenticated /edzet-shell/ws WebSocket and keep BOTH open
	// without replying to close frames while sending SIGTERM.
	shellConn, _, err := websocket.Dial(dialCtx, hs.ShellWS, &websocket.DialOptions{
		HTTPHeader: http.Header{
			rpc.ShellTokenHeader: {hs.ShellToken},
		},
	})
	if err != nil {
		t.Fatalf("dial /edzet-shell/ws: %v", err)
	}
	defer shellConn.CloseNow()

	waitCh := make(chan error, 1)
	go func() {
		waitCh <- cmd.Wait()
	}()

	start := time.Now()
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("send SIGTERM: %v", err)
	}

	select {
	case err := <-waitCh:
		elapsed := time.Since(start)
		t.Logf("edzet-core exited cleanly after SIGTERM in %v", elapsed)
		if err != nil {
			t.Fatalf("expected clean exit code 0 after SIGTERM, got err=%v", err)
		}
		if elapsed >= time.Second {
			t.Fatalf("edzet-core took too long to exit on SIGTERM: %v (want < 1s)", elapsed)
		}
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("edzet-core hung for >5s after SIGTERM with active WebSocket connections")
	}
}
