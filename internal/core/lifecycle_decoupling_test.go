package core

import (
	"bytes"
	"context"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"compute-pilot/internal/protocol"
	"compute-pilot/internal/store"
)

// blockingLifecycleBackend simulates slow cloud/store mutations to verify that client
// HTTP disconnects or WebSocket closes NEVER cancel server-owned Start/Stop/Invoke/Install.
type blockingLifecycleBackend struct {
	startedCh chan string
	releaseCh chan struct{}
	ctxSawErr atomic.Bool
	completed atomic.Int32
	pluginH   http.Handler
}

func (b *blockingLifecycleBackend) runOp(op string, ctx context.Context) error {
	select {
	case b.startedCh <- op:
	default:
	}
	select {
	case <-ctx.Done():
		b.ctxSawErr.Store(true)
		return ctx.Err()
	case <-b.releaseCh:
		if ctx.Err() != nil {
			b.ctxSawErr.Store(true)
			return ctx.Err()
		}
		b.completed.Add(1)
		return nil
	}
}

func (b *blockingLifecycleBackend) OutputDir() string { return "" }
func (b *blockingLifecycleBackend) Plugins() protocol.PluginsResponse {
	return protocol.PluginsResponse{
		DefaultPlugin: "demo",
		Plugins: []protocol.PluginSummary{
			{ID: "demo", Name: "Demo", Type: "demo", Version: "1.0.0", Actions: []string{"build-assets"}},
		},
	}
}
func (b *blockingLifecycleBackend) Instances() protocol.InstancesResponse {
	return protocol.InstancesResponse{ServerVersion: protocol.ServerVersion}
}
func (b *blockingLifecycleBackend) Start(ctx context.Context, req protocol.StartRequest) (protocol.InstanceSummary, error) {
	if err := b.runOp("start", ctx); err != nil {
		return protocol.InstanceSummary{}, err
	}
	return protocol.InstanceSummary{ID: "primary", PluginID: "demo", State: protocol.StateReady}, nil
}
func (b *blockingLifecycleBackend) Stop(ctx context.Context, req protocol.StopRequest) error {
	return b.runOp("stop", ctx)
}
func (b *blockingLifecycleBackend) Invoke(ctx context.Context, action string, req protocol.ActionRequest) (protocol.ActionResponse, error) {
	if err := b.runOp("invoke:"+action, ctx); err != nil {
		return protocol.ActionResponse{}, err
	}
	return protocol.ActionResponse{PluginID: "demo", Action: action}, nil
}
func (b *blockingLifecycleBackend) RecentLogs() []LogEntry { return nil }
func (b *blockingLifecycleBackend) SubscribeEvents() (chan protocol.ServerEvent, func()) {
	ch := make(chan protocol.ServerEvent, 4)
	return ch, func() {}
}
func (b *blockingLifecycleBackend) PluginHTTPHandler(id string) http.Handler {
	if id == "demo" {
		return b.pluginH
	}
	return nil
}
func (b *blockingLifecycleBackend) PluginUIAssets(id string) (fs.FS, string, bool) {
	return nil, "", false
}
func (b *blockingLifecycleBackend) StoreCatalog(ctx context.Context, overrideURL string) (store.CatalogResponse, error) {
	return store.CatalogResponse{}, nil
}
func (b *blockingLifecycleBackend) InstallPlugin(ctx context.Context, pluginID, overrideURL string) (protocol.PluginsResponse, error) {
	if err := b.runOp("install:"+pluginID, ctx); err != nil {
		return protocol.PluginsResponse{}, err
	}
	return b.Plugins(), nil
}

