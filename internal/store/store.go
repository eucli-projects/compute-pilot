package store

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"compute-pilot/internal/plugin"
)

const (
	DefaultPluginIndexURL      = "https://raw.githubusercontent.com/eucli-projects/compute-pilot-plugins/main/catalog.json"
	storeDialTimeout           = 15 * time.Second
	storeTLSHandshakeTimeout   = 15 * time.Second
	storeResponseHeaderTimeout = 30 * time.Second
	storeCatalogFetchTimeout   = 30 * time.Second
)

type PlatformArtifact struct {
	FileName   string `json:"fileName,omitempty"`
	URL        string `json:"url"`
	SHA256     string `json:"sha256"`
	SizeBytes  int64  `json:"sizeBytes"`
	Executable string `json:"executable,omitempty"`
}

type CatalogEntry struct {
	ID              string                      `json:"id"`
	Name            string                      `json:"name"`
	Description     string                      `json:"description,omitempty"`
	Version         string                      `json:"version"`
	Tag             string                      `json:"tag,omitempty"`
	ProtocolVersion int                         `json:"protocolVersion,omitempty"`
	Tags            []string                    `json:"tags,omitempty"`
	ReleaseURL      string                      `json:"releaseUrl,omitempty"`
	UpdatedAt       string                      `json:"updatedAt,omitempty"`
	Platforms       map[string]PlatformArtifact `json:"platforms"`
}

type CatalogDocument struct {
	GeneratedAt string         `json:"generatedAt,omitempty"`
	Plugins     []CatalogEntry `json:"plugins"`
}

type StorePluginItem struct {
	CatalogEntry
	InstalledVersion string `json:"installed_version,omitempty"`
	Installed        bool   `json:"installed"`
	UpdateAvailable  bool   `json:"update_available"`
	PlatformKey      string `json:"platform_key"`
	PlatformReady    bool   `json:"platform_ready"`
}

type CatalogResponse struct {
	IndexURL    string            `json:"index_url"`
	GeneratedAt string            `json:"generated_at,omitempty"`
	PlatformKey string            `json:"platform_key"`
	Plugins     []StorePluginItem `json:"plugins"`
}

type Client struct {
	indexURL     string
	installedDir string
	httpCli      *http.Client
}

func NewClient(indexURL, installedDir string) *Client {
	u := strings.TrimSpace(indexURL)
	if u == "" {
		u = DefaultPluginIndexURL
	}
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout: storeDialTimeout,
		}).DialContext,
		TLSHandshakeTimeout:   storeTLSHandshakeTimeout,
		ResponseHeaderTimeout: storeResponseHeaderTimeout,
	}
	return &Client{
		indexURL:     u,
		installedDir: installedDir,
		httpCli: &http.Client{
			Timeout:   0,
			Transport: transport,
		},
	}
}

func (c *Client) IndexURL() string { return c.indexURL }

// FetchCatalog reads the static JSON index directly in O(1) (never calls GitHub Release-list API)
// and merges locally installed plugin versions for SemVer update detection.
func (c *Client) FetchCatalog(ctx context.Context) (CatalogResponse, error) {
	raw, err := c.readText(ctx, c.indexURL)
	if err != nil {
		return CatalogResponse{}, fmt.Errorf("fetch plugin catalog: %w", err)
	}
	var doc CatalogDocument
	if err := json.Unmarshal(raw, &doc); err != nil {
		return CatalogResponse{}, fmt.Errorf("parse plugin catalog JSON: %w", err)
	}
	plat := plugin.CurrentPlatformKey()
	installed := plugin.DiscoverExternalPlugins([]string{c.installedDir})

	items := make([]StorePluginItem, 0, len(doc.Plugins))
	for _, entry := range doc.Plugins {
		item := StorePluginItem{
			CatalogEntry: entry,
			PlatformKey:  plat,
		}
		if art, ok := entry.Platforms[plat]; ok && strings.TrimSpace(art.URL) != "" {
			item.PlatformReady = true
		}
		if inst, ok := installed[entry.ID]; ok {
			item.Installed = true
			item.InstalledVersion = inst.Manifest.Version
			item.UpdateAvailable = IsNewerSemVer(inst.Manifest.Version, entry.Version)
		}
		items = append(items, item)
	}
	return CatalogResponse{
		IndexURL:    c.indexURL,
		GeneratedAt: doc.GeneratedAt,
		PlatformKey: plat,
		Plugins:     items,
	}, nil
}

