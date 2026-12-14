package paths

import (
	"path/filepath"
	"testing"
)

func TestResolveFromBase_NoCWDDependency(t *testing.T) {
	t.Setenv(EnvDataDir, "")
	t.Setenv(EnvServerCfg, "")
	t.Setenv(EnvCLICfg, "")

	base := filepath.Join(t.TempDir(), "app")
	l := ResolveFromBase(base, "")
	if l.DataDir != filepath.Join(base, "data") {
		t.Fatalf("unexpected DataDir: %s", l.DataDir)
	}
	if l.ServerConfigFile != filepath.Join(base, "data", "server-config.json") {
		t.Fatalf("unexpected ServerConfigFile: %s", l.ServerConfigFile)
	}
}

func TestResolveFromBase_ExplicitOverridesEnv(t *testing.T) {
	envDir := filepath.Join(t.TempDir(), "from-env")
	explicitDir := filepath.Join(t.TempDir(), "from-flag")
	t.Setenv(EnvDataDir, envDir)
	t.Setenv(EnvServerCfg, "")
	t.Setenv(EnvCLICfg, "")

	l := ResolveFromBase(t.TempDir(), explicitDir)
	if l.DataDir != explicitDir {
		t.Fatalf("expected explicit dir %s, got %s", explicitDir, l.DataDir)
	}
}