func TestCoreServerLifecycleEndpointsSurviveImmediateHTTPClientAbort(t *testing.T) {
	cases := []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{"POST /api/start", http.MethodPost, "/api/start", `{"plugin_id":"demo"}`},
		{"POST /api/stop", http.MethodPost, "/api/stop", `{"plugin_id":"demo","instance_id":"primary"}`},
		{"POST /api/action/build-assets", http.MethodPost, "/api/action/build-assets", `{"plugin_id":"demo"}`},
		{"POST /api/plugins/demo/actions/build-assets", http.MethodPost, "/api/plugins/demo/actions/build-assets", `{}`},
		{"POST /api/store/install", http.MethodPost, "/api/store/install", `{"id":"demo"}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bk := &blockingLifecycleBackend{
				startedCh: make(chan string, 1),
				releaseCh: make(chan struct{}),
			}
			srv := NewServer(bk, "test-key")
			ts := httptest.NewServer(srv)
			defer ts.Close()

			reqCtx, cancelReq := context.WithCancel(context.Background())
			req, _ := http.NewRequestWithContext(reqCtx, tc.method, ts.URL+tc.path, bytes.NewBufferString(tc.body))
			req.Header.Set(protocol.HeaderAPIKey, "test-key")
			req.Header.Set("Content-Type", "application/json")

			clientDone := make(chan struct{})
			go func() {
				resp, err := http.DefaultClient.Do(req)
				if err == nil && resp != nil {
					_ = resp.Body.Close()
				}
				close(clientDone)
			}()

			select {
			case <-bk.startedCh:
			case <-time.After(2 * time.Second):
				t.Fatalf("%s did not enter backend handler", tc.name)
			}

			// Abort client HTTP connection mid-flight!
			cancelReq()
			<-clientDone
			time.Sleep(40 * time.Millisecond)

			if bk.ctxSawErr.Load() {
				t.Fatalf("%s: backend context was cancelled when HTTP client aborted!", tc.name)
			}

			close(bk.releaseCh)
			deadline := time.Now().Add(2 * time.Second)
			for time.Now().Before(deadline) && bk.completed.Load() == 0 {
				time.Sleep(10 * time.Millisecond)
			}
			if bk.completed.Load() != 1 || bk.ctxSawErr.Load() {
				t.Fatalf("%s: expected server mutation to complete cleanly despite client disconnect (completed=%d sawErr=%v)",
					tc.name, bk.completed.Load(), bk.ctxSawErr.Load())
			}
		})
	}
}

func TestCoreServerPluginMutatingProxyDetachesCancel(t *testing.T) {
	startedCh := make(chan struct{}, 1)
	releaseCh := make(chan struct{})
	var sawErr atomic.Bool
	var completed atomic.Int32

	bk := &blockingLifecycleBackend{
		startedCh: make(chan string, 1),
		releaseCh: make(chan struct{}),
		pluginH: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			startedCh <- struct{}{}
			select {
			case <-r.Context().Done():
				sawErr.Store(true)
			case <-releaseCh:
				if r.Context().Err() != nil {
					sawErr.Store(true)
				} else {
					completed.Add(1)
				}
			}
			w.WriteHeader(http.StatusOK)
		}),
	}

	srv := NewServer(bk, "test-key")
	ts := httptest.NewServer(srv)
	defer ts.Close()

	reqCtx, cancelReq := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(reqCtx, http.MethodPost, ts.URL+"/api/plugins/demo/rescue", bytes.NewBufferString(`{}`))
	req.Header.Set(protocol.HeaderAPIKey, "test-key")

	clientDone := make(chan struct{})
	go func() {
		resp, err := http.DefaultClient.Do(req)
		if err == nil && resp != nil {
			_ = resp.Body.Close()
		}
		close(clientDone)
	}()

	select {
	case <-startedCh:
	case <-time.After(2 * time.Second):
		t.Fatal("proxied plugin handler did not start")
	}

	cancelReq()
	<-clientDone
	time.Sleep(40 * time.Millisecond)
	close(releaseCh)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && completed.Load() == 0 {
		time.Sleep(10 * time.Millisecond)
	}
	if completed.Load() != 1 || sawErr.Load() {
		t.Fatalf("proxied POST /api/plugins/demo/rescue should not cancel upstream on client disconnect (completed=%d sawErr=%v)",
			completed.Load(), sawErr.Load())
	}
}

func TestCoreServerWebSocketMutationsSurviveImmediateDisconnect(t *testing.T) {
	for _, method := range []string{"pilot.start", "pilot.stop", "pilot.store.install"} {
		t.Run(method, func(t *testing.T) {
			bk := &blockingLifecycleBackend{
				startedCh: make(chan string, 1),
				releaseCh: make(chan struct{}),
			}
			srv := NewServer(bk, "test-key")
			ts := httptest.NewServer(srv)
			defer ts.Close()

			wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws?token=test-key"
			conn, resp, err := websocket.DefaultDialer.Dial(wsURL, nil)
			if resp != nil {
				_ = resp.Body.Close()
			}
			if err != nil {
				t.Fatalf("ws dial failed: %v", err)
			}

			if err := conn.WriteJSON(map[string]any{
				"id":     "req-1",
				"type":   "request",
				"method": method,
				"params": map[string]any{"id": "demo", "plugin_id": "demo"},
			}); err != nil {
				t.Fatalf("ws write failed: %v", err)
			}

			select {
			case <-bk.startedCh:
			case <-time.After(2 * time.Second):
				t.Fatalf("ws %s did not reach backend", method)
			}

			// Immediately close WebSocket connection mid-operation!
			_ = conn.Close()
			time.Sleep(40 * time.Millisecond)

			if bk.ctxSawErr.Load() {
				t.Fatalf("ws %s: backend context cancelled on WS disconnect!", method)
			}

			close(bk.releaseCh)
			deadline := time.Now().Add(2 * time.Second)
			for time.Now().Before(deadline) && bk.completed.Load() == 0 {
				time.Sleep(10 * time.Millisecond)
			}
			if bk.completed.Load() != 1 || bk.ctxSawErr.Load() {
				t.Fatalf("ws %s: mutation failed to complete cleanly after WS disconnect", method)
			}
		})
	}
}
