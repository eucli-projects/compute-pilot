package plugincatalog

import (
	"context"
	"fmt"
	"path/filepath"

	"devtools/eucli-testdata/engine"
)

const TopicName = "plugin-catalog"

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

type catalogTopic struct{}

func init() {
	engine.RegisterTopic(catalogTopic{})
}

func (catalogTopic) Name() string { return TopicName }

func (catalogTopic) Category() engine.TopicCategory { return engine.CategoryCurated }

func (catalogTopic) Description() string {
	return "离线多插件静态目录：生成 store/catalog.json 与工作流样例，并将 server-config.json 指向本机 file:// 索引"
}

func (catalogTopic) Seed(_ context.Context, sc *engine.SeedContext) (engine.TopicReport, error) {
	generatedAt := engine.DeterministicTimestamp(sc.Seed, 5)
	entries := make([]catalogEntryDoc, 0, len(catalogSpecs))

	for idx, spec := range catalogSpecs {
		tag := fmt.Sprintf("%s-v%s", spec.id, spec.version)
		platforms := make(map[string]platformArtifactDoc, len(supportedPlatforms))
		for pIdx, plat := range supportedPlatforms {
			fileName := fmt.Sprintf("%s-%s-%s.zip", spec.id, spec.version, plat.key)
			execName := spec.id + plat.ext
			sizeDelta := int64(sc.RNG.IntN(65536)) + int64((idx+1)*(pIdx+1)*128)
			platforms[plat.key] = platformArtifactDoc{
				FileName:   fileName,
				URL:        fmt.Sprintf("https://github.com/eucli-projects/compute-pilot-plugins/releases/download/%s/%s", tag, fileName),
				SHA256:     engine.DeterministicSHA256(sc.RNG),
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
			UpdatedAt:       engine.DeterministicTimestamp(sc.Seed, 10+idx*7),
			Platforms:       platforms,
		})
	}

	catalogPath := filepath.Join(sc.OutDir, "store", "catalog.json")
	doc := catalogDoc{
		GeneratedAt: generatedAt,
		Plugins:     entries,
	}
	if err := engine.WriteJSONAtomic(catalogPath, doc); err != nil {
		return engine.TopicReport{}, err
	}

	workflowsDir := filepath.Join(sc.OutDir, "workflows")
	workflowFiles, err := writeWorkflowTemplates(workflowsDir, sc)
	if err != nil {
		return engine.TopicReport{}, err
	}

	sc.State.CatalogPath = catalogPath
	sc.State.WorkflowFiles = append(sc.State.WorkflowFiles, workflowFiles...)
	sc.State.ServerConfig.PluginIndexURL = engine.FileURL(catalogPath)
	sc.State.ServerConfig.WorkflowsDir = workflowsDir
	if err := engine.WriteJSONAtomic(sc.State.ServerConfigPath, sc.State.ServerConfig); err != nil {
		return engine.TopicReport{}, err
	}

	return engine.TopicReport{
		Topic:   TopicName,
		Summary: fmt.Sprintf("已写入离线目录 store/catalog.json（%d 个插件，%d 平台）与 %d 个工作流样例", len(entries), len(supportedPlatforms), len(workflowFiles)),
		Counts: map[string]int{
			"catalogPlugins": len(entries),
			"workflows":      len(workflowFiles),
		},
	}, nil
}

func writeWorkflowTemplates(workflowsDir string, sc *engine.SeedContext) ([]string, error) {
	templates := []struct {
		name string
		body map[string]any
	}{
		{
			name: "demo-txt2img.json",
			body: map[string]any{
				"schema":        "compute-pilot-testdata-workflow/v1",
				"name":          "demo-txt2img",
				"plugin":        "comfyui-colab",
				"seed":          sc.Seed,
				"serverVersion": sc.ServerVersion,
				"steps":         20,
				"resolution":    map[string]int{"width": 768, "height": 512},
			},
		},
		{
			name: "demo-batch-infer.json",
			body: map[string]any{
				"schema":        "compute-pilot-testdata-workflow/v1",
				"name":          "demo-batch-infer",
				"plugin":        "vllm-remote",
				"seed":          sc.Seed,
				"serverVersion": sc.ServerVersion,
				"maxTokens":     512,
				"concurrency":   4,
			},
		},
	}

	written := make([]string, 0, len(templates))
	for _, tpl := range templates {
		dst := filepath.Join(workflowsDir, tpl.name)
		if err := engine.WriteJSONAtomic(dst, tpl.body); err != nil {
			return nil, err
		}
		written = append(written, tpl.name)
	}
	return written, nil
}
