package plugin

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"compute-pilot/internal/protocol"
)

const (
	ExternalProtocolVersion = 1
	pluginStartupTimeout    = protocol.ShortControlTimeout
	pluginInstancesTimeout  = 5 * time.Second
	pluginShutdownTimeout   = 5 * time.Second
	pluginExitGraceTimeout  = 3 * time.Second
)

// ExternalPackageManifest is stored in plugin.json inside each installed external plugin folder.
type ExternalPackageManifest struct {
	ID              string   `json:"id"`
	Type            string   `json:"type,omitempty"`
	Name            string   `json:"name,omitempty"`
	Version         string   `json:"version,omitempty"`
	Description     string   `json:"description,omitempty"`
	Tags            []string `json:"tags,omitempty"`
	ProtocolVersion int      `json:"protocol_version,omitempty"`
	Executable      string   `json:"executable"`
	WorkflowsSubdir string   `json:"workflows_subdir,omitempty"`
}

// DiscoveredPlugin pairs a parsed plugin.json with resolved absolute filesystem paths.
type DiscoveredPlugin struct {
	Manifest       ExternalPackageManifest
	PackageDir     string
	ExecutablePath string
	WorkflowsDir   string
}

// DiscoverExternalPlugins scans searchDirs for subdirectories containing a valid plugin.json.
// Earlier directories win on duplicate plugin IDs.
func DiscoverExternalPlugins(searchDirs []string) map[string]DiscoveredPlugin {
	found := make(map[string]DiscoveredPlugin)
	for _, root := range searchDirs {
		root = strings.TrimSpace(root)
		if root == "" {
			continue
		}
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, ent := range entries {
			if !ent.IsDir() {
				continue
			}
			pkgDir := filepath.Join(root, ent.Name())
			disc, err := LoadExternalPackage(pkgDir)
			if err != nil {
				continue
			}
			if _, exists := found[disc.Manifest.ID]; !exists {
				found[disc.Manifest.ID] = disc
			}
		}
	}
	return found
}

// LoadExternalPackage reads and validates plugin.json inside pkgDir.
func LoadExternalPackage(pkgDir string) (DiscoveredPlugin, error) {
	raw, err := os.ReadFile(filepath.Join(pkgDir, "plugin.json"))
	if err != nil {
		return DiscoveredPlugin{}, err
	}
	var m ExternalPackageManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return DiscoveredPlugin{}, fmt.Errorf("parse plugin.json in %s: %w", pkgDir, err)
	}
	m.ID = strings.TrimSpace(m.ID)
	m.Type = strings.TrimSpace(m.Type)
	m.Executable = strings.TrimSpace(m.Executable)
	if m.ID == "" {
		return DiscoveredPlugin{}, fmt.Errorf("plugin.json in %s missing id", pkgDir)
	}
	if m.Type == "" {
		m.Type = m.ID
	}
	if m.Executable == "" {
		return DiscoveredPlugin{}, fmt.Errorf("plugin.json in %s missing executable", pkgDir)
	}
	exePath := filepath.Clean(filepath.Join(pkgDir, m.Executable))
	cleanRoot := filepath.Clean(pkgDir)
	if !strings.HasPrefix(strings.ToLower(exePath), strings.ToLower(cleanRoot+string(os.PathSeparator))) {
		return DiscoveredPlugin{}, fmt.Errorf("plugin executable escapes package dir: %s", m.Executable)
	}
	if info, err := os.Stat(exePath); err != nil || info.IsDir() {
		return DiscoveredPlugin{}, fmt.Errorf("plugin executable not found: %s", exePath)
	}
	wfDir := ""
	wfSub := strings.TrimSpace(m.WorkflowsSubdir)
	if wfSub == "" {
		wfSub = "workflows"
	}
	candWF := filepath.Join(pkgDir, wfSub)
	if st, err := os.Stat(candWF); err == nil && st.IsDir() {
		wfDir = candWF
	}
	return DiscoveredPlugin{
		Manifest:       m,
		PackageDir:     pkgDir,
		ExecutablePath: exePath,
		WorkflowsDir:   wfDir,
	}, nil
}

// ExternalPlugin runs an independently distributed scenario plugin executable as a managed
// loopback HTTP sidecar and bridges it transparently to the Host's ScenarioPlugin contract.
type ExternalPlugin struct {
	id         string
	executable string
	wfDir      string
	options    map[string]any

	mu       sync.RWMutex
	manifest PluginManifest
	hasUI    bool
	baseURL  string
	token    string
	cmd      *exec.Cmd
	stdin    io.WriteCloser
	cancel   context.CancelFunc
	httpCli  *http.Client
	apiProxy http.Handler
	uiProxy  http.Handler
	host     HostContext
	exitCh   chan struct{}
}

type readyHandshake struct {
	Ready           bool           `json:"ready"`
	ProtocolVersion int            `json:"protocol_version"`
	HTTPURL         string         `json:"http_url"`
	HasUI           bool           `json:"has_ui"`
	Manifest        PluginManifest `json:"manifest"`
}

