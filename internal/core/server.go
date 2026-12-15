package core

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"compute-pilot/internal/config"
	"compute-pilot/internal/protocol"
	"compute-pilot/internal/store"
)

// Backend abstracts the microkernel Host so HTTP and WebSocket servers are trivially testable.
type Backend interface {
	OutputDir() string
	Plugins() protocol.PluginsResponse
	Instances() protocol.InstancesResponse
	Start(ctx context.Context, req protocol.StartRequest) (protocol.InstanceSummary, error)
	Stop(ctx context.Context, req protocol.StopRequest) error
	Invoke(ctx context.Context, action string, req protocol.ActionRequest) (protocol.ActionResponse, error)
	RecentLogs() []LogEntry
	SubscribeEvents() (chan protocol.ServerEvent, func())
	PluginHTTPHandler(id string) http.Handler
	PluginUIAssets(id string) (fs.FS, string, bool)
}

type UIHandlerBackend interface {
	PluginUIHandler(id string) http.Handler
}

type StoreBackend interface {
	StoreCatalog(ctx context.Context, overrideURL string) (store.CatalogResponse, error)
	InstallPlugin(ctx context.Context, pluginID, overrideURL string) (protocol.PluginsResponse, error)
}

type ServerAccessInfo struct {
	ServerURL  string `json:"server_url"`
	ListenAddr string `json:"listen_addr"`
	APIKey     string `json:"api_key"`
	APIKeySet  bool   `json:"api_key_set"`
	ConfigFile string `json:"config_file,omitempty"`
}

type Server struct {
	backend      Backend
	keyMu        sync.RWMutex
	apiKey       string
	sessionToken string
	listenAddr   string
	boundURL     string
	configFile   string
	onRotateKey  func(newKey string) error
	mux          *http.ServeMux
}

func NewServer(backend Backend, apiKey string) *Server {
	return NewServerWithSession(backend, apiKey, "")
}

func NewServerWithSession(backend Backend, apiKey, sessionToken string) *Server {
	s := &Server{
		backend:      backend,
		apiKey:       strings.TrimSpace(apiKey),
		sessionToken: strings.TrimSpace(sessionToken),
		listenAddr:   protocol.DefaultListenAddr,
		boundURL:     "http://" + protocol.DefaultListenAddr,
		mux:          http.NewServeMux(),
	}
	s.routes()
	return s
}

func (s *Server) ConfigureAccess(listenAddr, configFile string, onRotate func(newKey string) error) {
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	if strings.TrimSpace(listenAddr) != "" {
		s.listenAddr = strings.TrimSpace(listenAddr)
		if s.boundURL == "" || s.boundURL == "http://"+protocol.DefaultListenAddr {
			s.boundURL = "http://" + s.listenAddr
		}
	}
	s.configFile = strings.TrimSpace(configFile)
	s.onRotateKey = onRotate
}

func (s *Server) SetBoundURL(u string) {
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	if trimmed := strings.TrimRight(strings.TrimSpace(u), "/"); trimmed != "" {
		s.boundURL = trimmed
	}
}

func (s *Server) ServerAccess() ServerAccessInfo {
	s.keyMu.RLock()
	defer s.keyMu.RUnlock()
	return ServerAccessInfo{
		ServerURL:  s.boundURL,
		ListenAddr: s.listenAddr,
		APIKey:     s.apiKey,
		APIKeySet:  s.apiKey != "",
		ConfigFile: s.configFile,
	}
}

