package store

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"compute-pilot/internal/plugin"
)

func buildTestPluginZip(t *testing.T, zipPath string) (int64, string) {
	t.Helper()
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatalf("create zip: %v", err)
	}
	zw := zip.NewWriter(f)
	w1, _ := zw.Create("plugin.json")
	_, _ = w1.Write([]byte(`{"id":"demo-scene","name":"Demo Scene","version":"0.4.0","protocol_version":1,"executable":"demo.exe"}`))
	w2, _ := zw.Create("demo.exe")
	_, _ = w2.Write([]byte("FAKE_PLUGIN_BINARY"))
	_ = zw.Close()
	_ = f.Close()

	raw, err := os.ReadFile(zipPath)
	if err != nil {
		t.Fatalf("read zip: %v", err)
	}
	sum := sha256.Sum256(raw)
	return int64(len(raw)), hex.EncodeToString(sum[:])
}

func TestValidateDownloadOriginRejectsThirdPartyHijack(t *testing.T) {
	if err := ValidateDownloadOrigin(
		"https://raw.githubusercontent.com/eucli-projects/compute-pilot-plugins/main/catalog.json",
		"https://github.com/eucli-projects/compute-pilot-plugins/releases/download/comfyui-colab-v0.4.0/pkg.zip",
	); err != nil {
		t.Fatalf("expected valid same-owner GitHub URL, got: %v", err)
	}
	if err := ValidateDownloadOrigin(
		"https://raw.githubusercontent.com/eucli-projects/compute-pilot-plugins/main/catalog.json",
		"https://evil.example.com/pkg.zip",
	); err == nil {
		t.Fatalf("expected third-party download host to be rejected")
	}
	if err := ValidateDownloadOrigin(
		"https://raw.githubusercontent.com/eucli-projects/compute-pilot-plugins/main/catalog.json",
		"https://github.com/attacker/repo/releases/download/v1/pkg.zip",
	); err == nil {
		t.Fatalf("expected mismatched GitHub owner to be rejected")
	}
}

func TestStoreFetchInstallAndIntegrityChecks(t *testing.T) {
	tmp := t.TempDir()
	zipPath := filepath.Join(tmp, "demo-scene-v0.4.0.zip")
	sizeBytes, hashHex := buildTestPluginZip(t, zipPath)

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/catalog.json":
			doc := CatalogDocument{
				GeneratedAt: "2026-12-14T10:00:00Z",
				Plugins: []CatalogEntry{
					{
						ID:      "demo-scene",
						Name:    "Demo Scene",
						Version: "0.4.0",
						Platforms: map[string]PlatformArtifact{
							plugin.CurrentPlatformKey(): {
								FileName:  "demo-scene-v0.4.0.zip",
								URL:       srv.URL + "/demo.zip",
								SHA256:    hashHex,
								SizeBytes: sizeBytes,
							},
						},
					},
				},
			}
			_ = json.NewEncoder(w).Encode(doc)
		case "/bad-catalog.json":
			doc := CatalogDocument{
				Plugins: []CatalogEntry{
					{
						ID:      "demo-scene",
						Name:    "Demo Scene",
						Version: "0.4.0",
						Platforms: map[string]PlatformArtifact{
							plugin.CurrentPlatformKey(): {
								URL:       srv.URL + "/demo.zip",
								SHA256:    "0000000000000000000000000000000000000000000000000000000000000000",
								SizeBytes: sizeBytes,
							},
						},
					},
				},
			}
			_ = json.NewEncoder(w).Encode(doc)
		case "/demo.zip":
			http.ServeFile(w, r, zipPath)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	installDir := filepath.Join(tmp, "installed-plugins")

	// Tampered SHA-256 must fail loudly and never install
	badCli := NewClient(srv.URL+"/bad-catalog.json", installDir)
	if _, err := badCli.Install(context.Background(), "demo-scene"); err == nil {
		t.Fatalf("expected SHA-256 mismatch error")
	}

	// Valid static catalog install succeeds and reports installed=true on re-fetch
	cli := NewClient(srv.URL+"/catalog.json", installDir)
	disc, err := cli.Install(context.Background(), "demo-scene")
	if err != nil {
		t.Fatalf("Install failed: %v", err)
	}
	if disc.Manifest.ID != "demo-scene" || disc.Manifest.Version != "0.4.0" {
		t.Fatalf("unexpected installed manifest: %+v", disc.Manifest)
	}
	cat, err := cli.FetchCatalog(context.Background())
	if err != nil || len(cat.Plugins) != 1 || !cat.Plugins[0].Installed || cat.Plugins[0].UpdateAvailable {
		t.Fatalf("unexpected catalog after install: %+v err=%v", cat, err)
	}
}
