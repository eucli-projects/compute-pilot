package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLIListGenerateSeedAndClean(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := run([]string{"list", "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("list failed: %d %s", code, errBuf.String())
	}
	for _, want := range []string{"baseline-ready", "multi-plugin-catalog", "showcase", "plugin-catalog", "sample-outputs"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("expected %q in list output: %s", want, out.String())
		}
	}

	target := filepath.Join(t.TempDir(), "cli-generate-out")
	repo := t.TempDir()
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"generate", "--out", target, "--repo-root", repo, "--preset", "showcase", "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("generate failed: %d %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), `"batchPrefix": "b001"`) {
		t.Fatalf("unexpected generate JSON: %s", out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"clean", "--out", target, "--repo-root", repo}, &out, &errBuf); code != 0 {
		t.Fatalf("clean failed: %d %s", code, errBuf.String())
	}

	// Verify seed + clean workflow used by verify-inst-server (with file:// offline catalog binding).
	seedTarget := filepath.Join(t.TempDir(), "cli-seed-out")
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"seed", "--dir", seedTarget, "--root", repo, "--preset", "multi-plugin-catalog", "--seed", "20261211", "--listen", "127.0.0.1:18189", "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("seed failed: %d %s", code, errBuf.String())
	}
	var seeded seedOutputPayload
	if err := json.Unmarshal(out.Bytes(), &seeded); err != nil {
		t.Fatalf("parse seed output: %v\n%s", err, out.String())
	}
	if !seeded.OK || !strings.HasPrefix(seeded.APIKey, "cp_") || seeded.CatalogPath == "" {
		t.Fatalf("unexpected seed payload: %+v", seeded)
	}
	cfgBytes, err := os.ReadFile(seeded.ServerConfigPath)
	if err != nil {
		t.Fatalf("read server-config.json: %v", err)
	}
	if !strings.Contains(string(cfgBytes), "file://") {
		t.Fatalf("expected seeded server-config.json to bind local file:// catalog: %s", string(cfgBytes))
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"clean", "--dir", seedTarget, "--root", repo, "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("seed clean failed: %d %s", code, errBuf.String())
	}
	if _, statErr := os.Stat(seedTarget); !os.IsNotExist(statErr) {
		t.Fatalf("expected seeded target to be cleaned: %v", statErr)
	}
}
