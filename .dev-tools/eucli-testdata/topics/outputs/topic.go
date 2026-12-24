package outputs

import (
	"context"
	"fmt"
	"path/filepath"

	"devtools/eucli-testdata/engine"
)

const TopicName = "sample-outputs"

type outputsTopic struct{}

func init() {
	engine.RegisterTopic(outputsTopic{})
}

func (outputsTopic) Name() string { return TopicName }

func (outputsTopic) Category() engine.TopicCategory { return engine.CategoryCurated }

func (outputsTopic) Description() string {
	return "样例输出产物：在 outputs/ 与 outputs/rescued/ 下生成确定性可下载验证文件"
}

func (outputsTopic) Seed(_ context.Context, sc *engine.SeedContext) (engine.TopicReport, error) {
	outputsDir := filepath.Join(sc.OutDir, "outputs")
	rescuedDir := filepath.Join(outputsDir, "rescued")

	checksum := engine.DeterministicSHA256(sc.RNG)
	generatedAt := engine.DeterministicTimestamp(sc.Seed, 25)

	reportText := fmt.Sprintf(
		"compute-pilot deterministic sample output\nseed=%d\nserver_version=%s\ngenerated_at=%s\ntoken_digest=%s\n",
		sc.Seed, sc.ServerVersion, generatedAt, checksum[:16],
	)
	reportPath := filepath.Join(outputsDir, "sample-report.txt")
	if err := engine.WriteFileAtomic(reportPath, []byte(reportText), 0o600); err != nil {
		return engine.TopicReport{}, err
	}

	metaDoc := map[string]any{
		"schema":        "compute-pilot-sample-output/v1",
		"seed":          sc.Seed,
		"serverVersion": sc.ServerVersion,
		"generatedAt":   generatedAt,
		"digest":        checksum,
	}
	metaPath := filepath.Join(outputsDir, "sample-metadata.json")
	if err := engine.WriteJSONAtomic(metaPath, metaDoc); err != nil {
		return engine.TopicReport{}, err
	}

	rescuedText := fmt.Sprintf("rescued-artifact seed=%d digest=%s\n", sc.Seed, checksum[16:32])
	rescuedPath := filepath.Join(rescuedDir, "sample-rescued.txt")
	if err := engine.WriteFileAtomic(rescuedPath, []byte(rescuedText), 0o600); err != nil {
		return engine.TopicReport{}, err
	}

	sc.State.OutputFiles = append(sc.State.OutputFiles, "sample-report.txt", "sample-metadata.json")

	return engine.TopicReport{
		Topic:   TopicName,
		Summary: "已生成 outputs/sample-report.txt、outputs/sample-metadata.json 与 outputs/rescued/sample-rescued.txt",
		Counts: map[string]int{
			"outputs": 2,
			"rescued": 1,
		},
	}, nil
}
