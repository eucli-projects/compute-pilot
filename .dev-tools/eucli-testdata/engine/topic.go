package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
)

// TopicCategory classifies testdata topics.
type TopicCategory string

const (
	CategoryBase    TopicCategory = "base"
	CategoryCurated TopicCategory = "curated"

	// DefaultListenAddr matches compute-pilot/internal/protocol.DefaultListenAddr.
	DefaultListenAddr = "127.0.0.1:8189"
	// DefaultPluginIndexURL matches compute-pilot/internal/config.DefaultPluginIndexURL.
	DefaultPluginIndexURL = "https://raw.githubusercontent.com/eucli-projects/compute-pilot-plugins/main/catalog.json"
)

// PluginEntryDoc matches compute-pilot/internal/config.PluginEntryConfig.
type PluginEntryDoc struct {
	Type       string         `json:"type"`
	Executable string         `json:"executable,omitempty"`
	Options    map[string]any `json:"options,omitempty"`
}

// ServerConfigDoc matches compute-pilot/internal/config.ServerConfig.
type ServerConfigDoc struct {
	ListenAddr     string                    `json:"listen_addr"`
	APIKey         string                    `json:"api_key"`
	DefaultPlugin  string                    `json:"default_plugin,omitempty"`
	PluginIndexURL string                    `json:"plugin_index_url,omitempty"`
	PluginDirs     []string                  `json:"plugin_dirs,omitempty"`
	OutputDir      string                    `json:"output_dir,omitempty"`
	WorkflowsDir   string                    `json:"workflows_dir,omitempty"`
	Plugins        map[string]PluginEntryDoc `json:"plugins"`
}

// CLIConfigDoc matches compute-pilot/internal/config.CLIConfig.
type CLIConfigDoc struct {
	ServerURL string `json:"server_url"`
	APIKey    string `json:"api_key"`
}

// SharedState carries authoritative generated paths and configs between topics in a seed run.
type SharedState struct {
	ServerConfig     ServerConfigDoc
	CLIConfig        CLIConfigDoc
	ServerConfigPath string
	CLIConfigPath    string
	CatalogPath      string
	OutputFiles      []string
	WorkflowFiles    []string
	Counts           map[string]int
}

// TopicReport summarizes what one topic wrote.
type TopicReport struct {
	Topic   string         `json:"topic"`
	Summary string         `json:"summary"`
	Counts  map[string]int `json:"counts"`
}

// SeedContext provides deterministic inputs and shared state to a single topic execution.
type SeedContext struct {
	OutDir        string
	RepoRoot      string
	ServerVersion string
	ListenAddr    string
	Seed          int64
	RNG           *rand.Rand
	State         *SharedState
}

// Topic is the single modular extension point for testdata generation.
type Topic interface {
	Name() string
	Category() TopicCategory
	Description() string
	Seed(ctx context.Context, sc *SeedContext) (TopicReport, error)
}

// WriteJSONAtomic marshals value with stable indentation and atomically replaces path.
func WriteJSONAtomic(path string, value any) error {
	payload, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("编码 JSON 失败（%s）：%w", path, err)
	}
	payload = append(payload, '\n')
	return WriteFileAtomic(path, payload, 0o600)
}

// WriteFileAtomic writes data to a sibling temp file, syncs it, and renames it over path.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("创建父目录失败（%s）：%w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".testdata-*.tmp")
	if err != nil {
		return fmt.Errorf("创建临时文件失败（%s）：%w", dir, err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("写入临时文件失败（%s）：%w", tmpPath, err)
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("设置临时文件权限失败（%s）：%w", tmpPath, err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("刷新临时文件失败（%s）：%w", tmpPath, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("关闭临时文件失败（%s）：%w", tmpPath, err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("原子替换文件失败（%s）：%w", path, err)
	}
	cleanup = false
	return nil
}
