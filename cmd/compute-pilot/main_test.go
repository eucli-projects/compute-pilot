package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"compute-pilot/internal/protocol"
)

func TestCLIHelpVersionAndGuide(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := run([]string{"--help"}, strings.NewReader(""), &out, &errBuf); code != protocol.ExitOK {
		t.Fatalf("expected exit 0, got %d", code)
	}
	if !strings.Contains(out.String(), "compute-pilot") {
		t.Fatalf("missing help text")
	}

	out.Reset()
	if code := run([]string{"--json", "version"}, strings.NewReader(""), &out, &errBuf); code != protocol.ExitOK {
		t.Fatalf("version failed: %d", code)
	}
	if !strings.Contains(out.String(), protocol.ServerVersion) {
		t.Fatalf("unexpected version output: %s", out.String())
	}

	for _, args := range [][]string{{"--version"}, {"-V"}} {
		out.Reset()
		errBuf.Reset()
		if code := run(args, strings.NewReader(""), &out, &errBuf); code != protocol.ExitOK {
			t.Fatalf("%v failed: %d %s", args, code, errBuf.String())
		}
		if got := strings.TrimSpace(out.String()); got != "compute-pilot "+protocol.ServerVersion {
			t.Fatalf("%v unexpected output: %q", args, got)
		}
	}

	rawRel, err := os.ReadFile("release.json")
	if err != nil {
		t.Fatalf("read release.json: %v", err)
	}
	var rel struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(rawRel, &rel); err != nil {
		t.Fatalf("parse release.json: %v", err)
	}
	if rel.Version != protocol.ServerVersion {
		t.Fatalf("release.json version %q != protocol.ServerVersion %q", rel.Version, protocol.ServerVersion)
	}
}

