package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"devtools/eucli-testdata/engine"
)

func TestCLIListSeedDeterminismAndClean(t *testing.T) {
	// 1. list --json exposes both built-in presets and topics.
	var out, errBuf bytes.Buffer
	if code := run([]string{"list", "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("list --json failed: code=%d stderr=%s", code, errBuf.String())
	}
	var listed listResult
	if err := json.Unmarshal(out.Bytes(), &listed); err != nil {
		t.Fatalf("parse list JSON: %v", err)
	}
	if !listed.OK || len(listed.Presets) < 2 || len(listed.Topics) < 3 {
		t.Fatalf("unexpected list result: %+v", listed)
	}

	// 2. seed baseline-ready deterministically into two isolated temp dirs.
	dirA := filepath.Join(t.TempDir(), "alpha")
	dirB := filepath.Join(t.TempDir(), "beta")
	seedOnce := func(dir, preset string) engine.SeedResult {
		out.Reset()
		errBuf.Reset()
		code := run([]string{
			"seed",
			"--dir", dir,
			"--preset", preset,
			"--seed", "20261211",
			"--listen", "127.0.0.1:18189",
			"--json",
		}, &out, &errBuf)
		if code != 0 {
			t.Fatalf("seed %s failed: code=%d stdout=%s stderr=%s", preset, code, out.String(), errBuf.String())
		}
		var res engine.SeedResult
		if err := json.Unmarshal(out.Bytes(), &res); err != nil {
			t.Fatalf("parse seed JSON: %v", err)
		}
		return res
	}

	resA := seedOnce(dirA, "baseline-ready")
	resB := seedOnce(dirB, "baseline-ready")
	if !resA.OK || resA.APIKey != resB.APIKey || !strings.HasPrefix(resA.APIKey, "cp_") {
		t.Fatalf("baseline-ready not deterministic: A=%+v B=%+v", resA, resB)
	}

	// 3. seed multi-plugin-catalog produces offline catalog, workflows, and outputs.
	dirC := filepath.Join(t.TempDir(), "catalog")
	resC := seedOnce(dirC, "multi-plugin-catalog")
	if resC.CatalogPath == "" || len(resC.OutputFiles) != 2 || len(resC.WorkflowFiles) != 2 {
		t.Fatalf("unexpected multi-plugin-catalog result: %+v", resC)
	}

	// 4. clean removes managed directories.
	for _, dir := range []string{dirA, dirB, dirC} {
		out.Reset()
		errBuf.Reset()
		if code := run([]string{"clean", "--dir", dir, "--json"}, &out, &errBuf); code != 0 {
			t.Fatalf("clean %s failed: code=%d stdout=%s stderr=%s", dir, code, out.String(), errBuf.String())
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatalf("expected cleaned dir %s to be deleted", dir)
		}
	}
}

func TestCLICleanAndSeedRefuseUnsafeDirectories(t *testing.T) {
	// Refuses repo directory.
	repoRoot, err := engine.FindRepoRoot(".")
	if err != nil {
		t.Fatalf("FindRepoRoot failed: %v", err)
	}
	var out, errBuf bytes.Buffer
	if code := run([]string{"seed", "--dir", filepath.Join(repoRoot, "tmp-forbidden"), "--json"}, &out, &errBuf); code == 0 {
		t.Fatalf("expected seed inside repo to fail")
	}
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"clean", "--dir", repoRoot, "--json"}, &out, &errBuf); code == 0 {
		t.Fatalf("expected clean on repo root to fail")
	}

	// Refuses unmanaged external directory.
	unmanaged := filepath.Join(t.TempDir(), "unmanaged")
	if err := os.MkdirAll(unmanaged, 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(unmanaged, "keep.txt")
	if err := os.WriteFile(marker, []byte("precious"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"clean", "--dir", unmanaged, "--json"}, &out, &errBuf); code == 0 {
		t.Fatalf("expected clean on unmanaged dir to fail")
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("unmanaged file must not be touched: %v", err)
	}

	// Missing --dir returns usage exit code 2.
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"seed"}, &out, &errBuf); code != 2 {
		t.Fatalf("expected exit 2 for missing --dir, got %d", code)
	}
}
