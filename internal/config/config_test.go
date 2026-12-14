package config

import (
	"path/filepath"
	"testing"
)

func TestDefaultServerConfigIsValid(t *testing.T) {
	cfg := DefaultServerConfig()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("DefaultServerConfig must be valid: %v", err)
	}
	id, err := cfg.ResolvePluginID("")
	if err != nil || id != "comfyui-colab" {
		t.Fatalf("unexpected default plugin resolution: id=%q err=%v", id, err)
	}
}

func TestServerConfigValidationRejectsBrokenPluginDefinitions(t *testing.T) {
	cfg := DefaultServerConfig()
	cfg.DefaultPlugin = "missing"
	if err := cfg.Validate(); err == nil {
		t.Fatalf("expected error for unknown default_plugin")
	}

	cfg2 := ServerConfig{ListenAddr: "127.0.0.1:8189"}
	if err := cfg2.Validate(); err == nil {
		t.Fatalf("expected error for empty plugins map")
	}

	cfg3 := ServerConfig{
		ListenAddr:    "127.0.0.1:8189",
		DefaultPlugin: "demo",
		Plugins:       map[string]PluginEntryConfig{"demo": {Type: ""}},
	}
	if err := cfg3.Validate(); err == nil {
		t.Fatalf("expected error for missing plugin type")
	}
}

func TestServerAndCLIConfigRoundTrip(t *testing.T) {
	dir := t.TempDir()
	srvPath := filepath.Join(dir, "server-config.json")
	cfg := DefaultServerConfig()
	cfg.APIKey = "test-secret"
	if err := SaveServerConfig(srvPath, cfg); err != nil {
		t.Fatalf("save server config failed: %v", err)
	}
	loaded, err := LoadServerConfig(srvPath)
	if err != nil {
		t.Fatalf("load server config failed: %v", err)
	}
	if loaded.APIKey != "test-secret" || loaded.DefaultPlugin != "comfyui-colab" {
		t.Fatalf("unexpected loaded server config: %+v", loaded)
	}

	cliPath := filepath.Join(dir, "cli-config.json")
	if err := SaveCLIConfig(cliPath, CLIConfig{ServerURL: "http://127.0.0.1:9999", APIKey: "k"}); err != nil {
		t.Fatalf("save cli config failed: %v", err)
	}
	loadedCLI, err := LoadCLIConfig(cliPath)
	if err != nil {
		t.Fatalf("load cli config failed: %v", err)
	}
	if loadedCLI.ServerURL != "http://127.0.0.1:9999" || loadedCLI.APIKey != "k" {
		t.Fatalf("unexpected loaded cli config: %+v", loadedCLI)
	}
}