func TestCLIGuideFetchesLiveFromServerAndHandlesOfflineGracefully(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/guide":
			_ = json.NewEncoder(w).Encode(protocol.GuideIndexResponse{
				ServerVersion: protocol.ServerVersion,
				Topics: []protocol.GuideTopicSummary{
					{ID: "overview", Title: "Core Overview", Source: "server"},
					{ID: "demo/overview", Title: "Demo Plugin", Source: "demo"},
				},
				Markdown: "# Live Guide Index\n- `overview`\n- `demo/overview`",
			})
		case "/api/guide/demo/overview":
			_ = json.NewEncoder(w).Encode(protocol.GuideArticleResponse{
				GuideTopicSummary: protocol.GuideTopicSummary{ID: "demo/overview", Title: "Demo Plugin", Source: "demo"},
				Content:           "# Demo Live Content\nDynamic from plugin!",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(protocol.ErrorResponse{Code: "GUIDE_NOT_FOUND", Message: "unknown topic"})
		}
	}))
	defer ts.Close()

	tmp := t.TempDir()
	var out, errBuf bytes.Buffer
	if code := run([]string{"--data-dir", tmp, "--server", ts.URL, "guide"}, strings.NewReader(""), &out, &errBuf); code != protocol.ExitOK {
		t.Fatalf("guide list failed: %d %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "Live Guide Index") || !strings.Contains(out.String(), "demo/overview") {
		t.Fatalf("unexpected guide list output: %s", out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"--data-dir", tmp, "--server", ts.URL, "guide", "demo/overview"}, strings.NewReader(""), &out, &errBuf); code != protocol.ExitOK {
		t.Fatalf("guide article failed: %d %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "Dynamic from plugin!") {
		t.Fatalf("unexpected guide article output: %s", out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"--json", "--data-dir", tmp, "--server", ts.URL, "guide", "demo/overview"}, strings.NewReader(""), &out, &errBuf); code != protocol.ExitOK {
		t.Fatalf("guide --json failed: %d %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), `"source": "demo"`) {
		t.Fatalf("unexpected guide --json output: %s", out.String())
	}

	// Offline daemon returns ExitUnavailable with actionable hint
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"--data-dir", tmp, "--server", "http://127.0.0.1:1", "guide"}, strings.NewReader(""), &out, &errBuf); code != protocol.ExitUnavailable {
		t.Fatalf("expected ExitUnavailable when server offline, got %d stderr=%s", code, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "compute-pilotd") {
		t.Fatalf("expected helpful offline hint in stderr: %s", errBuf.String())
	}
}

func TestCLIPluginsInstancesAndStartAgainstMockHost(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/plugins":
			_ = json.NewEncoder(w).Encode(protocol.PluginsResponse{
				DefaultPlugin: "comfyui-colab",
				Plugins: []protocol.PluginSummary{
					{ID: "comfyui-colab", Name: "ComfyUI x Colab", Type: "comfyui-colab", Version: "0.4.0", HasUI: true},
				},
			})
		case "/api/instances":
			_ = json.NewEncoder(w).Encode(protocol.InstancesResponse{
				ServerVersion: protocol.ServerVersion,
				ActiveCount:   1,
				Instances: []protocol.InstanceSummary{
					{ID: "primary", PluginID: "comfyui-colab", State: protocol.StateReady, AccessURL: "http://127.0.0.1:8188"},
				},
			})
		case "/api/start":
			_ = json.NewEncoder(w).Encode(protocol.InstanceSummary{
				ID: "primary", PluginID: "comfyui-colab", State: protocol.StateReady, AccessURL: "http://127.0.0.1:8188",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ts.Close()

	tmp := t.TempDir()
	var out, errBuf bytes.Buffer
	if code := run([]string{"--data-dir", tmp, "--server", ts.URL, "plugins"}, strings.NewReader(""), &out, &errBuf); code != protocol.ExitOK {
		t.Fatalf("plugins cmd failed: %d %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "comfyui-colab") {
		t.Fatalf("expected comfyui-colab in plugins output: %s", out.String())
	}

	out.Reset()
	if code := run([]string{"--data-dir", tmp, "--server", ts.URL, "instances"}, strings.NewReader(""), &out, &errBuf); code != protocol.ExitOK {
		t.Fatalf("instances cmd failed: %d %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "http://127.0.0.1:8188") {
		t.Fatalf("unexpected instances output: %s", out.String())
	}

	out.Reset()
	if code := run([]string{"--data-dir", tmp, "--server", ts.URL, "start", "--gpu", "L4"}, strings.NewReader(""), &out, &errBuf); code != protocol.ExitOK {
		t.Fatalf("start cmd failed: %d %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "Ready:") {
		t.Fatalf("unexpected start output: %s", out.String())
	}
}

func TestCLIPluginAPIGenericForwardingAndStdinBody(t *testing.T) {
	var lastMethod, lastPath, lastQuery, lastKey, lastBody string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/plugins" {
			_ = json.NewEncoder(w).Encode(protocol.PluginsResponse{
				DefaultPlugin: "demo-plugin",
				Plugins:       []protocol.PluginSummary{{ID: "demo-plugin", Name: "Demo"}},
			})
			return
		}
		lastMethod = r.Method
		lastPath = r.URL.Path
		lastQuery = r.URL.RawQuery
		lastKey = r.Header.Get(protocol.HeaderAPIKey)
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(r.Body)
		lastBody = strings.TrimSpace(buf.String())
		_ = json.NewEncoder(w).Encode(map[string]any{
			"forwarded": true,
			"method":    r.Method,
			"path":      r.URL.Path,
			"query":     r.URL.RawQuery,
		})
	}))
	defer ts.Close()

	tmp := t.TempDir()
	var out, errBuf bytes.Buffer

	// 1. Default plugin resolution + GET with query param
	if code := run([]string{"--data-dir", tmp, "--server", ts.URL, "--api-key", "cp_test123", "plugin-api", "/items", "--query", "kind=all"}, strings.NewReader(""), &out, &errBuf); code != protocol.ExitOK {
		t.Fatalf("plugin-api GET failed: %d %s", code, errBuf.String())
	}
	if lastMethod != http.MethodGet || lastPath != "/api/plugins/demo-plugin/items" || lastQuery != "kind=all" || lastKey != "cp_test123" {
		t.Fatalf("unexpected GET forward: method=%s path=%s query=%s key=%s", lastMethod, lastPath, lastQuery, lastKey)
	}

	// 2. Alias 'api' + stdin body auto-defaults method to POST
	out.Reset()
	errBuf.Reset()
	payload := `{"name":"bundle-a","models":["a.safetensors"]}`
	if code := run([]string{"--data-dir", tmp, "--server", ts.URL, "--api-key", "cp_test123", "api", "--plugin", "custom-p", "--body-file", "-", "/bundles"}, strings.NewReader(payload), &out, &errBuf); code != protocol.ExitOK {
		t.Fatalf("api stdin POST failed: %d %s", code, errBuf.String())
	}
	if lastMethod != http.MethodPost || lastPath != "/api/plugins/custom-p/bundles" || lastBody != payload {
		t.Fatalf("unexpected POST forward: method=%s path=%s body=%s", lastMethod, lastPath, lastBody)
	}

	// 3. DELETE with explicit method and query
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"--data-dir", tmp, "--server", ts.URL, "plugin-api", "--plugin", "custom-p", "-X", "DELETE", "--query", "id=42", "/bundles"}, strings.NewReader(""), &out, &errBuf); code != protocol.ExitOK {
		t.Fatalf("plugin-api DELETE failed: %d %s", code, errBuf.String())
	}
	if lastMethod != http.MethodDelete || lastPath != "/api/plugins/custom-p/bundles" || lastQuery != "id=42" {
		t.Fatalf("unexpected DELETE forward: method=%s path=%s query=%s", lastMethod, lastPath, lastQuery)
	}

	// 4. Traversal path must be rejected
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"--data-dir", tmp, "--server", ts.URL, "plugin-api", "/../secret"}, strings.NewReader(""), &out, &errBuf); code != protocol.ExitUsage {
		t.Fatalf("expected ExitUsage for traversal path, got %d", code)
	}
}
