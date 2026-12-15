package core

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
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
	if err != nil {
		t.Fatalf("GET /api/plugins failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got status=%v", resp.StatusCode)
	}

	// 2. Plugin self-hosted static UI returns 200 HTML
	respUI, err := http.Get(ts.URL + "/plugins/demo-a/ui/")
	if err != nil {
		t.Fatalf("GET plugin UI failed: %v", err)
	}
	_ = respUI.Body.Close()
	if respUI.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on plugin UI, got status=%v", respUI.StatusCode)
	}

	// 3. Authenticated plugin private HTTP route works
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/plugins/demo-a/ping", nil)
	req.Header.Set("Authorization", "Bearer session-secret")
	respAPI, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET plugin API failed: %v", err)
	}
	_ = respAPI.Body.Close()
	if respAPI.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on plugin API, got status=%v", respAPI.StatusCode)
	}

	// 4. Authenticated WebSocket RPC works
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws?token=session-secret"
	conn, wsResp, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if wsResp != nil {
		_ = wsResp.Body.Close()
	}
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

	// 5. WebSocket RPC pilot.store.catalog reads static catalog index cleanly
	catPath := filepath.Join(tmp, "catalog.json")
	catBody := `{"generatedAt":"2026-12-14T12:00:00Z","plugins":[{"id":"comfyui-colab","name":"ComfyUI x Colab","version":"0.4.0","platforms":{"windows-x86_64":{"url":"file:///tmp/demo.zip","sha256":"abc","sizeBytes":10}}}]}`
	if err := os.WriteFile(catPath, []byte(catBody), 0o600); err != nil {
		t.Fatalf("write catalog failed: %v", err)
	}
	fileURL := "file:///" + filepath.ToSlash(catPath)
	if err := conn.WriteJSON(map[string]any{
		"id":     "2",
		"type":   "request",
		"method": "pilot.store.catalog",
		"params": map[string]any{"index_url": fileURL},
	}); err != nil {
		t.Fatalf("ws write store catalog failed: %v", err)
	}
	var catFrame struct {
		ID     string          `json:"id"`
		Type   string          `json:"type"`
		OK     bool            `json:"ok"`
		Result json.RawMessage `json:"result"`
	}
	if err := conn.ReadJSON(&catFrame); err != nil {
		t.Fatalf("ws read store catalog failed: %v", err)
	}
	if !catFrame.OK || catFrame.ID != "2" || !strings.Contains(string(catFrame.Result), `"comfyui-colab"`) {
		t.Fatalf("unexpected store catalog ws response: %+v %s", catFrame, string(catFrame.Result))
	}
}

