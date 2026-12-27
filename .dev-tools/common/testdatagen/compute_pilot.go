package testdatagen

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

const (
	// DefaultListenAddr is the default compute-pilotd loopback listen address written into seeded configs.
	DefaultListenAddr = "127.0.0.1:8189"
	// DefaultPluginIndexURL is the default static catalog index URL written into seeded server configs.
	DefaultPluginIndexURL = "https://raw.githubusercontent.com/eucli-projects/compute-pilot-plugins/main/catalog.json"
	defaultServerVersion  = "0.0.0-testdata"
)

// ServerConfigDoc mirrors compute-pilotd's server-config.json schema without importing host internal packages.
type ServerConfigDoc struct {
	ListenAddr     string                    `json:"listen_addr"`
	APIKey         string                    `json:"api_key"`
	DefaultPlugin  string                    `json:"default_plugin,omitempty"`
	PluginIndexURL string                    `json:"plugin_index_url,omitempty"`
	WorkflowsDir   string                    `json:"workflows_dir,omitempty"`
	Plugins        map[string]PluginEntryDoc `json:"plugins"`
}

// PluginEntryDoc mirrors one plugin entry in server-config.json.
type PluginEntryDoc struct {
	Type       string         `json:"type"`
	Executable string         `json:"executable,omitempty"`
	Options    map[string]any `json:"options,omitempty"`
}

// CLIConfigDoc mirrors compute-pilot's cli-config.json schema.
type CLIConfigDoc struct {
	ServerURL string `json:"server_url"`
	APIKey    string `json:"api_key"`
}

type platformArtifactDoc struct {
	FileName   string `json:"fileName,omitempty"`
	URL        string `json:"url"`
	SHA256     string `json:"sha256"`
	SizeBytes  int64  `json:"sizeBytes"`
	Executable string `json:"executable,omitempty"`
}

type catalogEntryDoc struct {
	ID              string                         `json:"id"`
	Name            string                         `json:"name"`
	Description     string                         `json:"description,omitempty"`
	Version         string                         `json:"version"`
	Tag             string                         `json:"tag,omitempty"`
	ProtocolVersion int                            `json:"protocolVersion,omitempty"`
	Tags            []string                       `json:"tags,omitempty"`
	ReleaseURL      string                         `json:"releaseUrl,omitempty"`
	UpdatedAt       string                         `json:"updatedAt,omitempty"`
	Platforms       map[string]platformArtifactDoc `json:"platforms"`
}

type catalogDoc struct {
	GeneratedAt string            `json:"generatedAt,omitempty"`
	Plugins     []catalogEntryDoc `json:"plugins"`
}

type pluginSpec struct {
	id          string
	name        string
	description string
	version     string
	tags        []string
	baseSize    int64
}

var catalogSpecs = []pluginSpec{
	{
		id:          "comfyui-colab",
		name:        "ComfyUI x Colab",
		description: "面向文生图与工作流批处理的远程算力场景插件（确定性测试目录样本）",
		version:     "1.2.0",
		tags:        []string{"image-gen", "gpu", "colab"},
		baseSize:    8_400_000,
	},
	{
		id:          "vllm-remote",
		name:        "vLLM Remote Inference",
		description: "远程 GPU 大模型 OpenAI 兼容推理场景插件（确定性测试目录样本）",
		version:     "0.9.4",
		tags:        []string{"llm", "inference", "gpu"},
		baseSize:    6_250_000,
	},
	{
		id:          "jupyter-gpu",
		name:        "JupyterLab GPU Workspace",
		description: "交互式训练与实验笔记远程算力场景插件（确定性测试目录样本）",
		version:     "1.0.2",
		tags:        []string{"notebook", "training", "gpu"},
		baseSize:    5_120_000,
	},
}

var supportedPlatforms = []struct {
	key string
	ext string
}{
	{key: "windows-x86_64", ext: ".exe"},
	{key: "linux-x86_64", ext: ""},
	{key: "linux-aarch64", ext: ""},
	{key: "darwin-x86_64", ext: ""},
	{key: "darwin-aarch64", ext: ""},
}