// Install downloads, verifies origin + byte size + SHA-256, extracts safely, and atomically
// installs the plugin into <installedDir>/<id>/.
func (c *Client) Install(ctx context.Context, pluginID string) (plugin.DiscoveredPlugin, error) {
	id := strings.TrimSpace(pluginID)
	if id == "" || strings.ContainsAny(id, `/\..`) {
		return plugin.DiscoveredPlugin{}, fmt.Errorf("invalid plugin id %q", pluginID)
	}
	cat, err := c.FetchCatalog(ctx)
	if err != nil {
		return plugin.DiscoveredPlugin{}, err
	}
	var matched *StorePluginItem
	for i := range cat.Plugins {
		if cat.Plugins[i].ID == id {
			matched = &cat.Plugins[i]
			break
		}
	}
	if matched == nil {
		return plugin.DiscoveredPlugin{}, fmt.Errorf("plugin %q not found in static catalog", id)
	}
	plat := plugin.CurrentPlatformKey()
	art, ok := matched.Platforms[plat]
	if !ok || strings.TrimSpace(art.URL) == "" {
		return plugin.DiscoveredPlugin{}, fmt.Errorf("plugin %q has no artifact for platform %s", id, plat)
	}
	if strings.TrimSpace(art.SHA256) == "" {
		return plugin.DiscoveredPlugin{}, fmt.Errorf("plugin %q catalog entry missing mandatory sha256", id)
	}
	if err := ValidateDownloadOrigin(c.indexURL, art.URL); err != nil {
		return plugin.DiscoveredPlugin{}, err
	}

	if err := os.MkdirAll(c.installedDir, 0o755); err != nil {
		return plugin.DiscoveredPlugin{}, err
	}
	tmpZip, err := os.CreateTemp(c.installedDir, id+"-*.zip.part")
	if err != nil {
		return plugin.DiscoveredPlugin{}, err
	}
	tmpZipPath := tmpZip.Name()
	_ = tmpZip.Close()
	defer func() { _ = os.Remove(tmpZipPath) }()

	nBytes, actualHash, err := c.downloadAndHash(ctx, art.URL, tmpZipPath)
	if err != nil {
		return plugin.DiscoveredPlugin{}, fmt.Errorf("download plugin %q: %w", id, err)
	}
	if art.SizeBytes > 0 && nBytes != art.SizeBytes {
		return plugin.DiscoveredPlugin{}, fmt.Errorf("plugin %q size mismatch: expected %d bytes, got %d", id, art.SizeBytes, nBytes)
	}
	if !strings.EqualFold(actualHash, strings.TrimSpace(art.SHA256)) {
		return plugin.DiscoveredPlugin{}, fmt.Errorf("plugin %q SHA-256 mismatch: expected %s, got %s", id, art.SHA256, actualHash)
	}

	stageDir := filepath.Join(c.installedDir, "."+id+".staging")
	_ = os.RemoveAll(stageDir)
	if err := extractZipSafe(tmpZipPath, stageDir); err != nil {
		_ = os.RemoveAll(stageDir)
		return plugin.DiscoveredPlugin{}, fmt.Errorf("extract plugin %q: %w", id, err)
	}
	if _, err := plugin.LoadExternalPackage(stageDir); err != nil {
		_ = os.RemoveAll(stageDir)
		return plugin.DiscoveredPlugin{}, fmt.Errorf("validate extracted plugin %q: %w", id, err)
	}

	targetDir := filepath.Join(c.installedDir, id)
	backupDir := filepath.Join(c.installedDir, "."+id+".prev")
	_ = os.RemoveAll(backupDir)
	if _, err := os.Stat(targetDir); err == nil {
		if err := os.Rename(targetDir, backupDir); err != nil {
			_ = os.RemoveAll(stageDir)
			return plugin.DiscoveredPlugin{}, fmt.Errorf("backup previous plugin %q: %w", id, err)
		}
	}
	if err := os.Rename(stageDir, targetDir); err != nil {
		if _, bErr := os.Stat(backupDir); bErr == nil {
			_ = os.Rename(backupDir, targetDir)
		}
		_ = os.RemoveAll(stageDir)
		return plugin.DiscoveredPlugin{}, fmt.Errorf("activate installed plugin %q: %w", id, err)
	}
	_ = os.RemoveAll(backupDir)
	return plugin.LoadExternalPackage(targetDir)
}

func (c *Client) readText(ctx context.Context, rawURL string) ([]byte, error) {
	if local, ok := decodeFileURL(rawURL); ok {
		return os.ReadFile(local)
	}
	reqCtx := ctx
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		reqCtx, cancel = context.WithTimeout(ctx, storeCatalogFetchTimeout)
		defer cancel()
	}
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.httpCli.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d from %s", resp.StatusCode, rawURL)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 8<<20))
}

func (c *Client) downloadAndHash(ctx context.Context, rawURL, dest string) (int64, string, error) {
	var r io.ReadCloser
	if local, ok := decodeFileURL(rawURL); ok {
		f, err := os.Open(local)
		if err != nil {
			return 0, "", err
		}
		r = f
	} else {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return 0, "", err
		}
		resp, err := c.httpCli.Do(req)
		if err != nil {
			return 0, "", err
		}
		if resp.StatusCode != http.StatusOK {
			_ = resp.Body.Close()
			return 0, "", fmt.Errorf("HTTP %d from %s", resp.StatusCode, rawURL)
		}
		r = resp.Body
	}
	defer func() { _ = r.Close() }()

	out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return 0, "", err
	}
	defer func() { _ = out.Close() }()

	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, h), r)
	if err != nil {
		return 0, "", err
	}
	return n, hex.EncodeToString(h.Sum(nil)), nil
}