func NewExternalPlugin(id, executable, workflowsDir string, options map[string]any) *ExternalPlugin {
	return &ExternalPlugin{
		id:         id,
		executable: executable,
		wfDir:      workflowsDir,
		options:    options,
		httpCli: &http.Client{
			Timeout: 0,
		},
	}
}

func (p *ExternalPlugin) Manifest() PluginManifest {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.manifest
}

func (p *ExternalPlugin) HasUI() bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.hasUI
}

func (p *ExternalPlugin) resolveWorkflowsDir(host HostContext) string {
	wfDir := host.WorkflowsDir
	if p.wfDir == "" {
		return wfDir
	}
	if _, err := os.Stat(wfDir); err != nil {
		return p.wfDir
	}
	if ents, err := os.ReadDir(wfDir); err != nil || len(ents) == 0 {
		return p.wfDir
	}
	return wfDir
}

func (p *ExternalPlugin) awaitReadyHandshake(ctx context.Context, stdout io.Reader) (readyHandshake, error) {
	hsCh := make(chan readyHandshake, 1)
	errCh := make(chan error, 1)
	go func() {
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 0, 64*1024), 512*1024)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				continue
			}
			var hs readyHandshake
			if json.Unmarshal([]byte(line), &hs) == nil && hs.Ready && hs.HTTPURL != "" {
				hsCh <- hs
				for sc.Scan() {
				}
				return
			}
		}
		if err := sc.Err(); err != nil {
			errCh <- err
			return
		}
		errCh <- fmt.Errorf("external plugin %s exited before ready handshake", p.id)
	}()

	waitCtx, waitCancel := context.WithTimeout(ctx, pluginStartupTimeout)
	defer waitCancel()
	select {
	case hs := <-hsCh:
		return hs, nil
	case err := <-errCh:
		return readyHandshake{}, err
	case <-waitCtx.Done():
		return readyHandshake{}, fmt.Errorf("external plugin %s startup timed out", p.id)
	}
}

