package mcp

import (
	"bytes"
	"encoding/json"
	"image/png"
	"os"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"edzet/internal/ai"
)

func TestDesignToolsFollowOnlyCoordinates(t *testing.T) {
	loop, _, _, _, _ := hybridLoopback(t)
	var events []ai.Event
	loop.SetFollow(func(e ai.Event) { events = append(events, e) })
	client := overHTTP(t, loop.URL+"?mode=full", loop.Token)
	var d designResult
	raw := successful(t, client, "create_design", `{"title":"Private","layers":[{"kind":"text","id":"copy","content":"Private","width":600,"height":100}]}`)
	if err := json.Unmarshal(raw, &d); err != nil || d.ID == "" {
		t.Fatalf("create %s: %v", raw, err)
	}
	if len(events) != 2 || events[1].Scope.DocumentID != d.ID || !strings.Contains(events[1].Arguments, "copy") {
		t.Fatal(events)
	}
	successful(t, client, "get_design", `{"documentId":"`+d.ID+`","layerId":"copy"}`)
	successful(t, client, "edit_design", `{"documentId":"`+d.ID+`","version":1,"operations":[{"op":"update_layer","id":"copy","patch":{"content":"Private edit"}}]}`)
	if len(events) != 6 {
		t.Fatal(events)
	}
	for i, e := range events {
		if strings.Contains(e.Arguments, "Private") || !strings.Contains(e.Arguments, "copy") || i > 1 && !strings.Contains(e.Arguments, d.ID) {
			t.Fatal(e)
		}
	}
	successful(t, client, "lint_design", `{"documentId":"`+d.ID+`","background":true}`)
	if len(events) != 6 {
		t.Fatal("followed background request")
	}
	if os.Getenv("EDZET_PDF_BROWSER") != "" {
		result := call(t, client, "preview_design", `{"documentId":"`+d.ID+`","showSafeZones":true}`)
		if result.IsError || len(result.Content) == 0 {
			t.Fatal("preview request failed")
		}
		img, ok := result.Content[0].(*sdk.ImageContent)
		if !ok || img.MIMEType != "image/png" {
			t.Fatal("expected inline PNG")
		}
		config, err := png.DecodeConfig(bytes.NewReader(img.Data))
		if err != nil || config.Width != 1080 || config.Height != 1080 {
			t.Fatal(config, err)
		}
	}
}
