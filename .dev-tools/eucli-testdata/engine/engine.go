package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// SeedRequest defines parameters for seeding an isolated compute-pilot data directory.
type SeedRequest struct {
	Dir        string
	RepoRoot   string
	Preset     string
	Topics     []string
	Seed       int64
	ListenAddr string
	Reset      bool
}

// SeedResult reports deterministic outputs from Seed.
type SeedResult struct {
	OK               bool          `json:"ok"`
	Dir              string        `json:"dir"`
	ServerVersion    string        `json:"serverVersion"`
	GeneratedAt      string        `json:"generatedAt"`
	Seed             int64         `json:"seed"`
	Preset           string        `json:"preset"`
	Topics           []string      `json:"topics"`
	ListenAddr       string        `json:"listenAddr"`
	APIKey           string        `json:"apiKey"`
	ServerConfigPath string        `json:"serverConfigPath"`
	CLIConfigPath    string        `json:"cliConfigPath"`
	CatalogPath      string        `json:"catalogPath,omitempty"`
	OutputFiles      []string      `json:"outputFiles,omitempty"`
	WorkflowFiles    []string      `json:"workflowFiles,omitempty"`
	Reports          []TopicReport `json:"reports"`
}

// CleanRequest defines parameters for safely deleting a managed testdata directory.
type CleanRequest struct {
	Dir      string
	RepoRoot string
}

// CleanResult reports the outcome of Clean.
type CleanResult struct {
	OK      bool   `json:"ok"`
	Dir     string `json:"dir"`
	Removed bool   `json:"removed"`
}

// Seed populates an isolated compute-pilot data/config directory deterministically.
func Seed(ctx context.Context, req SeedRequest) (SeedResult, error) {
	return SeedWithRegistry(ctx, DefaultRegistry, req)
}

// SeedWithRegistry runs Seed against an explicit Registry (used by unit tests).
func SeedWithRegistry(ctx context.Context, reg *Registry, req SeedRequest) (SeedResult, error) {
	repoRoot, err := ResolveRepoRoot(req.RepoRoot)
	if err != nil {
		return SeedResult{}, err
	}
	serverVersion, err := LoadServerVersion(repoRoot)
	if err != nil {
		return SeedResult{}, err
	}
	outDir, err := ResolveSafeDir(req.Dir, repoRoot)
	if err != nil {
		return SeedResult{}, err
	}
	resolvedPreset, plan, err := reg.ResolvePlan(req.Preset, req.Topics)
	if err != nil {
		return SeedResult{}, err
	}

	listenAddr := strings.TrimSpace(req.ListenAddr)
	if listenAddr == "" {
		listenAddr = DefaultListenAddr
	}

	createdFresh, err := prepareTargetDir(outDir, req.Reset)
	if err != nil {
		return SeedResult{}, err
	}

	state := &SharedState{
		Counts: make(map[string]int),
	}
	reports := make([]TopicReport, 0, len(plan))
	topicNames := make([]string, 0, len(plan))

	for _, topic := range plan {
		if err := ctx.Err(); err != nil {
			rollbackFreshDir(outDir, createdFresh)
			return SeedResult{}, err
		}
		sc := &SeedContext{
			OutDir:        outDir,
			RepoRoot:      repoRoot,
			ServerVersion: serverVersion,
			ListenAddr:    listenAddr,
			Seed:          req.Seed,
			RNG:           NewTopicRNG(req.Seed, topic.Name()),
			State:         state,
		}
		rep, err := topic.Seed(ctx, sc)
		if err != nil {
			rollbackFreshDir(outDir, createdFresh)
			return SeedResult{}, fmt.Errorf("执行主题 %q 失败：%w", topic.Name(), err)
		}
		if rep.Topic == "" {
			rep.Topic = topic.Name()
		}
		for k, v := range rep.Counts {
			state.Counts[k] += v
		}
		reports = append(reports, rep)
		topicNames = append(topicNames, topic.Name())
	}

	generatedAt := DeterministicTimestamp(req.Seed, 0)
	manifest := Manifest{
		Tool:          ToolName,
		Target:        TargetName,
		SchemaVersion: manifestSchema,
		ServerVersion: serverVersion,
		GeneratedAt:   generatedAt,
		Seed:          req.Seed,
		Preset:        resolvedPreset,
		Topics:        topicNames,
		ListenAddr:    listenAddr,
		Artifacts: ManifestArtifacts{
			ServerConfig:  relOrBase(outDir, state.ServerConfigPath),
			CLIConfig:     relOrBase(outDir, state.CLIConfigPath),
			CatalogFile:   relOrBase(outDir, state.CatalogPath),
			OutputFiles:   append([]string(nil), state.OutputFiles...),
			WorkflowFiles: append([]string(nil), state.WorkflowFiles...),
			Counts:        state.Counts,
		},
	}
	if err := WriteManifest(outDir, manifest); err != nil {
		rollbackFreshDir(outDir, createdFresh)
		return SeedResult{}, err
	}

	return SeedResult{
		OK:               true,
		Dir:              outDir,
		ServerVersion:    serverVersion,
		GeneratedAt:      generatedAt,
		Seed:             req.Seed,
		Preset:           resolvedPreset,
		Topics:           topicNames,
		ListenAddr:       listenAddr,
		APIKey:           state.ServerConfig.APIKey,
		ServerConfigPath: state.ServerConfigPath,
		CLIConfigPath:    state.CLIConfigPath,
		CatalogPath:      state.CatalogPath,
		OutputFiles:      append([]string(nil), state.OutputFiles...),
		WorkflowFiles:    append([]string(nil), state.WorkflowFiles...),
		Reports:          reports,
	}, nil
}

