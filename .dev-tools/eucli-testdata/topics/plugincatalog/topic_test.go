package plugincatalog

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"devtools/eucli-testdata/engine"
)

func TestPluginCatalogDeterministicOfflineIndex(t *testing.T) {
	seedDir := func(dir string) ([]byte, engine.ServerConfigDoc) {
		state := &engine.SharedState{
			ServerConfig: engine.ServerConfigDoc{
				ListenAddr: engine.DefaultListenAddr,
				APIKey:     engine.DeterministicAPIKey(engine.NewTopicRNG(20261211, engine.BaseTopicName)),
				Plugins:    map[string]engine.PluginEntryDoc{},
			},
			ServerConfigPath: filepath.Join(dir, "server-config.json"),
			Counts:           map[string]int{},
		}
		sc := &engine.SeedContext{
			OutDir:        dir,
			ServerVersion: "0.5.2",
			ListenAddr:    engine.DefaultListenAddr,
			Seed:          20261211,
			RNG:           engine.NewTopicRNG(20261211, TopicName),
			State:         state,
		}
		if _, err := (catalogTopic{}).Seed(context.Background(), sc); err != nil {
			t.Fatalf("catalogTopic.Seed failed: %v", err)
		}
		rawCat, err := os.ReadFile(filepath.Join(dir, "store", "catalog.json"))
		if err != nil {
			t.Fatalf("read store/catalog.json: %v", err)
		}
		rawCfg, err := os.ReadFile(state.ServerConfigPath)
		if err != nil {
			t.Fatalf("read server-config.json: %v", err)
		}
		var cfg engine.ServerConfigDoc
		if err := json.Unmarshal(rawCfg, &cfg); err != nil {
			t.Fatalf("unmarshal server-config.json: %v", err)
		}
		return rawCat, cfg
	}

	cat1, cfg1 := seedDir(t.TempDir())
	cat2, _ := seedDir(t.TempDir())
	if string(cat1) != string(cat2) {
		t.Fatalf("store/catalog.json is not byte-identical across runs")
	}

	var doc catalogDoc
	if err := json.Unmarshal(cat1, &doc); err != nil {
		t.Fatalf("unmarshal catalog.json: %v", err)
	}
	if len(doc.Plugins) != 3 {
		t.Fatalf("expected 3 catalog plugins, got %d", len(doc.Plugins))
	}
	for _, p := range doc.Plugins {
		for _, plat := range []string{"windows-x86_64", "linux-x86_64", "linux-aarch64"} {
			art, ok := p.Platforms[plat]
			if !ok || len(art.SHA256) != 64 || art.SizeBytes <= 0 || art.URL == "" {
				t.Fatalf("plugin %q missing valid platform artifact %q: %+v", p.ID, plat, art)
			}
		}
	}
	if !strings.HasPrefix(cfg1.PluginIndexURL, "file:///") || !strings.HasSuffix(cfg1.PluginIndexURL, "/store/catalog.json") {
		t.Fatalf("expected offline file:// plugin_index_url, got %q", cfg1.PluginIndexURL)
	}
}
