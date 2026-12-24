package base

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"devtools/eucli-testdata/engine"
)

func TestBaseTopicDeterministicSchema(t *testing.T) {
	runOnce := func(dir string) ([]byte, []byte, engine.SharedState) {
		state := &engine.SharedState{Counts: map[string]int{}}
		sc := &engine.SeedContext{
			OutDir:        dir,
			ServerVersion: "0.5.2",
			ListenAddr:    "127.0.0.1:19189",
			Seed:          20261211,
			RNG:           engine.NewTopicRNG(20261211, engine.BaseTopicName),
			State:         state,
		}
		rep, err := (baseTopic{}).Seed(context.Background(), sc)
		if err != nil {
			t.Fatalf("baseTopic.Seed failed: %v", err)
		}
		if rep.Topic != engine.BaseTopicName {
			t.Fatalf("unexpected topic name: %q", rep.Topic)
		}
		srvRaw, err := os.ReadFile(filepath.Join(dir, "server-config.json"))
		if err != nil {
			t.Fatalf("read server-config.json: %v", err)
		}
		cliRaw, err := os.ReadFile(filepath.Join(dir, "cli-config.json"))
		if err != nil {
			t.Fatalf("read cli-config.json: %v", err)
		}
		return srvRaw, cliRaw, *state
	}

	d1 := t.TempDir()
	d2 := t.TempDir()
	s1, c1, st1 := runOnce(d1)
	s2, c2, _ := runOnce(d2)

	if string(s1) != string(s2) {
		t.Fatalf("server-config.json not byte-identical across runs")
	}
	if string(c1) != string(c2) {
		t.Fatalf("cli-config.json not byte-identical across runs")
	}

	var srv engine.ServerConfigDoc
	if err := json.Unmarshal(s1, &srv); err != nil {
		t.Fatalf("unmarshal server-config.json: %v", err)
	}
	if srv.ListenAddr != "127.0.0.1:19189" || !strings.HasPrefix(srv.APIKey, "cp_") {
		t.Fatalf("unexpected server config: %+v", srv)
	}
	if st1.CLIConfig.ServerURL != "http://127.0.0.1:19189" || st1.CLIConfig.APIKey != srv.APIKey {
		t.Fatalf("CLI config out of sync with server config: %+v", st1.CLIConfig)
	}
	for _, sub := range []string{"installed-plugins", "plugins", "outputs", filepath.Join("outputs", "rescued"), "logs", "workflows"} {
		if info, err := os.Stat(filepath.Join(d1, sub)); err != nil || !info.IsDir() {
			t.Fatalf("expected subdir %q to exist", sub)
		}
	}
}
