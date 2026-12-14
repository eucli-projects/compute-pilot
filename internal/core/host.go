package core

import (
	"context"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"compute-pilot/internal/config"
	"compute-pilot/internal/paths"
	"compute-pilot/internal/plugin"
	"compute-pilot/internal/protocol"
)

type LogEntry struct {
	Time     string `json:"time"`
	PluginID string `json:"plugin_id,omitempty"`
	Line     string `json:"line"`
}

// Host is the domain-blind microkernel that owns ONLY:
//   - plugin lifecycle (init / shutdown)
//   - isolated per-plugin data dirs, HTTP routes, and self-hosted UI mounting
//   - unified WebSocket event bus & log ring buffer
//   - read-only global instance aggregation and Start/Stop/Invoke passthrough.
//
// Zero imports of concrete plugins, watchdogs, SSH tunnels, cloud drives, or rescue packages.
type Host struct {
	cfg        config.ServerConfig
	layout     paths.Layout
	plugins    map[string]plugin.ScenarioPlugin
	pluginDirs map[string]string

	portMu      sync.Mutex
	logMu       sync.Mutex
	recentLogs  []LogEntry
	subMu       sync.Mutex
	subscribers map[chan protocol.ServerEvent]struct{}
}

func NewHost(ctx context.Context, cfg config.ServerConfig, layout paths.Layout, reg *plugin.Registry) (*Host, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	h := &Host{
		cfg:         cfg,
		layout:      layout,
		plugins:     make(map[string]plugin.ScenarioPlugin, len(cfg.Plugins)),
		pluginDirs:  make(map[string]string, len(cfg.Plugins)),
		subscribers: make(map[chan protocol.ServerEvent]struct{}),
	}

	outDir := h.OutputDir()
	wfDir := h.WorkflowsDir()
	_ = os.MkdirAll(outDir, 0o755)

	ids := make([]string, 0, len(cfg.Plugins))
	for id := range cfg.Plugins {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	for _, id := range ids {
		entry := cfg.Plugins[id]
		p, err := reg.Create(entry.Type, id, entry.Options)
		if err != nil {
			_ = h.Shutdown(context.Background())
			return nil, fmt.Errorf("create plugin %q (type=%s): %w", id, entry.Type, err)
		}
		pDir := filepath.Join(layout.DataDir, "plugins", sanitizeSegment(id))
		if err := os.MkdirAll(pDir, 0o755); err != nil {
			_ = h.Shutdown(context.Background())
			return nil, fmt.Errorf("prepare data dir for plugin %q: %w", id, err)
		}
		h.plugins[id] = p
		h.pluginDirs[id] = pDir

		hctx := plugin.HostContext{
			PluginID:      id,
			DataDir:       pDir,
			GlobalDataDir: layout.DataDir,
			OutputDir:     outDir,
			WorkflowsDir:  wfDir,
			Events:        h,
			AllocatePort:  h.allocateLoopbackPort,
		}
		if err := p.Init(ctx, hctx); err != nil {
			_ = h.Shutdown(context.Background())
			return nil, fmt.Errorf("init plugin %q: %w", id, err)
		}
	}
	return h, nil
}

func (h *Host) OutputDir() string {
	if strings.TrimSpace(h.cfg.OutputDir) != "" {
		return h.cfg.OutputDir
	}
	return h.layout.OutputsDir
}

func (h *Host) WorkflowsDir() string {
	if strings.TrimSpace(h.cfg.WorkflowsDir) != "" {
		return h.cfg.WorkflowsDir
	}
	return h.layout.WorkflowsDir
}

func (h *Host) Shutdown(ctx context.Context) error {
	var firstErr error
	for id, p := range h.plugins {
		if err := p.Shutdown(ctx); err != nil && firstErr == nil {
			firstErr = fmt.Errorf("shutdown plugin %q: %w", id, err)
		}
	}
	return firstErr
}

// EventEmitter implementation exposed to plugins via HostContext.
func (h *Host) NotifyInstancesChanged() {
	h.EmitEvent("instances.updated", h.Instances())
}

func (h *Host) EmitEvent(name string, payload any) {
	ev := protocol.ServerEvent{Type: "event", Event: name, Payload: payload}
	h.subMu.Lock()
	for ch := range h.subscribers {
		select {
		case ch <- ev:
		default:
		}
	}
	h.subMu.Unlock()
}

func (h *Host) EmitLog(pluginID, line string) {
	entry := LogEntry{
		Time:     time.Now().Format("15:04:05"),
		PluginID: pluginID,
		Line:     line,
	}
	h.logMu.Lock()
	h.recentLogs = append(h.recentLogs, entry)
	if len(h.recentLogs) > 250 {
		h.recentLogs = h.recentLogs[len(h.recentLogs)-250:]
	}
	h.logMu.Unlock()
	h.EmitEvent("plugin.log", entry)
}

func (h *Host) SubscribeEvents() (chan protocol.ServerEvent, func()) {
	ch := make(chan protocol.ServerEvent, 64)
	h.subMu.Lock()
	h.subscribers[ch] = struct{}{}
	h.subMu.Unlock()
	return ch, func() {
		h.subMu.Lock()
		delete(h.subscribers, ch)
		h.subMu.Unlock()
	}
}

func (h *Host) RecentLogs() []LogEntry {
	h.logMu.Lock()
	defer h.logMu.Unlock()
	cp := make([]LogEntry, len(h.recentLogs))
	copy(cp, h.recentLogs)
	return cp
}

func (h *Host) Plugins() protocol.PluginsResponse {
	list := make([]protocol.PluginSummary, 0, len(h.plugins))
	for id, p := range h.plugins {
		m := p.Manifest()
		_, hasUI := p.(plugin.UIProvider)
		_, hasAPI := p.(plugin.HTTPRouteProvider)
		name := strings.TrimSpace(m.Name)
		if name == "" {
			name = id
		}
		ps := protocol.PluginSummary{
			ID:          id,
			Name:        name,
			Type:        m.Type,
			Version:     m.Version,
			Description: m.Description,
			Tags:        append([]string(nil), m.Tags...),
			Actions:     append([]string(nil), m.Actions...),
			HasUI:       hasUI,
			DataDir:     h.pluginDirs[id],
		}
		if hasUI {
			ps.UIURL = "/plugins/" + url.PathEscape(id) + "/ui/"
		}
		if hasAPI {
			ps.APIBase = "/api/plugins/" + url.PathEscape(id)
		}
		list = append(list, ps)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	return protocol.PluginsResponse{
		DefaultPlugin: h.cfg.DefaultPlugin,
		Plugins:       list,
	}
}

func (h *Host) Instances() protocol.InstancesResponse {
	all := make([]protocol.InstanceSummary, 0)
	active := 0
	for id, p := range h.plugins {
		for _, inst := range p.Instances() {
			if strings.TrimSpace(inst.PluginID) == "" {
				inst.PluginID = id
			}
			if inst.State != protocol.StateStopped {
				active++
			}
			all = append(all, inst)
		}
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].PluginID != all[j].PluginID {
			return all[i].PluginID < all[j].PluginID
		}
		return all[i].ID < all[j].ID
	})
	return protocol.InstancesResponse{
		ServerVersion: protocol.ServerVersion,
		ActiveCount:   active,
		Instances:     all,
	}
}

