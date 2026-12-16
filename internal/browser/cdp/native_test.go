package cdp

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestNativeTransportAsyncRepliesEventsAndShutdown(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	type request struct {
		session, method, params string
		reply                   func(string, error)
	}
	requests := make(chan request, 3)
	released := 0
	transport := NewNativeTransport(func(_ context.Context, session, method, params string, reply func(string, error)) error {
		requests <- request{session, method, params, reply}
		return nil
	}, func() error { released++; return nil })
	client := NewClient(transport)
	defer client.Close()
	take := func() request {
		t.Helper()
		select {
		case req := <-requests:
			return req
		case <-ctx.Done():
			t.Fatal("missing native call")
			return request{}
		}
	}
	events := make(chan string, 1)
	client.OnEvent("Page.frameNavigated", func(session string, params json.RawMessage) {
		events <- session + ":" + string(params)
	})
	results := make(chan string, 2)
	invoke := func(session string) {
		var output string
		if err := client.Call(ctx, session, "Page.getFrameTree", nil, &output); err != nil {
			results <- err.Error()
			return
		}
		results <- session + ":" + output
	}
	go invoke("first")
	first := take()
	go invoke("second")
	second := take()
	if first.session != "first" || second.session != "second" || first.method != "Page.getFrameTree" || first.params != "{}" {
		t.Fatal("native call lost session, method, or empty parameter object")
	}
	transport.Event("second", "Page.frameNavigated", `{"frame":{"id":"child"}}`)
	second.reply(`"two"`, nil)
	first.reply(`"one"`, nil)
	seen := map[string]bool{<-results: true, <-results: true}
	if !seen["second:two"] || !seen["first:one"] {
		t.Fatalf("mismatched replies %v", seen)
	}
	select {
	case event := <-events:
		if event != `second:{"frame":{"id":"child"}}` {
			t.Fatalf("misrouted event %s", event)
		}
	case <-ctx.Done():
		t.Fatal("event never delivered")
	}
	go invoke("pending")
	late := take()
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	late.reply(`"late"`, nil)
	if got := <-results; got != ErrClientClosed.Error() {
		t.Fatalf("pending call returned %q", got)
	}
	if err := transport.Close(); err != nil || released != 1 {
		t.Fatalf("cleanup %d, %v", released, err)
	}
}

func TestNativeTransportErrorsAndOverload(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	transport := NewNativeTransport(func(_ context.Context, _, method, _ string, reply func(string, error)) error {
		if method == "failure" {
			reply("", errors.New("private native detail"))
		} else {
			reply("malformed", nil)
		}
		return nil
	}, func() error { return nil })
	client := NewClient(transport)
	defer client.Close()
	for _, method := range []string{"failure", "corrupt"} {
		err := client.Call(ctx, "", method, nil, nil)
		var protocol *ProtocolError
		if !errors.As(err, &protocol) || protocol.Message != "native DevTools call failed" {
			t.Fatalf("unexpected native error %v", err)
		}
	}
	saturated := NewNativeTransport(nil, func() error { return nil })
	defer saturated.Close()
	for i := 0; i <= defaultChannelBuffer; i++ {
		saturated.Event("", "Page.frameNavigated", "{}")
	}
	if _, err := saturated.Receive(ctx); !errors.Is(err, ErrTransportClosed) {
		t.Fatalf("overload not signalled: %v", err)
	}
}