func TestServerAccessKeyPersistenceAndLiveRotation(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "server-config.json")
	cfg := config.DefaultServerConfig()
	if generated, err := config.EnsureAPIKey(cfgPath, &cfg); err != nil || !generated || !strings.HasPrefix(cfg.APIKey, "cp_") {
		t.Fatalf("EnsureAPIKey failed: generated=%v key=%q err=%v", generated, cfg.APIKey, err)
	}
	initialKey := cfg.APIKey

	// Calling EnsureAPIKey again must be idempotent and keep existing key
	if generated, err := config.EnsureAPIKey(cfgPath, &cfg); err != nil || generated || cfg.APIKey != initialKey {
		t.Fatalf("second EnsureAPIKey changed key: generated=%v key=%q err=%v", generated, cfg.APIKey, err)
	}

	reg := plugin.NewRegistry()
	host, err := NewHost(context.Background(), cfg, paths.Layout{DataDir: tmp, OutputsDir: filepath.Join(tmp, "outputs")}, reg)
	if err != nil {
		t.Fatalf("NewHost failed: %v", err)
	}

	srv := NewServerWithSession(host, initialKey, "session-tok")
	srv.ConfigureAccess(cfg.ListenAddr, cfgPath, func(newKey string) error {
		latest, err := config.LoadServerConfig(cfgPath)
		if err != nil {
			return err
		}
		latest.APIKey = newKey
		return config.SaveServerConfig(cfgPath, latest)
	})
	ts := httptest.NewServer(srv)
	defer ts.Close()
	srv.SetBoundURL(ts.URL)

	// 1. Direct CLI auth using server's long-lived X-API-Key works
	req1, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/server/access", nil)
	req1.Header.Set("X-API-Key", initialKey)
	resp1, err := http.DefaultClient.Do(req1)
	if err != nil || resp1.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/server/access with X-API-Key failed: err=%v status=%v", err, resp1)
	}
	var acc1 ServerAccessInfo
	_ = json.NewDecoder(resp1.Body).Decode(&acc1)
	_ = resp1.Body.Close()
	if acc1.APIKey != initialKey || acc1.ServerURL != ts.URL || !acc1.APIKeySet {
		t.Fatalf("unexpected ServerAccessInfo: %+v", acc1)
	}

	// 2. Rotate key live via POST /api/server/access/rotate
	reqRot, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/server/access/rotate", nil)
	reqRot.Header.Set("Authorization", "Bearer session-tok")
	respRot, err := http.DefaultClient.Do(reqRot)
	if err != nil || respRot.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/server/access/rotate failed: err=%v", err)
	}
	var acc2 ServerAccessInfo
	_ = json.NewDecoder(respRot.Body).Decode(&acc2)
	_ = respRot.Body.Close()
	if acc2.APIKey == "" || acc2.APIKey == initialKey {
		t.Fatalf("expected new rotated API key, got %+v", acc2)
	}

	// 3. Old key is immediately rejected (401), new key succeeds (200) and is persisted to disk!
	reqOld, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/plugins", nil)
	reqOld.Header.Set("X-API-Key", initialKey)
	respOld, err := http.DefaultClient.Do(reqOld)
	if err != nil {
		t.Fatalf("old key request failed: %v", err)
	}
	_ = respOld.Body.Close()
	if respOld.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected old key to be rejected with 401, got %d", respOld.StatusCode)
	}

	reqNew, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/plugins", nil)
	reqNew.Header.Set("X-API-Key", acc2.APIKey)
	respNew, err := http.DefaultClient.Do(reqNew)
	if err != nil {
		t.Fatalf("new key request failed: %v", err)
	}
	_ = respNew.Body.Close()
	if respNew.StatusCode != http.StatusOK {
		t.Fatalf("expected new rotated key to succeed with 200, got %d", respNew.StatusCode)
	}

	reloaded, err := config.LoadServerConfig(cfgPath)
	if err != nil || reloaded.APIKey != acc2.APIKey {
		t.Fatalf("rotated key not persisted to server-config.json: %+v err=%v", reloaded, err)
	}
}

type guideEnabledPlugin struct {
	fakeScenarioPlugin
}

func (g *guideEnabledPlugin) HTTPHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/guide", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"version": "1.2.3",
			"topics": []map[string]any{
				{
					"id":           "overview",
					"title":        "Demo Scenario Overview",
					"summary":      "Scenario-specific usage summary",
					"when_to_read": "First time using demo scenario",
				},
			},
		})
	})
	mux.HandleFunc("/guide/", func(w http.ResponseWriter, r *http.Request) {
		slug := strings.TrimPrefix(r.URL.Path, "/guide/")
		if slug != "overview" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":      "overview",
			"title":   "Demo Scenario Overview",
			"version": "1.2.3",
			"content": "# Demo Scenario Guide\n\nComplete scenario guide body.",
		})
	})
	return mux
}