// Clean removes dir ONLY if it passes all safety guards and contains a valid eucli-testdata manifest.
func Clean(req CleanRequest) (CleanResult, error) {
	repoRoot := ""
	if strings.TrimSpace(req.RepoRoot) != "" {
		resolved, err := ResolveRepoRoot(req.RepoRoot)
		if err != nil {
			return CleanResult{}, err
		}
		repoRoot = resolved
	} else if found, err := FindRepoRoot(""); err == nil {
		repoRoot = found
	}

	safeDir, err := ResolveSafeDir(req.Dir, repoRoot)
	if err != nil {
		return CleanResult{}, err
	}

	info, err := os.Stat(safeDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return CleanResult{}, fmt.Errorf("目标目录不存在：%s", safeDir)
		}
		return CleanResult{}, fmt.Errorf("检查目标目录失败：%w", err)
	}
	if !info.IsDir() {
		return CleanResult{}, fmt.Errorf("目标路径不是目录：%s", safeDir)
	}

	manifest, exists, err := ReadManifest(safeDir)
	if err != nil {
		return CleanResult{}, fmt.Errorf("拒绝清理非受管或清单损坏的目录（%s）：%w", safeDir, err)
	}
	if !exists {
		return CleanResult{}, fmt.Errorf("拒绝清理非受管目录（缺少 %s）：%s", ManifestFileName, safeDir)
	}
	if err := manifest.Validate(); err != nil {
		return CleanResult{}, fmt.Errorf("拒绝清理清单校验未通过的目录（%s）：%w", safeDir, err)
	}

	if err := os.RemoveAll(safeDir); err != nil {
		return CleanResult{}, fmt.Errorf("清理目录失败（%s）：%w", safeDir, err)
	}
	return CleanResult{
		OK:      true,
		Dir:     safeDir,
		Removed: true,
	}, nil
}

func prepareTargetDir(outDir string, reset bool) (bool, error) {
	info, err := os.Stat(outDir)
	if errors.Is(err, os.ErrNotExist) {
		if mkErr := os.MkdirAll(outDir, 0o755); mkErr != nil {
			return false, fmt.Errorf("创建输出目录失败：%w", mkErr)
		}
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("检查输出目录失败：%w", err)
	}
	if !info.IsDir() {
		return false, fmt.Errorf("输出路径已存在且不是目录：%s", outDir)
	}

	entries, err := os.ReadDir(outDir)
	if err != nil {
		return false, fmt.Errorf("读取输出目录失败：%w", err)
	}
	if len(entries) == 0 {
		return false, nil
	}
	if !reset {
		return false, fmt.Errorf("输出目录非空（如需重建请显式传入 --reset，且仅支持已受管目录）：%s", outDir)
	}

	manifest, exists, err := ReadManifest(outDir)
	if err != nil {
		return false, fmt.Errorf("拒绝 --reset 清空清单损坏的目录（%s）：%w", outDir, err)
	}
	if !exists {
		return false, fmt.Errorf("拒绝 --reset 清空非受管目录（缺少 %s）：%s", ManifestFileName, outDir)
	}
	if err := manifest.Validate(); err != nil {
		return false, fmt.Errorf("拒绝 --reset 清空非本工具受管目录（%s）：%w", outDir, err)
	}
	if err := os.RemoveAll(outDir); err != nil {
		return false, fmt.Errorf("清空受管目录失败（%s）：%w", outDir, err)
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return false, fmt.Errorf("重建输出目录失败：%w", err)
	}
	return true, nil
}

func rollbackFreshDir(outDir string, createdFresh bool) {
	if createdFresh {
		_ = os.RemoveAll(outDir)
	}
}

func relOrBase(root, target string) string {
	if strings.TrimSpace(target) == "" {
		return ""
	}
	if rel, err := filepath.Rel(root, target); err == nil {
		return filepath.ToSlash(rel)
	}
	return filepath.Base(target)
}