// FileURL converts an absolute local filesystem path into a cross-platform file:// URL
// compatible with compute-pilot's offline static catalog loader.
func FileURL(absPath string) string {
	slash := filepath.ToSlash(filepath.Clean(absPath))
	if !strings.HasPrefix(slash, "/") {
		slash = "/" + slash
	}
	u := &url.URL{
		Scheme: "file",
		Path:   slash,
	}
	return u.String()
}

func deterministicHex(ctx *AtomContext, byteLen int) string {
	buf := make([]byte, byteLen)
	for i := 0; i < byteLen; i += 8 {
		v := ctx.RNG.Uint64()
		for j := 0; j < 8 && i+j < byteLen; j++ {
			buf[i+j] = byte(v >> (8 * j))
		}
	}
	return hex.EncodeToString(buf)
}

func customString(custom map[string]any, key, fallback string) string {
	if custom == nil {
		return fallback
	}
	if raw, ok := custom[key]; ok {
		if s, isStr := raw.(string); isStr && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return fallback
}

func customBool(custom map[string]any, key string) bool {
	if custom == nil {
		return false
	}
	if raw, ok := custom[key]; ok {
		if b, isBool := raw.(bool); isBool {
			return b
		}
	}
	return false
}

func seedComputePilotBase(ctx *AtomContext) error {
	subdirs := []string{
		"installed-plugins",
		"plugins",
		"outputs",
		filepath.Join("outputs", "rescued"),
		"logs",
		"workflows",
	}
	for _, rel := range subdirs {
		if err := os.MkdirAll(filepath.Join(ctx.OutDir, rel), 0o755); err != nil {
			return fmt.Errorf("创建基底目录 %s 失败: %w", rel, err)
		}
	}

	listenAddr := customString(ctx.Custom, "listen", DefaultListenAddr)
	apiKey := "cp_" + deterministicHex(ctx, 24)
	serverCfg := ServerConfigDoc{
		ListenAddr:     listenAddr,
		APIKey:         apiKey,
		DefaultPlugin:  "",
		PluginIndexURL: DefaultPluginIndexURL,
		Plugins:        map[string]PluginEntryDoc{},
	}
	cliCfg := CLIConfigDoc{
		ServerURL: "http://" + listenAddr,
		APIKey:    apiKey,
	}
	if err := ctx.WriteJSON("server-config.json", serverCfg); err != nil {
		return err
	}
	return ctx.WriteJSON("cli-config.json", cliCfg)
}

func verifyComputePilotBase(ctx *AtomContext) error {
	for _, name := range []string{"server-config.json", "cli-config.json"} {
		raw, err := os.ReadFile(filepath.Join(ctx.OutDir, name))
		if err != nil {
			return fmt.Errorf("缺少基底配置文件 %s: %w", name, err)
		}
		var doc map[string]any
		if err := json.Unmarshal(raw, &doc); err != nil {
			return fmt.Errorf("基底配置文件 %s JSON 损坏: %w", name, err)
		}
	}
	return nil
}

func seedPluginCatalogTopic(ctx *AtomContext) error {
	generatedAt := ctx.Clock.Format("2006-01-02T15:04:05Z")
	entries := make([]catalogEntryDoc, 0, len(catalogSpecs))

	for idx, spec := range catalogSpecs {
		tag := fmt.Sprintf("%s-v%s", spec.id, spec.version)
		platforms := make(map[string]platformArtifactDoc, len(supportedPlatforms))
		for pIdx, plat := range supportedPlatforms {
			fileName := fmt.Sprintf("%s-%s-%s.zip", spec.id, spec.version, plat.key)
			execName := spec.id + plat.ext
			sizeDelta := int64(ctx.RNG.IntN(65536)) + int64((idx+1)*(pIdx+1)*128)
			platforms[plat.key] = platformArtifactDoc{
				FileName:   fileName,
				URL:        fmt.Sprintf("https://github.com/eucli-projects/compute-pilot-plugins/releases/download/%s/%s", tag, fileName),
				SHA256:     deterministicHex(ctx, 32),
				SizeBytes:  spec.baseSize + sizeDelta,
				Executable: execName,
			}
		}
		entries = append(entries, catalogEntryDoc{
			ID:              spec.id,
			Name:            spec.name,
			Description:     spec.description,
			Version:         spec.version,
			Tag:             tag,
			ProtocolVersion: 1,
			Tags:            append([]string(nil), spec.tags...),
			ReleaseURL:      fmt.Sprintf("https://github.com/eucli-projects/compute-pilot-plugins/releases/tag/%s", tag),
			UpdatedAt:       ctx.Clock.AddDate(0, 0, idx+1).Format("2006-01-02T15:04:05Z"),
			Platforms:       platforms,
		})
	}

	if err := ctx.WriteJSON("store/catalog.json", catalogDoc{
		GeneratedAt: generatedAt,
		Plugins:     entries,
	}); err != nil {
		return err
	}

	if err := writeWorkflowTemplates(ctx); err != nil {
		return err
	}

	if customBool(ctx.Custom, "bindLocalPaths") {
		if err := bindCatalogToServerConfig(ctx); err != nil {
			return err
		}
	}
	return nil
}

func bindCatalogToServerConfig(ctx *AtomContext) error {
	cfgPath := filepath.Join(ctx.OutDir, "server-config.json")
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return fmt.Errorf("读取 server-config.json 失败: %w", err)
	}
	var cfg ServerConfigDoc
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return fmt.Errorf("解析 server-config.json 失败: %w", err)
	}
	cfg.PluginIndexURL = FileURL(filepath.Join(ctx.OutDir, "store", "catalog.json"))
	cfg.WorkflowsDir = filepath.Join(ctx.OutDir, "workflows")
	return ctx.WriteJSON("server-config.json", cfg)
}

