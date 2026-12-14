package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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

	out.Reset()
	if code := run([]string{"guide", "plugins"}, strings.NewReader(""), &out, &errBuf); code != protocol.ExitOK {
		t.Fatalf("guide failed: %d", code)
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
