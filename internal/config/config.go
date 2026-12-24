package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"compute-pilot/internal/protocol"
)

// PluginEntryConfig configures one installed vertical scenario plugin.
// The host never inspects Options; each plugin parses its own private configuration.
type PluginEntryConfig struct {
	Type       string         `json:"type"`
	Executable string         `json:"executable,omitempty"`
	Options    map[string]any `json:"options,omitempty"`
}

// ServerConfig holds purely host-level runtime settings for the compute-pilotd microkernel.
type ServerConfig struct {
	ListenAddr     string                       `json:"listen_addr"`
	APIKey         string                       `json:"api_key"`
	DefaultPlugin  string                       `json:"default_plugin,omitempty"`
	PluginIndexURL string                       `json:"plugin_index_url,omitempty"`
	PluginDirs     []string                     `json:"plugin_dirs,omitempty"`
	OutputDir      string                       `json:"output_dir,omitempty"`
	WorkflowsDir   string                       `json:"workflows_dir,omitempty"`
	Plugins        map[string]PluginEntryConfig `json:"plugins"`
}

// CLIConfig holds connection settings for the independent thin CLI binary.
type CLIConfig struct {
	ServerURL string `json:"server_url"`
	APIKey    string `json:"api_key"`
}

const DefaultPluginIndexURL = "https://raw.githubusercontent.com/eucli-projects/compute-pilot-plugins/main/catalog.json"

// GenerateAPIKey creates a cryptographically random long-lived server API key for direct CLI access.
func GenerateAPIKey() string {
	buf := make([]byte, 24)
	_, _ = rand.Read(buf)
	return "cp_" + hex.EncodeToString(buf)
}

// EnsureAPIKey ensures cfg.APIKey is populated with a strong random key and persists it atomically.
func EnsureAPIKey(path string, cfg *ServerConfig) (bool, error) {
	if strings.TrimSpace(cfg.APIKey) != "" {
		return false, nil
	}
	cfg.APIKey = GenerateAPIKey()
	if strings.TrimSpace(path) != "" {
		if err := SaveServerConfig(path, *cfg); err != nil {
			return false, err
		}
	}
	return true, nil
}

func DefaultServerConfig() ServerConfig {
	return ServerConfig{
		ListenAddr:     protocol.DefaultListenAddr,
		PluginIndexURL: DefaultPluginIndexURL,
		Plugins:        map[string]PluginEntryConfig{},
	}
}

func DefaultCLIConfig() CLIConfig {
	return CLIConfig{
		ServerURL: "http://" + protocol.DefaultListenAddr,
	}
}

func LoadServerConfig(path string) (ServerConfig, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ServerConfig{}, err
	}
	var cfg ServerConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return ServerConfig{}, fmt.Errorf("parse server config: %w", err)
	}
	cfg.ApplyDefaults()
	return cfg, cfg.Validate()
}

func SaveServerConfig(path string, cfg ServerConfig) error {
	cfg.ApplyDefaults()
	if err := cfg.Validate(); err != nil {
		return err
	}
	return writeJSONAtomic(path, cfg)
}

func (c *ServerConfig) ApplyDefaults() {
	if strings.TrimSpace(c.ListenAddr) == "" {
		c.ListenAddr = protocol.DefaultListenAddr
	}
	if strings.TrimSpace(c.PluginIndexURL) == "" {
		c.PluginIndexURL = DefaultPluginIndexURL
	}
	if c.Plugins == nil {
		c.Plugins = map[string]PluginEntryConfig{}
	}
	if strings.TrimSpace(c.DefaultPlugin) == "" && len(c.Plugins) == 1 {
		for k := range c.Plugins {
			c.DefaultPlugin = k
		}
	}
}

func (c ServerConfig) Validate() error {
	if strings.TrimSpace(c.ListenAddr) == "" {
		return errors.New("listen_addr must not be empty")
	}
	if strings.TrimSpace(c.DefaultPlugin) != "" && len(c.Plugins) > 0 {
		if _, ok := c.Plugins[c.DefaultPlugin]; !ok {
			return fmt.Errorf("default_plugin %q is not defined in plugins", c.DefaultPlugin)
		}
	}
	for id, p := range c.Plugins {
		if strings.TrimSpace(id) == "" {
			return errors.New("plugin id must not be empty")
		}
		if strings.TrimSpace(p.Type) == "" {
			return fmt.Errorf("plugin %q missing type", id)
		}
	}
	return nil
}

func (c ServerConfig) ResolvePluginID(id string) (string, error) {
	target := strings.TrimSpace(id)
	if target == "" {
		target = c.DefaultPlugin
	}
	if _, ok := c.Plugins[target]; !ok {
		return "", fmt.Errorf("unknown plugin %q", target)
	}
	return target, nil
}

func LoadCLIConfig(path string) (CLIConfig, error) {
	cfg := DefaultCLIConfig()
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, nil
		}
		return cfg, err
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return cfg, fmt.Errorf("parse cli config: %w", err)
	}
	if strings.TrimSpace(cfg.ServerURL) == "" {
		cfg.ServerURL = DefaultCLIConfig().ServerURL
	}
	return cfg, nil
}

func SaveCLIConfig(path string, cfg CLIConfig) error {
	if strings.TrimSpace(cfg.ServerURL) == "" {
		return errors.New("server_url must not be empty")
	}
	return writeJSONAtomic(path, cfg)
}

func writeJSONAtomic(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
