package base

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"devtools/eucli-testdata/engine"
)

type baseTopic struct{}

func init() {
	engine.RegisterTopic(baseTopic{})
}

func (baseTopic) Name() string { return engine.BaseTopicName }

func (baseTopic) Category() engine.TopicCategory { return engine.CategoryBase }

func (baseTopic) Description() string {
	return "必备基底：生成合法 server-config.json、cli-config.json 与标准便携子目录骨架"
}

func (baseTopic) Seed(_ context.Context, sc *engine.SeedContext) (engine.TopicReport, error) {
	subdirs := []string{
		"installed-plugins",
		"plugins",
		"outputs",
		filepath.Join("outputs", "rescued"),
		"logs",
		"workflows",
	}
	for _, rel := range subdirs {
		if err := os.MkdirAll(filepath.Join(sc.OutDir, rel), 0o755); err != nil {
			return engine.TopicReport{}, fmt.Errorf("创建基底目录 %s 失败：%w", rel, err)
		}
	}

	apiKey := engine.DeterministicAPIKey(sc.RNG)
	serverCfg := engine.ServerConfigDoc{
		ListenAddr:     sc.ListenAddr,
		APIKey:         apiKey,
		DefaultPlugin:  "",
		PluginIndexURL: engine.DefaultPluginIndexURL,
		Plugins:        map[string]engine.PluginEntryDoc{},
	}
	cliCfg := engine.CLIConfigDoc{
		ServerURL: "http://" + sc.ListenAddr,
		APIKey:    apiKey,
	}

	serverCfgPath := filepath.Join(sc.OutDir, "server-config.json")
	cliCfgPath := filepath.Join(sc.OutDir, "cli-config.json")

	if err := engine.WriteJSONAtomic(serverCfgPath, serverCfg); err != nil {
		return engine.TopicReport{}, err
	}
	if err := engine.WriteJSONAtomic(cliCfgPath, cliCfg); err != nil {
		return engine.TopicReport{}, err
	}

	sc.State.ServerConfig = serverCfg
	sc.State.CLIConfig = cliCfg
	sc.State.ServerConfigPath = serverCfgPath
	sc.State.CLIConfigPath = cliCfgPath

	return engine.TopicReport{
		Topic:   engine.BaseTopicName,
		Summary: fmt.Sprintf("已铺设 server-config.json 与 cli-config.json（listen=%s）及 %d 个便携子目录", sc.ListenAddr, len(subdirs)),
		Counts: map[string]int{
			"configs": 2,
			"subdirs": len(subdirs),
		},
	}, nil
}
