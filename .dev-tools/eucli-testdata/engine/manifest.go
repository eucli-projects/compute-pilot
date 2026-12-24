package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	// ToolName identifies managed testdata directories and authorizes clean/reset.
	ToolName = "eucli-testdata"
	// TargetName identifies the product schema family managed by this manifest.
	TargetName = "compute-pilot"
	// ManifestFileName is the sentinel manifest written inside every managed testdata dir.
	ManifestFileName = ".testdata-manifest.json"
	manifestSchema   = 1
)

// ManifestArtifacts summarizes key files written into a managed testdata directory.
type ManifestArtifacts struct {
	ServerConfig  string         `json:"serverConfig"`
	CLIConfig     string         `json:"cliConfig"`
	CatalogFile   string         `json:"catalogFile,omitempty"`
	OutputFiles   []string       `json:"outputFiles,omitempty"`
	WorkflowFiles []string       `json:"workflowFiles,omitempty"`
	Counts        map[string]int `json:"counts"`
}

// Manifest is stored at <dir>/.testdata-manifest.json.
type Manifest struct {
	Tool          string            `json:"tool"`
	Target        string            `json:"target"`
	SchemaVersion int               `json:"schemaVersion"`
	ServerVersion string            `json:"serverVersion"`
	GeneratedAt   string            `json:"generatedAt"`
	Seed          int64             `json:"seed"`
	Preset        string            `json:"preset"`
	Topics        []string          `json:"topics"`
	ListenAddr    string            `json:"listenAddr"`
	Artifacts     ManifestArtifacts `json:"artifacts"`
}

// ManifestPath returns the full path to the manifest inside dir.
func ManifestPath(dir string) string {
	return filepath.Join(dir, ManifestFileName)
}

// ReadManifest loads the manifest from dir. The second return value indicates whether
// the manifest file existed on disk.
func ReadManifest(dir string) (Manifest, bool, error) {
	raw, err := os.ReadFile(ManifestPath(dir))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Manifest{}, false, nil
		}
		return Manifest{}, false, fmt.Errorf("读取测试数据清单失败：%w", err)
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return Manifest{}, true, fmt.Errorf("测试数据清单 JSON 格式无效：%w", err)
	}
	return m, true, nil
}

// WriteManifest atomically writes manifest into dir/.testdata-manifest.json.
func WriteManifest(dir string, m Manifest) error {
	return WriteJSONAtomic(ManifestPath(dir), m)
}

// Validate checks manifest identity and required metadata before authorizing clean or reset.
func (m Manifest) Validate() error {
	if m.Tool != ToolName {
		return fmt.Errorf("清单 tool 字段必须为 %q，实际为 %q", ToolName, m.Tool)
	}
	if m.Target != TargetName {
		return fmt.Errorf("清单 target 字段必须为 %q，实际为 %q", TargetName, m.Target)
	}
	if m.SchemaVersion != manifestSchema {
		return fmt.Errorf("不支持的清单 schemaVersion：%d", m.SchemaVersion)
	}
	if strings.TrimSpace(m.ServerVersion) == "" {
		return errors.New("清单缺少 serverVersion")
	}
	if len(m.Topics) == 0 {
		return errors.New("清单缺少 topics 记录")
	}
	return nil
}