func writeWorkflowTemplates(ctx *AtomContext) error {
	serverVersion := customString(ctx.Custom, "serverVersion", defaultServerVersion)
	templates := []struct {
		rel  string
		body map[string]any
	}{
		{
			rel: "workflows/demo-txt2img.json",
			body: map[string]any{
				"schema":        "compute-pilot-testdata-workflow/v1",
				"name":          "demo-txt2img",
				"plugin":        "comfyui-colab",
				"seed":          ctx.Seed,
				"serverVersion": serverVersion,
				"steps":         20,
				"resolution":    map[string]int{"width": 768, "height": 512},
			},
		},
		{
			rel: "workflows/demo-batch-infer.json",
			body: map[string]any{
				"schema":        "compute-pilot-testdata-workflow/v1",
				"name":          "demo-batch-infer",
				"plugin":        "vllm-remote",
				"seed":          ctx.Seed,
				"serverVersion": serverVersion,
				"maxTokens":     512,
				"concurrency":   4,
			},
		},
	}
	for _, tpl := range templates {
		if err := ctx.WriteJSON(tpl.rel, tpl.body); err != nil {
			return err
		}
	}
	return nil
}

func seedSampleOutputsTopic(ctx *AtomContext) error {
	serverVersion := customString(ctx.Custom, "serverVersion", defaultServerVersion)
	checksum := deterministicHex(ctx, 32)
	generatedAt := ctx.Clock.Format("2006-01-02T15:04:05Z")

	reportText := fmt.Sprintf(
		"compute-pilot deterministic sample output\nseed=%d\nserver_version=%s\ngenerated_at=%s\ntoken_digest=%s\n",
		ctx.Seed, serverVersion, generatedAt, checksum[:16],
	)
	if err := ctx.WriteFile("outputs/sample-report.txt", []byte(reportText)); err != nil {
		return err
	}
	if err := ctx.WriteJSON("outputs/sample-metadata.json", map[string]any{
		"schema":        "compute-pilot-sample-output/v1",
		"seed":          ctx.Seed,
		"serverVersion": serverVersion,
		"generatedAt":   generatedAt,
		"digest":        checksum,
	}); err != nil {
		return err
	}
	rescuedText := fmt.Sprintf("rescued-artifact seed=%d digest=%s\n", ctx.Seed, checksum[16:32])
	return ctx.WriteFile("outputs/rescued/sample-rescued.txt", []byte(rescuedText))
}
