package engine

import (
	"os"
	"testing"
)

func TestManifestRoundTripAndValidation(t *testing.T) {
	dir := t.TempDir()

	if _, exists, err := ReadManifest(dir); err != nil || exists {
		t.Fatalf("expected absent manifest, exists=%v err=%v", exists, err)
	}

	m := Manifest{
		Tool:          ToolName,
		Target:        TargetName,
		SchemaVersion: manifestSchema,
		ServerVersion: "0.5.2",
		GeneratedAt:   DeterministicTimestamp(20261211, 0),
		Seed:          20261211,
		Preset:        DefaultPresetName,
		Topics:        []string{BaseTopicName},
		ListenAddr:    DefaultListenAddr,
		Artifacts: ManifestArtifacts{
			ServerConfig: "server-config.json",
			CLIConfig:    "cli-config.json",
			Counts:       map[string]int{"configs": 2},
		},
	}
	if err := WriteManifest(dir, m); err != nil {
		t.Fatalf("WriteManifest failed: %v", err)
	}

	loaded, exists, err := ReadManifest(dir)
	if err != nil || !exists {
		t.Fatalf("ReadManifest failed: exists=%v err=%v", exists, err)
	}
	if err := loaded.Validate(); err != nil {
		t.Fatalf("loaded manifest validation failed: %v", err)
	}
	if loaded.Seed != m.Seed || loaded.Preset != m.Preset || loaded.ServerVersion != m.ServerVersion {
		t.Fatalf("manifest mismatch: got %+v", loaded)
	}

	// Foreign tool manifest must fail validation.
	foreign := loaded
	foreign.Tool = "other-tool"
	if err := foreign.Validate(); err == nil {
		t.Fatalf("expected foreign tool manifest to fail validation")
	}

	// Corrupt JSON must fail ReadManifest.
	if err := os.WriteFile(ManifestPath(dir), []byte("{corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, exists, err := ReadManifest(dir); !exists || err == nil {
		t.Fatalf("expected corrupt manifest error, exists=%v err=%v", exists, err)
	}
}