func TestServerDynamicGuideAggregatesCoreAndPluginGuides(t *testing.T) {
	tmp := t.TempDir()
	reg := plugin.NewRegistry()
	_ = reg.Register("guided", func(id string, _ map[string]any) (plugin.ScenarioPlugin, error) {
		return &guideEnabledPlugin{fakeScenarioPlugin: fakeScenarioPlugin{id: id}}, nil
	})
	_ = reg.Register("plain", func(id string, _ map[string]any) (plugin.ScenarioPlugin, error) {
		return &fakeScenarioPlugin{id: id}, nil
	})
	cfg := config.ServerConfig{
		ListenAddr:    "127.0.0.1:8189",
		DefaultPlugin: "demo-guided",
		Plugins: map[string]config.PluginEntryConfig{
			"demo-guided": {Type: "guided"},
			"demo-plain":  {Type: "plain"},
		},
	}
	host, err := NewHost(context.Background(), cfg, paths.Layout{DataDir: tmp, OutputsDir: filepath.Join(tmp, "outputs")}, reg)
	if err != nil {
		t.Fatalf("NewHost failed: %v", err)
	}
	srv := NewServer(host, "cp_guide_key")
	ts := httptest.NewServer(srv)
	defer ts.Close()

	doGet := func(path string) (int, []byte) {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+path, nil)
		req.Header.Set("X-API-Key", "cp_guide_key")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET %s failed: %v", path, err)
		}
		defer func() { _ = resp.Body.Close() }()
		var b strings.Builder
		buf := make([]byte, 4096)
		for {
			n, rErr := resp.Body.Read(buf)
			if n > 0 {
				b.Write(buf[:n])
			}
			if rErr != nil {
				break
			}
		}
		return resp.StatusCode, []byte(b.String())
	}

	// 1. Aggregated index must contain core topics + namespaced guided plugin topic (and gracefully skip plain plugin)
	status, raw := doGet("/api/guide")
	if status != http.StatusOK {
		t.Fatalf("GET /api/guide status=%d body=%s", status, string(raw))
	}
	var idx struct {
		ServerVersion string `json:"server_version"`
		Markdown      string `json:"markdown"`
		Topics        []struct {
			ID     string `json:"id"`
			Source string `json:"source"`
		} `json:"topics"`
	}
	if err := json.Unmarshal(raw, &idx); err != nil {
		t.Fatalf("decode /api/guide failed: %v", err)
	}
	hasCore, hasPlugin := false, false
	for _, tp := range idx.Topics {
		if tp.ID == "overview" && tp.Source == "server" {
			hasCore = true
		}
		if tp.ID == "demo-guided/overview" && tp.Source == "demo-guided" {
			hasPlugin = true
		}
	}
	if !hasCore || !hasPlugin || !strings.Contains(idx.Markdown, "demo-guided/overview") {
		t.Fatalf("unexpected aggregated guide index: %+v", idx)
	}

	// 2. Core article lookup
	statusCore, rawCore := doGet("/api/guide/cli")
	if statusCore != http.StatusOK || !strings.Contains(string(rawCore), "plugin-api") {
		t.Fatalf("GET /api/guide/cli unexpected: status=%d body=%s", statusCore, string(rawCore))
	}

	// 3. Namespaced plugin article lookup
	statusPlug, rawPlug := doGet("/api/guide/demo-guided/overview")
	if statusPlug != http.StatusOK || !strings.Contains(string(rawPlug), "Complete scenario guide body.") {
		t.Fatalf("GET /api/guide/demo-guided/overview unexpected: status=%d body=%s", statusPlug, string(rawPlug))
	}

	// 4. Plugin-filtered lookup & plugin-ID shorthand
	statusShort, rawShort := doGet("/api/guide/demo-guided")
	if statusShort != http.StatusOK || !strings.Contains(string(rawShort), "demo-guided/overview") {
		t.Fatalf("GET /api/guide/demo-guided unexpected: status=%d body=%s", statusShort, string(rawShort))
	}

	// 5. Unknown topic returns 404
	status404, _ := doGet("/api/guide/does-not-exist")
	if status404 != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown guide topic, got %d", status404)
	}
}
