package outputs

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"devtools/eucli-testdata/engine"
)

func TestOutputsTopicDeterministicArtifacts(t *testing.T) {
	run := func(dir string) ([]byte, []byte, []string) {
		state := &engine.SharedState{Counts: map[string]int{}}
		sc := &engine.SeedContext{
			OutDir:        dir,
			ServerVersion: "0.5.2",
			Seed:          20261211,
			RNG:           engine.NewTopicRNG(20261211, TopicName),
			State:         state,
		}
		if _, err := (outputsTopic{}).Seed(context.Background(), sc); err != nil {
			t.Fatalf("outputsTopic.Seed failed: %v", err)
		}
		repRaw, err := os.ReadFile(filepath.Join(dir, "outputs", "sample-report.txt"))
		if err != nil {
			t.Fatalf("read sample-report.txt: %v", err)
		}
		metaRaw, err := os.ReadFile(filepath.Join(dir, "outputs", "sample-metadata.json"))
		if err != nil {
			t.Fatalf("read sample-metadata.json: %v", err)
		}
		if _, err := os.Stat(filepath.Join(dir, "outputs", "rescued", "sample-rescued.txt")); err != nil {
			t.Fatalf("expected rescued sample file: %v", err)
		}
		return repRaw, metaRaw, state.OutputFiles
	}

	r1, m1, files := run(t.TempDir())
	r2, m2, _ := run(t.TempDir())
	if string(r1) != string(r2) || string(m1) != string(m2) {
		t.Fatalf("sample output artifacts are not deterministic")
	}
	if len(files) != 2 || !strings.Contains(string(r1), "seed=20261211") {
		t.Fatalf("unexpected outputs: files=%v report=%q", files, string(r1))
	}
	var parsed map[string]any
	if err := json.Unmarshal(m1, &parsed); err != nil {
		t.Fatalf("sample-metadata.json invalid JSON: %v", err)
	}
}
