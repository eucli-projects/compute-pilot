package core

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"testing/fstest"

	"compute-pilot/internal/config"
	"compute-pilot/internal/paths"
	"compute-pilot/internal/plugin"
	"compute-pilot/internal/protocol"
)

type fakeScenarioPlugin struct {
	mu        sync.Mutex
	id        string
	host      plugin.HostContext
	instances map[string]protocol.InstanceSummary
	shutdown  bool
}

func (f *fakeScenarioPlugin) Manifest() plugin.PluginManifest {
	return plugin.PluginManifest{
		Name:        "Fake Scenario " + f.id,
		Type:        "fake",
		Version:     "1.0.0",
		Description: "In-memory test scenario plugin",
		Tags:        []string{"test"},
		Actions:     []string{"ping"},
	}
}

func (f *fakeScenarioPlugin) Init(_ context.Context, host plugin.HostContext) error {
	f.host = host
	f.instances = make(map[string]protocol.InstanceSummary)
	return os.WriteFile(filepath.Join(host.DataDir, "marker.txt"), []byte("ok"), 0o644)
}

func (f *fakeScenarioPlugin) Instances() []protocol.InstanceSummary {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]protocol.InstanceSummary, 0, len(f.instances))
	for _, v := range f.instances {
		out = append(out, v)
	}
	return out
}

func (f *fakeScenarioPlugin) Start(_ context.Context, req protocol.StartRequest) (protocol.InstanceSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	instID := req.InstanceID
	if instID == "" {
		instID = "inst-1"
	}
	sum := protocol.InstanceSummary{
		ID:        instID,
		PluginID:  f.id,
		Title:     "Demo Instance",
		State:     protocol.StateReady,
		AccessURL: "http://127.0.0.1:9999",
		Tags:      []string{"demo"},
		Metrics:   []protocol.MetricItem{{Label: "Status", Value: "OK"}},
	}
	f.instances[instID] = sum
	f.host.Events.EmitLog(f.id, "started "+instID)
	return sum, nil
}

func (f *fakeScenarioPlugin) Stop(_ context.Context, instanceID, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if instanceID == "" || instanceID == "all" {
		clear(f.instances)
		return nil
	}
	delete(f.instances, instanceID)
	return nil
}

func (f *fakeScenarioPlugin) Invoke(_ context.Context, action string, req protocol.ActionRequest) (protocol.ActionResponse, error) {
	return protocol.ActionResponse{
		PluginID:   f.id,
		InstanceID: req.InstanceID,
		Action:     action,
		Data:       json.RawMessage(`{"pong":true}`),
	}, nil
}

func (f *fakeScenarioPlugin) Shutdown(_ context.Context) error {
	f.shutdown = true
	return nil
}

func (f *fakeScenarioPlugin) UIAssets() (fs.FS, string) {
	return fstest.MapFS{"index.html": {Data: []byte("<html>fake-ui</html>")}}, "index.html"
}

func (f *fakeScenarioPlugin) HTTPHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/ping", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	return mux
}

func TestHostMicrokernelLifecycleIsolationAndRouting(t *testing.T) {
	tmp := t.TempDir()
	layout := paths.Layout{
		DataDir:    tmp,
		OutputsDir: filepath.Join(tmp, "outputs"),
	}
	reg := plugin.NewRegistry()
	var created *fakeScenarioPlugin
	if err := reg.Register("fake", func(id string, _ map[string]any) (plugin.ScenarioPlugin, error) {
		created = &fakeScenarioPlugin{id: id}
		return created, nil
	}); err != nil {
		t.Fatalf("register failed: %v", err)
	}

	cfg := config.ServerConfig{
		ListenAddr:    "127.0.0.1:8189",
		DefaultPlugin: "demo-a",
		Plugins: map[string]config.PluginEntryConfig{
			"demo-a": {Type: "fake"},
		},
	}

	host, err := NewHost(context.Background(), cfg, layout, reg)
	if err != nil {
		t.Fatalf("NewHost failed: %v", err)
	}

	// Verify isolated plugin data dir
	markerPath := filepath.Join(tmp, "plugins", "demo-a", "marker.txt")
	if _, err := os.Stat(markerPath); err != nil {
		t.Fatalf("expected isolated plugin data dir marker: %v", err)
	}

	// Verify plugin summary & UI/API mount metadata
	plist := host.Plugins()
	if len(plist.Plugins) != 1 || !plist.Plugins[0].HasUI || plist.Plugins[0].UIURL != "/plugins/demo-a/ui/" {
		t.Fatalf("unexpected plugins response: %+v", plist)
	}

	// Start -> Instances -> Stop -> Shutdown
	evCh, unsub := host.SubscribeEvents()
	defer unsub()

	inst, err := host.Start(context.Background(), protocol.StartRequest{InstanceID: "alpha"})
	if err != nil || inst.ID != "alpha" {
		t.Fatalf("start failed: inst=%+v err=%v", inst, err)
	}
	if host.Instances().ActiveCount != 1 {
		t.Fatalf("expected 1 active instance")
	}

	// Check event emitted
	select {
	case ev := <-evCh:
		if ev.Type != "event" {
			t.Fatalf("unexpected event: %+v", ev)
		}
	default:
		t.Fatalf("expected at least one event broadcast")
	}

	if err := host.Stop(context.Background(), protocol.StopRequest{InstanceID: "alpha"}); err != nil {
		t.Fatalf("stop failed: %v", err)
	}
	if host.Instances().ActiveCount != 0 {
		t.Fatalf("expected 0 active instances after stop")
	}

	if err := host.Shutdown(context.Background()); err != nil || !created.shutdown {
		t.Fatalf("expected clean plugin shutdown")
	}
}
