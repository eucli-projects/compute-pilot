package testdatagen

import "fmt"

// HighRiskCorpus provides deterministic edge-case strings for property/fuzz/curated topics.
var HighRiskCorpus = []string{
	"",
	"   ",
	"中文与 emoji 🐉 测试",
	"line1\nline2\t\"quoted\"\\'slash\\",
	"../traversal/attempt",
	"__proto__",
	"constructor",
}

// NewReferenceRegistry constructs the compute-pilot test-data registry on top of
// the eucli-test-base engine: real server/CLI configs, offline multi-plugin static
// catalog, deterministic sample outputs, stress batches, and a frozen corrupt fixture.
func NewReferenceRegistry() *Registry {
	reg := NewRegistry(seedComputePilotBase)

	reg.RegisterTopic(TopicAtom{
		Name:        "base",
		Description: "必备基底：合法 server-config.json、cli-config.json（cp_ 密钥）与便携子目录骨架",
		Run:         verifyComputePilotBase,
	})

	reg.RegisterTopic(TopicAtom{
		Name:        "plugin-catalog",
		Description: "离线多插件静态目录：生成 store/catalog.json（3 插件 × 5 平台）与工作流样例",
		Run:         seedPluginCatalogTopic,
	})

	reg.RegisterTopic(TopicAtom{
		Name:        "sample-outputs",
		Description: "样例输出产物：在 outputs/ 与 outputs/rescued/ 下生成确定性可下载验证文件",
		Run:         seedSampleOutputsTopic,
	})

	reg.RegisterTopic(TopicAtom{
		Name:        "stress",
		Description: "受控固定种子随机规模样本（写入 batches/<batch>/stress.json，不篡改已有文件）",
		Run: func(ctx *AtomContext) error {
			items := make([]map[string]any, 0, ctx.Scale)
			for i := 0; i < ctx.Scale; i++ {
				items = append(items, map[string]any{
					"id":     fmt.Sprintf("%s-rand-%03d", ctx.BatchPrefix, i+1),
					"weight": ctx.RNG.IntN(1000),
					"tag":    HighRiskCorpus[ctx.RNG.IntN(len(HighRiskCorpus))],
				})
			}
			return ctx.WriteJSON(fmt.Sprintf("batches/%s/stress.json", ctx.BatchPrefix), map[string]any{
				"batch": ctx.BatchPrefix,
				"count": len(items),
				"items": items,
			})
		},
	})

	reg.RegisterTopic(TopicAtom{
		Name:          "frozen-corrupt-v1",
		Description:   "冻结独立故障样本：截断损坏 server-config.json（不可混用与追加）",
		StandaloneRaw: true,
		Run: func(ctx *AtomContext) error {
			return ctx.WriteFile("server-config.json", []byte(`{"listen_addr": "127.0.0.1:8189", "corrupt": `))
		},
	})

	reg.RegisterPreset(Preset{
		Name:        "baseline-ready",
		Description: "最小可启动基线态（合法 server-config.json、cli-config.json 与标准便携子目录）",
		Topics:      []string{"base"},
	})
	reg.RegisterPreset(Preset{
		Name:        "multi-plugin-catalog",
		Description: "多插件离线目录全景（含 store/catalog.json、工作流模板与可下载样例输出）",
		Topics:      []string{"base", "plugin-catalog", "sample-outputs"},
	})
	reg.RegisterPreset(Preset{
		Name:        "minimal",
		Description: "最小可启动基底（等同 baseline-ready）",
		Topics:      []string{"base"},
	})
	reg.RegisterPreset(Preset{
		Name:        "showcase",
		Description: "多插件目录与样例输出全景（等同 multi-plugin-catalog）",
		Topics:      []string{"base", "plugin-catalog", "sample-outputs"},
	})
	reg.RegisterPreset(Preset{
		Name:        "stress",
		Description: "基底 + 受控随机批量样本",
		Topics:      []string{"base", "stress"},
	})
	reg.RegisterPreset(Preset{
		Name:        "frozen-corrupt",
		Description: "冻结损坏配置故障演练样本",
		Topics:      []string{"frozen-corrupt-v1"},
	})
	return reg
}
