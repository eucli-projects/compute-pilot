package core

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"compute-pilot/internal/protocol"
)

type wsRequestFrame struct {
	ID     string          `json:"id"`
	Type   string          `json:"type"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

type wsResponseFrame struct {
	ID     string         `json:"id"`
	Type   string         `json:"type"`
	OK     bool           `json:"ok"`
	Result any            `json:"result,omitempty"`
	Error  map[string]any `json:"error,omitempty"`
}

var wsUpgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true },
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	if !s.isAuthorized(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	conn, err := wsUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()

	var writeMu sync.Mutex
	writeSafe := func(v any) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		return conn.WriteJSON(v)
	}

	evCh, unsub := s.backend.SubscribeEvents()
	defer unsub()

	done := make(chan struct{})
	defer close(done)

	go func() {
		for {
			select {
			case <-done:
				return
			case ev := <-evCh:
				if err := writeSafe(ev); err != nil {
					return
				}
			}
		}
	}()

	for {
		var frame wsRequestFrame
		if err := conn.ReadJSON(&frame); err != nil {
			return
		}
		if frame.ID == "" || frame.Type != "request" {
			continue
		}
		go func(f wsRequestFrame) {
			res, dErr := s.dispatchWSSafe(context.Background(), f.Method, f.Params)
			resp := wsResponseFrame{ID: f.ID, Type: "response", OK: dErr == nil, Result: res}
			if dErr != nil {
				resp.Error = map[string]any{"message": dErr.Error()}
			}
			_ = writeSafe(resp)
		}(frame)
	}
}

func (s *Server) dispatchWSSafe(ctx context.Context, method string, params json.RawMessage) (res any, err error) {
	defer func() {
		if rec := recover(); rec != nil {
			err = fmt.Errorf("rpc panic: %v", rec)
		}
	}()
	return s.dispatchWS(ctx, method, params)
}

func (s *Server) dispatchWS(ctx context.Context, method string, params json.RawMessage) (any, error) {
	switch method {
	case "pilot.health":
		return map[string]any{
			"ok":            true,
			"serverVersion": protocol.ServerVersion,
			"outputDir":     s.backend.OutputDir(),
			"time":          time.Now().UTC().Format(time.RFC3339),
		}, nil
	case "pilot.plugins":
		return s.backend.Plugins(), nil
	case "pilot.instances":
		return s.backend.Instances(), nil
	case "pilot.logs.recent":
		entries := s.backend.RecentLogs()
		lines := make([]string, 0, len(entries))
		for _, e := range entries {
			if e.PluginID != "" {
				lines = append(lines, fmt.Sprintf("[%s] [%s] %s", e.Time, e.PluginID, e.Line))
			} else {
				lines = append(lines, fmt.Sprintf("[%s] %s", e.Time, e.Line))
			}
		}
		return map[string]any{"logs": entries, "lines": lines}, nil
	case "pilot.start":
		var req protocol.StartRequest
		if len(params) > 0 {
			if err := json.Unmarshal(params, &req); err != nil {
				return nil, err
			}
		}
		return s.backend.Start(ctx, req)
	case "pilot.stop":
		var req protocol.StopRequest
		_ = json.Unmarshal(params, &req)
		if strings.TrimSpace(req.Reason) == "" {
			req.Reason = "desktop_stop"
		}
		if err := s.backend.Stop(ctx, req); err != nil {
			return nil, err
		}
		return s.backend.Instances(), nil
	case "pilot.action":
		var p struct {
			Action  string                 `json:"action"`
			Request protocol.ActionRequest `json:"request"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, err
		}
		return s.backend.Invoke(ctx, p.Action, p.Request)
	case "pilot.store.catalog":
		sb, ok := s.backend.(StoreBackend)
		if !ok {
			return nil, fmt.Errorf("plugin store not supported")
		}
		var p struct {
			IndexURL string `json:"index_url,omitempty"`
		}
		if len(params) > 0 {
			_ = json.Unmarshal(params, &p)
		}
		return sb.StoreCatalog(ctx, p.IndexURL)
	case "pilot.store.install":
		sb, ok := s.backend.(StoreBackend)
		if !ok {
			return nil, fmt.Errorf("plugin store not supported")
		}
		var p struct {
			ID       string `json:"id"`
			IndexURL string `json:"index_url,omitempty"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, err
		}
		return sb.InstallPlugin(ctx, p.ID, p.IndexURL)
	case "pilot.server.access":
		return s.ServerAccess(), nil
	case "pilot.server.access.rotate":
		return s.RotateAPIKey()
	default:
		return nil, fmt.Errorf("unknown rpc method: %s", method)
	}
}