// ValidateDownloadOrigin enforces controlled download origin allowlisting per static-index governance.
func ValidateDownloadOrigin(indexURL, downloadURL string) error {
	iu, err := url.Parse(strings.TrimSpace(indexURL))
	if err != nil {
		return fmt.Errorf("invalid index URL: %w", err)
	}
	du, err := url.Parse(strings.TrimSpace(downloadURL))
	if err != nil {
		return fmt.Errorf("invalid download URL: %w", err)
	}
	if iu.Scheme == "file" {
		if du.Scheme != "file" && du.Scheme != "http" && du.Scheme != "https" {
			return fmt.Errorf("unsupported download scheme %q", du.Scheme)
		}
		return nil
	}
	isLocalHTTP := du.Scheme == "http" && (du.Hostname() == "127.0.0.1" || du.Hostname() == "localhost")
	if du.Scheme != "https" && !isLocalHTTP {
		return fmt.Errorf("download URL must use https: %s", downloadURL)
	}
	// If static index is served from GitHub raw/pages, lock download URL to GitHub release hosts & same owner
	iHost := strings.ToLower(iu.Hostname())
	dHost := strings.ToLower(du.Hostname())
	if iHost == "raw.githubusercontent.com" || iHost == "github.com" {
		allowed := dHost == "github.com" ||
			dHost == "objects.githubusercontent.com" ||
			dHost == "release-assets.githubusercontent.com" ||
			dHost == "raw.githubusercontent.com"
		if !allowed {
			return fmt.Errorf("download host %q rejected by GitHub origin allowlist", dHost)
		}
		iSegs := strings.Split(strings.Trim(iu.Path, "/"), "/")
		dSegs := strings.Split(strings.Trim(du.Path, "/"), "/")
		if dHost == "github.com" && len(iSegs) >= 1 && len(dSegs) >= 1 && !strings.EqualFold(iSegs[0], dSegs[0]) {
			return fmt.Errorf("download owner %q does not match index owner %q", dSegs[0], iSegs[0])
		}
		return nil
	}
	if !strings.EqualFold(iHost, dHost) {
		return fmt.Errorf("download host %q does not match index host %q", dHost, iHost)
	}
	return nil
}

func extractZipSafe(zipPath, destDir string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer func() { _ = zr.Close() }()
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}
	cleanDest := filepath.Clean(destDir)
	for _, f := range zr.File {
		rel := filepath.Clean(f.Name)
		if filepath.IsAbs(rel) || strings.HasPrefix(rel, "..") {
			return fmt.Errorf("zip entry escapes target dir: %s", f.Name)
		}
		target := filepath.Join(cleanDest, rel)
		if !strings.HasPrefix(strings.ToLower(target), strings.ToLower(cleanDest+string(os.PathSeparator))) {
			return fmt.Errorf("zip entry escapes target dir: %s", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		mode := f.Mode()
		if mode == 0 {
			mode = 0o644
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
		if err != nil {
			_ = rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, rc)
		_ = out.Close()
		_ = rc.Close()
		if copyErr != nil {
			return copyErr
		}
	}
	return nil
}

func decodeFileURL(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "file" {
		return "", false
	}
	p := u.Path
	if len(p) >= 3 && p[0] == '/' && p[2] == ':' {
		p = p[1:]
	}
	if u.Host != "" && u.Host != "localhost" {
		p = `\\` + u.Host + p
	}
	return filepath.FromSlash(p), true
}

// IsNewerSemVer compares strict 3-segment SemVer versions (x.y.z).
func IsNewerSemVer(current, latest string) bool {
	parse := func(v string) ([3]int, bool) {
		v = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(v, "v"), "V"))
		if idx := strings.IndexByte(v, '-'); idx >= 0 {
			v = v[:idx]
		}
		parts := strings.Split(v, ".")
		if len(parts) != 3 {
			return [3]int{}, false
		}
		var out [3]int
		for i := 0; i < 3; i++ {
			n, err := strconv.Atoi(parts[i])
			if err != nil || n < 0 {
				return [3]int{}, false
			}
			out[i] = n
		}
		return out, true
	}
	a, okA := parse(current)
	b, okB := parse(latest)
	if !okA || !okB {
		return strings.TrimSpace(current) != strings.TrimSpace(latest)
	}
	for i := 0; i < 3; i++ {
		if b[i] != a[i] {
			return b[i] > a[i]
		}
	}
	return false
}
