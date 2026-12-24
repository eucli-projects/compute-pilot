package engine

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestSeedResetAndCleanSafety(t *testing.T) {
	reg := NewRegistry()
	if err := reg.RegisterTopic(stubTopic{
		name:     BaseTopicName,
		category: CategoryBase,
		desc:     "stub base",
		fn: func(_ context.Context, sc *SeedContext) (TopicReport, error) {
			sc.State.ServerConfig = ServerConfigDoc{
				ListenAddr: sc.ListenAddr,
				APIKey:     DeterministicAPIKey(sc.RNG),
				Plugins:    map[string]PluginEntryDoc{},
			}
			sc.State.ServerConfigPath = filepath.Join(sc.OutDir, "server-config.json")
			sc.State.CLIConfigPath = filepath.Join(sc.OutDir, "cli-config.json")
			if err := WriteJSONAtomic(sc.State.ServerConfigPath, sc.State.ServerConfig); err != nil {
				return TopicReport{}, err
			}
			return TopicReport{Topic: BaseTopicName, Summary: "stub", Counts: map[string]int{"files": 1}}, nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := reg.RegisterPreset(Preset{Name: DefaultPresetName, Description: "ready"}); err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(t.TempDir(), "managed-dir")
	res1, err := SeedWithRegistry(context.Background(), reg, SeedRequest{
		Dir:  outDir,
		Seed: 42,
	})
	if err != nil {
		t.Fatalf("initial Seed failed: %v", err)
	}

	// Fresh seed over non-empty directory must fail without --reset.
	if _, err := SeedWithRegistry(context.Background(), reg, SeedRequest{
		Dir:  outDir,
		Seed: 42,
	}); err == nil {
		t.Fatalf("expected non-empty dir without --reset to fail")
	}

	// Seed with --reset on managed directory succeeds deterministically.
	res2, err := SeedWithRegistry(context.Background(), reg, SeedRequest{
		Dir:   outDir,
		Seed:  42,
		Reset: true,
	})
	if err != nil {
		t.Fatalf("Seed --reset failed: %v", err)
	}
	if res1.APIKey != res2.APIKey {
		t.Fatalf("expected identical API key across deterministic reset: %q vs %q", res1.APIKey, res2.APIKey)
	}

	// Clean removes managed directory.
	cleanRes, err := Clean(CleanRequest{Dir: outDir})
	if err != nil || !cleanRes.Removed {
		t.Fatalf("Clean failed: res=%+v err=%v", cleanRes, err)
	}
	if _, err := os.Stat(outDir); !os.IsNotExist(err) {
		t.Fatalf("expected managed dir to be deleted")
	}

	// Clean and --reset must refuse unmanaged non-empty directories.
	unmanaged := filepath.Join(t.TempDir(), "unmanaged")
	if err := os.MkdirAll(unmanaged, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(unmanaged, "keep.txt"), []byte("user data"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Clean(CleanRequest{Dir: unmanaged}); err == nil {
		t.Fatalf("expected Clean to refuse unmanaged dir")
	}
	if _, err := SeedWithRegistry(context.Background(), reg, SeedRequest{Dir: unmanaged, Seed: 42, Reset: true}); err == nil {
		t.Fatalf("expected Seed --reset to refuse unmanaged dir")
	}
	if _, err := os.Stat(filepath.Join(unmanaged, "keep.txt")); err != nil {
		t.Fatalf("unmanaged file must remain intact: %v", err)
	}
}
