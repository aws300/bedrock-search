package gateway

import (
	"encoding/json"
	"testing"
)

func TestExtractSSEJSON(t *testing.T) {
	sse := "event: message\ndata: {\"jsonrpc\":\"2.0\",\"id\":1,\"result\":{\"ok\":true}}\n\n"
	got, err := extractSSEJSON([]byte(sse))
	if err != nil {
		t.Fatalf("extractSSEJSON: %v", err)
	}
	var m struct {
		ID int `json:"id"`
	}
	if err := json.Unmarshal(got, &m); err != nil {
		t.Fatalf("not json: %v", err)
	}
	if m.ID != 1 {
		t.Fatalf("unexpected payload: %s", got)
	}
}

func TestExtractSSEJSON_None(t *testing.T) {
	if _, err := extractSSEJSON([]byte("event: ping\n\n")); err == nil {
		t.Fatal("expected error when no data line")
	}
}

func TestFirstText(t *testing.T) {
	tr := toolResult{Content: []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}{{Type: "text", Text: "hello"}}}
	if firstText(tr) != "hello" {
		t.Fatalf("firstText = %q", firstText(tr))
	}
}
