package presets

import (
	"devtools/eucli-testdata/engine"
	"devtools/eucli-testdata/topics/outputs"
	"devtools/eucli-testdata/topics/plugincatalog"
)

const (
	// BaselineReady seeds a minimal ready compute-pilotd + compute-pilot data directory.
	BaselineReady = engine.DefaultPresetName
	// MultiPluginCatalog seeds a full offline multi-plugin static catalog, workflows, and sample outputs.
	MultiPluginCatalog = "multi-plugin-catalog"
)

func init() {
	engine.RegisterPreset(engine.Preset{
		Name:        BaselineReady,
		Description: "最小可启动基线态（合法 server-config.json、cli-config.json 与标准便携子目录）",
	})
	engine.RegisterPreset(engine.Preset{
		Name:        MultiPluginCatalog,
		Description: "多插件离线目录全景（含本地 file:// store/catalog.json、工作流模板与可下载样例输出）",
		Topics: []string{
			plugincatalog.TopicName,
			outputs.TopicName,
		},
	})
}