func buildPluginReverseProxy(targetURL *url.URL, prefix, token string) http.Handler {
	rp := httputil.NewSingleHostReverseProxy(targetURL)
	orig := rp.Director
	rp.Director = func(req *http.Request) {
		orig(req)
		sub := req.URL.Path
		if !strings.HasPrefix(sub, "/") {
			sub = "/" + sub
		}
		req.URL.Path = prefix + sub
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return rp
}

func (p *ExternalPlugin) Init(ctx context.Context, host HostContext) error {
	tokBytes := make([]byte, 24)
	if _, err := rand.Read(tokBytes); err != nil {
		return fmt.Errorf("generate plugin token: %w", err)
	}
	token := hex.EncodeToString(tokBytes)

	optsRaw, err := json.Marshal(p.options)
	if err != nil {
		return fmt.Errorf("marshal plugin options: %w", err)
	}
	if len(p.options) == 0 {
		optsRaw = []byte("{}")
	}

	wfDir := p.resolveWorkflowsDir(host)
	runCtx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(runCtx, p.executable, "--serve", "--listen", "127.0.0.1:0")
	configurePluginProc(cmd)
	cmd.Env = append(os.Environ(),
		"CP_PLUGIN_ID="+p.id,
		"CP_PLUGIN_TOKEN="+token,
		"CP_PLUGIN_DATA_DIR="+host.DataDir,
		"CP_GLOBAL_DATA_DIR="+host.GlobalDataDir,
		"CP_OUTPUT_DIR="+host.OutputDir,
		"CP_WORKFLOWS_DIR="+wfDir,
		"CP_PLUGIN_OPTIONS_JSON="+string(optsRaw),
	)

	stdinPipe, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return fmt.Errorf("plugin stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return fmt.Errorf("plugin stdout pipe: %w", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		cancel()
		return fmt.Errorf("plugin stderr pipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		cancel()
		return fmt.Errorf("start external plugin %s (%s): %w", p.id, p.executable, err)
	}

	exitCh := make(chan struct{})
	go func() {
		defer close(exitCh)
		_ = cmd.Wait()
	}()

	go func() {
		sc := bufio.NewScanner(stderr)
		sc.Buffer(make([]byte, 0, 64*1024), 512*1024)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line != "" && host.Events != nil {
				host.Events.EmitLog(p.id, "[stderr] "+line)
			}
		}
	}()

	hs, err := p.awaitReadyHandshake(ctx, stdout)
	if err != nil {
		cancel()
		return err
	}
	targetURL, err := url.Parse(hs.HTTPURL)
	if err != nil {
		cancel()
		return fmt.Errorf("invalid plugin http_url %q: %w", hs.HTTPURL, err)
	}

	p.mu.Lock()
	p.manifest = hs.Manifest
	if strings.TrimSpace(p.manifest.Type) == "" {
		p.manifest.Type = p.id
	}
	p.hasUI = hs.HasUI
	p.baseURL = strings.TrimRight(hs.HTTPURL, "/")
	p.token = token
	p.cmd = cmd
	p.stdin = stdinPipe
	p.cancel = cancel
	p.host = host
	p.exitCh = exitCh
	p.apiProxy = buildPluginReverseProxy(targetURL, "/_plugin/api", token)
	if hs.HasUI {
		p.uiProxy = buildPluginReverseProxy(targetURL, "/_plugin/ui", token)
	}
	p.mu.Unlock()

	go p.consumeEvents(runCtx)
	return nil
}

func (p *ExternalPlugin) consumeEvents(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		p.mu.RLock()
		baseURL := p.baseURL
		token := p.token
		host := p.host
		p.mu.RUnlock()

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/_plugin/events", nil)
		if err != nil {
			return
		}
		req.Header.Set("Authorization", "Bearer "+token)
		streamCli := &http.Client{Timeout: 0}
		resp, err := streamCli.Do(req)
		if err != nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(1 * time.Second):
				continue
			}
		}
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 0, 64*1024), 512*1024)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				continue
			}
			var ev struct {
				Event   string `json:"event"`
				Line    string `json:"line,omitempty"`
				Payload any    `json:"payload,omitempty"`
			}
			if json.Unmarshal([]byte(line), &ev) != nil || host.Events == nil {
				continue
			}
			switch ev.Event {
			case "instances.updated":
				host.Events.NotifyInstancesChanged()
			case "plugin.log":
				host.Events.EmitLog(p.id, ev.Line)
			default:
				if ev.Event != "" {
					host.Events.EmitEvent(ev.Event, ev.Payload)
				}
			}
		}
		_ = resp.Body.Close()
		select {
		case <-ctx.Done():
			return
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func (p *ExternalPlugin) callJSON(ctx context.Context, method, path string, in any, out any) error {
	p.mu.RLock()
	baseURL := p.baseURL
	token := p.token
	p.mu.RUnlock()
	if baseURL == "" {
		return fmt.Errorf("external plugin %s not initialized", p.id)
	}
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, baseURL+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := p.httpCli.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		var errObj struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(respBody, &errObj) == nil && errObj.Message != "" {
			return fmt.Errorf("%s", errObj.Message)
		}
		return fmt.Errorf("plugin %s HTTP %d: %s", p.id, resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	if out != nil && len(respBody) > 0 {
		return json.Unmarshal(respBody, out)
	}
	return nil
}

func (p *ExternalPlugin) Instances() []protocol.InstanceSummary {
	ctx, cancel := context.WithTimeout(context.Background(), pluginInstancesTimeout)
	defer cancel()
	var list []protocol.InstanceSummary
	if err := p.callJSON(ctx, http.MethodGet, "/_plugin/instances", nil, &list); err != nil {
		return nil
	}
	return list
}

func (p *ExternalPlugin) Start(ctx context.Context, req protocol.StartRequest) (protocol.InstanceSummary, error) {
	var out protocol.InstanceSummary
	if err := p.callJSON(ctx, http.MethodPost, "/_plugin/start", req, &out); err != nil {
		return protocol.InstanceSummary{}, err
	}
	return out, nil
}

func (p *ExternalPlugin) Stop(ctx context.Context, instanceID string, reason string) error {
	return p.callJSON(ctx, http.MethodPost, "/_plugin/stop", map[string]string{
		"instance_id": instanceID,
		"reason":      reason,
	}, nil)
}

func (p *ExternalPlugin) Invoke(ctx context.Context, action string, req protocol.ActionRequest) (protocol.ActionResponse, error) {
	var out protocol.ActionResponse
	if err := p.callJSON(ctx, http.MethodPost, "/_plugin/invoke/"+url.PathEscape(action), req, &out); err != nil {
		return protocol.ActionResponse{}, err
	}
	return out, nil
}

func (p *ExternalPlugin) HTTPHandler() http.Handler {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.apiProxy
}

func (p *ExternalPlugin) UIHandler() http.Handler {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.uiProxy
}

func (p *ExternalPlugin) Shutdown(ctx context.Context) error {
	p.mu.RLock()
	cancel := p.cancel
	stdin := p.stdin
	exitCh := p.exitCh
	baseURL := p.baseURL
	p.mu.RUnlock()
	if baseURL != "" {
		sCtx, sCancel := context.WithTimeout(ctx, pluginShutdownTimeout)
		_ = p.callJSON(sCtx, http.MethodPost, "/_plugin/shutdown", map[string]any{}, nil)
		sCancel()
	}
	if stdin != nil {
		_ = stdin.Close()
	}
	if cancel != nil {
		cancel()
	}
	if exitCh != nil {
		select {
		case <-exitCh:
		case <-time.After(pluginExitGraceTimeout):
		}
	}
	return nil
}

// CurrentPlatformKey matches the standardized platform key used in static catalogs.
func CurrentPlatformKey() string {
	arch := runtime.GOARCH
	switch arch {
	case "amd64":
		arch = "x86_64"
	case "arm64":
		arch = "aarch64"
	}
	return runtime.GOOS + "-" + arch
}

var (
	_ ScenarioPlugin    = (*ExternalPlugin)(nil)
	_ HTTPRouteProvider = (*ExternalPlugin)(nil)
	_ UIHandlerProvider = (*ExternalPlugin)(nil)
)
