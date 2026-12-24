package main

import (
	"bytes"
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseReadyAddr(t *testing.T) {
	logText := "2026/12/24 10:00:00 boot\n[compute-pilotd] READY listen=127.0.0.1:45123\n"
	addr, ok := parseReadyAddr(logText)
	if !ok || addr != "127.0.0.1:45123" {
		t.Fatalf("unexpected parseReadyAddr result: ok=%v addr=%q", ok, addr)
	}
	if _, ok := parseReadyAddr("booting..."); ok {
		t.Fatalf("expected non-ready log to return ok=false")
	}
}

func TestBuildIsolatedEnvStripsHostVarsAndSetsSentinelHome(t *testing.T) {
	sentinel := filepath.Join(t.TempDir(), "sentinel-home")
	base := []string{
		"PATH=/usr/bin",
		"HOME=/real/home",
		"USERPROFILE=C:\\Users\\real",
		"COMPUTE_PILOT_DATA_DIR=/leak/data",
		"COMPUTE_PILOT_CONFIG=/leak/server.json",
		"FW_APP_SESSION_TOKEN=leak-token",
	}
	env := buildIsolatedEnv(base, sentinel, []string{"EXTRA_FLAG=1"})

	got := make(map[string]string, len(env))
	for _, kv := range env {
		k, v, ok := strings.Cut(kv, "=")
		if ok {
			got[strings.ToUpper(k)] = v
		}
	}
	for _, stripped := range []string{"COMPUTE_PILOT_DATA_DIR", "COMPUTE_PILOT_CONFIG", "FW_APP_SESSION_TOKEN"} {
		if _, exists := got[stripped]; exists {
			t.Fatalf("expected %s to be stripped from isolated env", stripped)
		}
	}
	for _, homeKey := range sentinelHomeEnvKeys {
		if got[strings.ToUpper(homeKey)] != sentinel {
			t.Fatalf("expected %s=%q, got %q", homeKey, sentinel, got[strings.ToUpper(homeKey)])
		}
	}
	if got["EXTRA_FLAG"] != "1" {
		t.Fatalf("expected EXTRA_FLAG=1, got %q", got["EXTRA_FLAG"])
	}
}

func TestEnsureDirEmptyDetectsPollution(t *testing.T) {
	dir := t.TempDir()
	if err := ensureDirEmpty(dir); err != nil {
		t.Fatalf("expected empty dir to pass: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "leak.txt"), []byte("oops"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ensureDirEmpty(dir); err == nil {
		t.Fatalf("expected non-empty sentinel dir to fail")
	}
}

func TestReserveDistinctPortsAndWaitPortReleased(t *testing.T) {
	ports, err := reserveDistinctPorts(2)
	if err != nil {
		t.Fatalf("reserveDistinctPorts failed: %v", err)
	}
	if len(ports) != 2 || ports[0] == ports[1] || ports[0] <= 0 || ports[1] <= 0 {
		t.Fatalf("unexpected ports: %v", ports)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	go func() {
		time.Sleep(80 * time.Millisecond)
		_ = ln.Close()
	}()
	if err := waitPortReleased(context.Background(), addr, 2*time.Second); err != nil {
		t.Fatalf("waitPortReleased failed: %v", err)
	}
}

func TestRunCLIValidatesArguments(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := runCLI(context.Background(), []string{"-h"}, &out, &errBuf); code != 0 {
		t.Fatalf("expected help exit 0, got %d", code)
	}
	errBuf.Reset()
	if code := runCLI(context.Background(), []string{"-root", t.TempDir()}, &out, &errBuf); code != 2 {
		t.Fatalf("expected invalid repo root exit 2, got %d stderr=%s", code, errBuf.String())
	}
	errBuf.Reset()
	if code := runCLI(context.Background(), []string{"extra-pos"}, &out, &errBuf); code != 2 {
		t.Fatalf("expected positional arg exit 2, got %d", code)
	}
}