func (s *Server) RotateAPIKey() (ServerAccessInfo, error) {
	newKey := config.GenerateAPIKey()
	s.keyMu.Lock()
	rotateFn := s.onRotateKey
	s.keyMu.Unlock()
	if rotateFn != nil {
		if err := rotateFn(newKey); err != nil {
			return ServerAccessInfo{}, err
		}
	}
	s.keyMu.Lock()
	s.apiKey = newKey
	info := ServerAccessInfo{
		ServerURL:  s.boundURL,
		ListenAddr: s.listenAddr,
		APIKey:     s.apiKey,
		APIKeySet:  s.apiKey != "",
		ConfigFile: s.configFile,
	}
	s.keyMu.Unlock()
	return info, nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	origin := r.Header.Get("Origin")
	if isLoopbackOrigin(origin) {
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-API-Key, Authorization")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}
	s.mux.ServeHTTP(w, r)
}

func isLoopbackOrigin(origin string) bool {
	if origin == "" {
		return false
	}
	return strings.HasPrefix(origin, "http://127.0.0.1:") ||
		strings.HasPrefix(origin, "http://localhost:") ||
		strings.HasPrefix(origin, "http://tauri.localhost") ||
		strings.HasPrefix(origin, "https://tauri.localhost") ||
		origin == "tauri://localhost"
}

func (s *Server) routes() {
	s.mux.HandleFunc("/api/health", s.handleHealth)
	s.mux.HandleFunc("/ws", s.handleWS)
	s.mux.HandleFunc("/api/plugins", s.withAuth(s.handlePlugins))
	s.mux.HandleFunc("/api/plugins/", s.withAuth(s.handlePluginRoutes))
	s.mux.HandleFunc("/plugins/", s.handlePluginUI)
	s.mux.HandleFunc("/api/instances", s.withAuth(s.handleInstances))
	s.mux.HandleFunc("/api/logs", s.withAuth(s.handleLogs))
	s.mux.HandleFunc("/api/start", s.withAuth(s.handleStart))
	s.mux.HandleFunc("/api/stop", s.withAuth(s.handleStop))
	s.mux.HandleFunc("/api/action/", s.withAuth(s.handleAction))
	s.mux.HandleFunc("/api/outputs/", s.withAuth(s.handleOutputDownload))
	s.mux.HandleFunc("/api/store/catalog", s.withAuth(s.handleStoreCatalog))
	s.mux.HandleFunc("/api/store/install", s.withAuth(s.handleStoreInstall))
	s.mux.HandleFunc("/api/server/access", s.withAuth(s.handleServerAccess))
	s.mux.HandleFunc("/api/server/access/rotate", s.withAuth(s.handleServerAccessRotate))
	s.mux.HandleFunc("/api/guide", s.withAuth(s.handleGuideIndex))
	s.mux.HandleFunc("/api/guide/", s.withAuth(s.handleGuideArticle))
}

func (s *Server) isAuthorized(r *http.Request) bool {
	s.keyMu.RLock()
	apiKey := s.apiKey
	sessionToken := s.sessionToken
	s.keyMu.RUnlock()

	if apiKey == "" && sessionToken == "" {
		return true
	}
	candidates := []string{
		strings.TrimSpace(r.Header.Get(protocol.HeaderAPIKey)),
		strings.TrimSpace(r.URL.Query().Get("token")),
	}
	if auth := strings.TrimSpace(r.Header.Get("Authorization")); strings.HasPrefix(strings.ToLower(auth), "bearer ") {
		candidates = append(candidates, strings.TrimSpace(auth[7:]))
	}
	for _, got := range candidates {
		if got == "" {
			continue
		}
		if apiKey != "" && subtle.ConstantTimeCompare([]byte(got), []byte(apiKey)) == 1 {
			return true
		}
		if sessionToken != "" && subtle.ConstantTimeCompare([]byte(got), []byte(sessionToken)) == 1 {
			return true
		}
	}
	return false
}

func (s *Server) withAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.isAuthorized(r) {
			writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "missing or invalid API key or session token")
			return
		}
		next(w, r)
	}
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":         "ok",
		"server_version": protocol.ServerVersion,
	})
}

func (s *Server) handlePlugins(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "use GET")
		return
	}
	writeJSON(w, http.StatusOK, s.backend.Plugins())
}

// handlePluginRoutes handles both:
//   - POST /api/plugins/<id>/actions/<action> -> Invoke(action)
//   - ANY  /api/plugins/<id>/<subpath>        -> plugin's private HTTPRouteProvider
func (s *Server) handlePluginRoutes(w http.ResponseWriter, r *http.Request) {
	trimmed := strings.TrimPrefix(r.URL.Path, "/api/plugins/")
	parts := strings.SplitN(trimmed, "/", 2)
	if len(parts) < 1 || parts[0] == "" {
		writeError(w, http.StatusBadRequest, "INVALID_PLUGIN_ROUTE", "expected /api/plugins/<id>/<route>")
		return
	}
	id := parts[0]
	subPath := "/"
	if len(parts) == 2 {
		subPath = "/" + parts[1]
	}

	if strings.HasPrefix(subPath, "/actions/") {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "use POST")
			return
		}
		action := strings.TrimSpace(strings.TrimPrefix(subPath, "/actions/"))
		if action == "" || strings.Contains(action, "/") {
			writeError(w, http.StatusBadRequest, "INVALID_ACTION", "expected /api/plugins/<id>/actions/<action>")
			return
		}
		var req protocol.ActionRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		req.PluginID = id
		resp, err := s.backend.Invoke(s.detachedContext(), action, req)
		if err != nil {
			writeError(w, http.StatusBadGateway, "ACTION_FAILED", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, resp)
		return
	}

	h := s.backend.PluginHTTPHandler(id)
	if h == nil {
		writeError(w, http.StatusNotFound, "PLUGIN_API_NOT_FOUND", "plugin has no registered HTTP handler")
		return
	}
	proxyCtx := r.Context()
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		proxyCtx = context.WithoutCancel(proxyCtx)
	}
	r2 := r.Clone(proxyCtx)
	r2.URL.Path = subPath
	h.ServeHTTP(w, r2)
}

