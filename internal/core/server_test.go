package core

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gorilla/websocket"

	"compute-pilot/internal/config"
	"compute-pilot/internal/paths"
	"compute-pilot/internal/plugin"
)

func TestServerAuthPluginUIPluginAPIAndWebSocketRPC(t *testing.T) {
	tmp := t.TempDir()
	reg := plugin.NewRegistry()
	_ = reg.Register("fake", func(id string, _ map[string]any) (plugin.ScenarioPlugin, error) {
		return &fakeScenarioPlugin{id: id}, nil
	})
	cfg := config.ServerConfig{
		ListenAddr:    "127.0.0.1:8189",
		DefaultPlugin: "demo-a",
		Plugins:       map[string]config.PluginEntryConfig{"demo-a": {Type: "fake"}},
	}
	host, err := NewHost(context.Background(), cfg, paths.Layout{DataDir: tmp, OutputsDir: filepath.Join(tmp, "outputs")}, reg)
	if err != nil {
		t.Fatalf("NewHost failed: %v", err)
	}

	srv := NewServerWithSession(host, "", "session-secret")
	ts := httptest.NewServer(srv)
	defer ts.Close()

	// 1. Unauthenticated /api/plugins must return 401
	resp, err := http.Get(ts.URL + "/api/plugins")
	if err != nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got status=%v err=%v", resp.StatusCode, err)
	}

	// 2. Plugin self-hosted static UI returns 200 HTML
	respUI, err := http.Get(ts.URL + "/plugins/demo-a/ui/")
	if err != nil || respUI.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on plugin UI, got status=%v err=%v", respUI.StatusCode, err)
	}

	// 3. Authenticated plugin private HTTP route works
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/plugins/demo-a/ping", nil)
	req.Header.Set("Authorization", "Bearer session-secret")
	respAPI, err := http.DefaultClient.Do(req)
	if err != nil || respAPI.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on plugin API, got status=%v err=%v", respAPI.StatusCode, err)
	}

	// 4. Authenticated WebSocket RPC works
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws?token=session-secret"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("ws dial failed: %v", err)
	}
	defer func() { _ = conn.Close() }()

	if err := conn.WriteJSON(map[string]any{
		"id":     "1",
		"type":   "request",
		"method": "pilot.plugins",
		"params": map[string]any{},
	}); err != nil {
		t.Fatalf("ws write failed: %v", err)
	}

	var frame struct {
		ID     string          `json:"id"`
		Type   string          `json:"type"`
		OK     bool            `json:"ok"`
		Result json.RawMessage `json:"result"`
	}
	if err := conn.ReadJSON(&frame); err != nil {
		t.Fatalf("ws read failed: %v", err)
	}
	if !frame.OK || frame.ID != "1" || !strings.Contains(string(frame.Result), `"demo-a"`) {
		t.Fatalf("unexpected ws response: %+v %s", frame, string(frame.Result))
	}
}