func (h *Host) resolvePlugin(pluginID string) (string, plugin.ScenarioPlugin, error) {
	id, err := h.cfg.ResolvePluginID(pluginID)
	if err != nil {
		return "", nil, err
	}
	p, ok := h.plugins[id]
	if !ok {
		return "", nil, fmt.Errorf("plugin %q not loaded", id)
	}
	return id, p, nil
}

func (h *Host) Start(ctx context.Context, req protocol.StartRequest) (protocol.InstanceSummary, error) {
	id, p, err := h.resolvePlugin(req.PluginID)
	if err != nil {
		return protocol.InstanceSummary{}, err
	}
	req.PluginID = id
	summary, err := p.Start(ctx, req)
	h.NotifyInstancesChanged()
	if err != nil {
		return protocol.InstanceSummary{}, err
	}
	if summary.PluginID == "" {
		summary.PluginID = id
	}
	return summary, nil
}

func (h *Host) Stop(ctx context.Context, req protocol.StopRequest) error {
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		reason = "manual_stop"
	}
	pid := strings.TrimSpace(req.PluginID)
	instID := strings.TrimSpace(req.InstanceID)

	if pid != "" {
		_, p, err := h.resolvePlugin(pid)
		if err != nil {
			return err
		}
		err = p.Stop(ctx, instID, reason)
		h.NotifyInstancesChanged()
		return err
	}

	// If only instance_id is given, find the plugin that owns that instance.
	if instID != "" && !strings.EqualFold(instID, "all") {
		for _, p := range h.plugins {
			for _, inst := range p.Instances() {
				if inst.ID == instID {
					err := p.Stop(ctx, instID, reason)
					h.NotifyInstancesChanged()
					return err
				}
			}
		}
		return fmt.Errorf("instance %q not found in any loaded plugin", instID)
	}

	// Stop all active instances across all plugins when instance_id is "all" or empty with no plugin_id.
	var firstErr error
	for _, p := range h.plugins {
		if err := p.Stop(ctx, instID, reason); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	h.NotifyInstancesChanged()
	return firstErr
}