// handlePluginUI serves a plugin's self-provided static frontend at /plugins/<id>/ui/<asset>.
func (s *Server) handlePluginUI(w http.ResponseWriter, r *http.Request) {
	trimmed := strings.TrimPrefix(r.URL.Path, "/plugins/")
	parts := strings.SplitN(trimmed, "/", 3)
	if len(parts) < 2 || parts[0] == "" || parts[1] != "ui" {
		http.NotFound(w, r)
		return
	}
	id := parts[0]
	if uhb, ok := s.backend.(UIHandlerBackend); ok {
		if h := uhb.PluginUIHandler(id); h != nil {
			sub := "/"
			if len(parts) == 3 {
				sub = "/" + parts[2]
			}
			r2 := r.Clone(r.Context())
			r2.URL.Path = sub
			h.ServeHTTP(w, r2)
			return
		}
	}
	uiFS, entry, ok := s.backend.PluginUIAssets(id)
	if !ok || uiFS == nil {
		http.NotFound(w, r)
		return
	}
	rel := ""
	if len(parts) == 3 {
		rel = strings.TrimPrefix(path.Clean("/"+parts[2]), "/")
	}
	if rel == "" || rel == "." {
		rel = entry
		if rel == "" {
			rel = "index.html"
		}
	}
	if strings.Contains(rel, "..") {
		http.Error(w, "invalid path", http.StatusBadRequest)
		return
	}
	data, err := fs.ReadFile(uiFS, rel)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	switch strings.ToLower(filepath.Ext(rel)) {
	case ".html":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
	case ".js", ".mjs":
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	case ".css":
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	case ".svg":
		w.Header().Set("Content-Type", "image/svg+xml")
	case ".json":
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) handleInstances(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "use GET")
		return
	}
	writeJSON(w, http.StatusOK, s.backend.Instances())
}

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "use GET")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"logs": s.backend.RecentLogs()})
}

func (s *Server) detachedContext() context.Context {
	return context.Background()
}

func (s *Server) handleStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "use POST")
		return
	}
	var req protocol.StartRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	inst, err := s.backend.Start(s.detachedContext(), req)
	if err != nil {
		writeError(w, http.StatusBadGateway, "START_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, inst)
}

func (s *Server) handleStop(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "use POST")
		return
	}
	var req protocol.StopRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	if err := s.backend.Stop(s.detachedContext(), req); err != nil {
		writeError(w, http.StatusBadGateway, "STOP_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.backend.Instances())
}

func (s *Server) handleAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "use POST")
		return
	}
	action := strings.TrimSpace(strings.TrimPrefix(r.URL.Path, "/api/action/"))
	if action == "" || strings.Contains(action, "/") {
		writeError(w, http.StatusBadRequest, "INVALID_ACTION", "provide /api/action/<name>")
		return
	}
	var req protocol.ActionRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	resp, err := s.backend.Invoke(s.detachedContext(), action, req)
	if err != nil {
		writeError(w, http.StatusBadGateway, "ACTION_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleOutputDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "use GET")
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/api/outputs/")
	if name == "" || strings.Contains(name, "/") || strings.Contains(name, "\\") || strings.Contains(name, "..") {
		writeError(w, http.StatusBadRequest, "INVALID_FILENAME", "filename must be a flat basename")
		return
	}
	fullPath := filepath.Join(s.backend.OutputDir(), filepath.Base(name))
	if _, err := os.Stat(fullPath); err != nil {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "output file not found")
		return
	}
	http.ServeFile(w, r, fullPath)
}

func (s *Server) handleStoreCatalog(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "use GET")
		return
	}
	sb, ok := s.backend.(StoreBackend)
	if !ok {
		writeError(w, http.StatusNotImplemented, "STORE_UNAVAILABLE", "plugin store not supported")
		return
	}
	cat, err := sb.StoreCatalog(r.Context(), r.URL.Query().Get("index_url"))
	if err != nil {
		writeError(w, http.StatusBadGateway, "STORE_CATALOG_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cat)
}

func (s *Server) handleStoreInstall(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "use POST")
		return
	}
	sb, ok := s.backend.(StoreBackend)
	if !ok {
		writeError(w, http.StatusNotImplemented, "STORE_UNAVAILABLE", "plugin store not supported")
		return
	}
	var body struct {
		ID       string `json:"id"`
		IndexURL string `json:"index_url,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	plugins, err := sb.InstallPlugin(s.detachedContext(), body.ID, body.IndexURL)
	if err != nil {
		writeError(w, http.StatusBadGateway, "STORE_INSTALL_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, plugins)
}

func (s *Server) handleServerAccess(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "use GET")
		return
	}
	writeJSON(w, http.StatusOK, s.ServerAccess())
}

func (s *Server) handleServerAccessRotate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "use POST")
		return
	}
	info, err := s.RotateAPIKey()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "ROTATE_KEY_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, info)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, protocol.ErrorResponse{Code: code, Message: msg})
}
