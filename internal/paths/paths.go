package paths

import (
	"os"
	"path/filepath"
	"strings"
)

const (
	EnvDataDir     = "COMPUTE_PILOT_DATA_DIR"
	EnvServerCfg   = "COMPUTE_PILOT_CONFIG"
	EnvCLICfg      = "COMPUTE_PILOT_CLI_CONFIG"
	DefaultDataSub = "data"
)

// Layout holds all resolved filesystem locations anchored to either an explicit
// directory or the executable directory (never the caller's CWD).
type Layout struct {
	BaseDir          string
	DataDir          string
	ServerConfigFile string
	CLIConfigFile    string
	OutputsDir       string
	RescuedDir       string
	WorkflowsDir     string
	LogsDir          string
}

// Resolve computes stable paths without depending on os.Getwd().
// Precedence for DataDir: explicitDataDir > COMPUTE_PILOT_DATA_DIR > <exeDir>/data.
func Resolve(explicitDataDir string) (Layout, error) {
	exePath, err := os.Executable()
	if err != nil {
		return Layout{}, err
	}
	exeReal, err := filepath.EvalSymlinks(exePath)
	if err == nil {
		exePath = exeReal
	}
	exeDir := filepath.Dir(exePath)
	return ResolveFromBase(exeDir, explicitDataDir), nil
}

// ResolveFromBase computes Layout from an explicit base directory (deterministic for tests).
func ResolveFromBase(baseDir, explicitDataDir string) Layout {
	dataDir := strings.TrimSpace(explicitDataDir)
	if dataDir == "" {
		dataDir = strings.TrimSpace(os.Getenv(EnvDataDir))
	}
	if dataDir == "" {
		dataDir = filepath.Join(baseDir, DefaultDataSub)
	}
	dataDir = filepath.Clean(dataDir)

	serverCfg := strings.TrimSpace(os.Getenv(EnvServerCfg))
	if serverCfg == "" {
		serverCfg = filepath.Join(dataDir, "server-config.json")
	}
	cliCfg := strings.TrimSpace(os.Getenv(EnvCLICfg))
	if cliCfg == "" {
		cliCfg = filepath.Join(dataDir, "cli-config.json")
	}

	return Layout{
		BaseDir:          filepath.Clean(baseDir),
		DataDir:          dataDir,
		ServerConfigFile: filepath.Clean(serverCfg),
		CLIConfigFile:    filepath.Clean(cliCfg),
		OutputsDir:       filepath.Join(dataDir, "outputs"),
		RescuedDir:       filepath.Join(dataDir, "outputs", "rescued"),
		WorkflowsDir:     filepath.Join(baseDir, "workflows"),
		LogsDir:          filepath.Join(dataDir, "logs"),
	}
}