func (h *Host) Invoke(ctx context.Context, action string, req protocol.ActionRequest) (protocol.ActionResponse, error) {
	id, p, err := h.resolvePlugin(req.PluginID)
	if err != nil {
		return protocol.ActionResponse{}, err
	}
	req.PluginID = id
	resp, err := p.Invoke(ctx, action, req)
	h.NotifyInstancesChanged()
	if err != nil {
		return protocol.ActionResponse{}, err
	}
	if resp.PluginID == "" {
		resp.PluginID = id
	}
	if resp.Action == "" {
		resp.Action = action
	}
	return resp, nil
}

func (h *Host) PluginHTTPHandler(id string) http.Handler {
	p, ok := h.plugins[id]
	if !ok {
		return nil
	}
	if hp, ok := p.(plugin.HTTPRouteProvider); ok {
		return hp.HTTPHandler()
	}
	return nil
}

func (h *Host) PluginUIAssets(id string) (fs.FS, string, bool) {
	p, ok := h.plugins[id]
	if !ok {
		return nil, "", false
	}
	if up, ok := p.(plugin.UIProvider); ok {
		f, entry := up.UIAssets()
		if f != nil {
			return f, entry, true
		}
	}
	return nil, "", false
}

func (h *Host) allocateLoopbackPort(preferred int) (int, error) {
	h.portMu.Lock()
	defer h.portMu.Unlock()

	used := make(map[int]bool)
	for _, p := range h.plugins {
		for _, inst := range p.Instances() {
			if inst.State == protocol.StateStopped || inst.AccessURL == "" {
				continue
			}
			if u, err := url.Parse(inst.AccessURL); err == nil && u.Port() != "" {
				var pNum int
				if _, sErr := fmt.Sscanf(u.Port(), "%d", &pNum); sErr == nil && pNum > 0 {
					used[pNum] = true
				}
			}
		}
	}
	if preferred <= 0 {
		preferred = 8188
	}
	for port := preferred; port < preferred+200; port++ {
		if used[port] {
			continue
		}
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err == nil {
			_ = ln.Close()
			return port, nil
		}
	}
	return 0, fmt.Errorf("no free loopback port starting from %d", preferred)
}

func sanitizeSegment(s string) string {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "" {
		return "default"
	}
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	return b.String()
}
