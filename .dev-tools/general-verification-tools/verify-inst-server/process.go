package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	defaultReadyTimeout = 30 * time.Second
	defaultStopTimeout  = 8 * time.Second
	readyPollInterval   = 50 * time.Millisecond
	healthProbeTimeout  = 2 * time.Second
)

var readyLinePattern = regexp.MustCompile(`\[compute-pilotd\] READY listen=(\S+)`)

var strippedInheritedEnvKeys = map[string]bool{
	"COMPUTE_PILOT_DATA_DIR":    true,
	"COMPUTE_PILOT_CONFIG":      true,
	"COMPUTE_PILOT_CLI_CONFIG":  true,
	"COMPUTE_PILOT_PLUGIN_DIRS": true,
	"FW_APP_SESSION_TOKEN":      true,
	"FW_APP_DATA_DIR":           true,
}

var sentinelHomeEnvKeys = []string{
	"HOME",
	"USERPROFILE",
	"APPDATA",
	"LOCALAPPDATA",
	"XDG_CONFIG_HOME",
	"XDG_DATA_HOME",
	"XDG_CACHE_HOME",
}

type builtBinaries struct {
	Server   string
	CLI      string
	Testdata string
}

type daemonHandle struct {
	Name       string
	DataDir    string
	HomeDir    string
	ListenAddr string
	BaseURL    string
	LogPath    string

	cmd      *exec.Cmd
	logFile  *os.File
	done     chan struct{}
	waitErr  error
	waitMu   sync.Mutex
	stopOnce sync.Once
	stopErr  error
}

type cmdOutput struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

func waitTick(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func exeName(base string) string {
	if runtime.GOOS == "windows" {
		return base + ".exe"
	}
	return base
}

func buildBinaries(ctx context.Context, repoRoot, binDir string) (builtBinaries, error) {
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return builtBinaries{}, fmt.Errorf("创建临时二进制目录失败：%w", err)
	}
	bins := builtBinaries{
		Server:   filepath.Join(binDir, exeName("compute-pilotd")),
		CLI:      filepath.Join(binDir, exeName("compute-pilot")),
		Testdata: filepath.Join(binDir, exeName("eucli-testdata")),
	}
	steps := []struct {
		label string
		dir   string
		out   string
		pkg   string
	}{
		{label: "compute-pilotd", dir: repoRoot, out: bins.Server, pkg: "./cmd/compute-pilotd"},
		{label: "compute-pilot", dir: repoRoot, out: bins.CLI, pkg: "./cmd/compute-pilot"},
		{label: "eucli-testdata", dir: filepath.Join(repoRoot, ".dev-tools"), out: bins.Testdata, pkg: "./cmd/eucli-testdata"},
	}
	for _, step := range steps {
		cmd := exec.CommandContext(ctx, "go", "build", "-o", step.out, step.pkg)
		cmd.Dir = step.dir
		if out, err := cmd.CombinedOutput(); err != nil {
			return builtBinaries{}, fmt.Errorf("编译 %s 失败：%w\n%s", step.label, err, strings.TrimSpace(string(out)))
		}
	}
	return bins, nil
}

func reserveDistinctPorts(count int) ([]int, error) {
	seen := make(map[int]bool, count)
	listeners := make([]net.Listener, 0, count)
	ports := make([]int, 0, count)
	defer func() {
		for _, ln := range listeners {
			_ = ln.Close()
		}
	}()
	for len(ports) < count {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return nil, fmt.Errorf("预分配多个空闲端口失败：%w", err)
		}
		addr := ln.Addr().(*net.TCPAddr)
		if seen[addr.Port] {
			_ = ln.Close()
			continue
		}
		seen[addr.Port] = true
		listeners = append(listeners, ln)
		ports = append(ports, addr.Port)
	}
	return ports, nil
}

func buildIsolatedEnv(baseEnv []string, homeDir string, extra []string) []string {
	type entry struct {
		key   string
		value string
	}
	order := make([]string, 0, len(baseEnv)+len(sentinelHomeEnvKeys)+len(extra))
	entries := make(map[string]entry, len(baseEnv)+len(sentinelHomeEnvKeys)+len(extra))

	normalizeKey := func(k string) string {
		if runtime.GOOS == "windows" {
			return strings.ToUpper(k)
		}
		return k
	}
	setPair := func(kv string) {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || k == "" {
			return
		}
		nk := normalizeKey(k)
		if _, exists := entries[nk]; !exists {
			order = append(order, nk)
		}
		entries[nk] = entry{key: k, value: v}
	}

	for _, kv := range baseEnv {
		k, _, ok := strings.Cut(kv, "=")
		if !ok || k == "" {
			continue
		}
		if strippedInheritedEnvKeys[strings.ToUpper(k)] {
			continue
		}
		setPair(kv)
	}
	if strings.TrimSpace(homeDir) != "" {
		for _, k := range sentinelHomeEnvKeys {
			setPair(k + "=" + homeDir)
		}
	}
	for _, kv := range extra {
		setPair(kv)
	}

	out := make([]string, 0, len(order))
	for _, nk := range order {
		e := entries[nk]
		out = append(out, e.key+"="+e.value)
	}
	return out
}

func startDaemon(ctx context.Context, serverExe, name, workDir, dataDir, homeDir, listenAddr string) (*daemonHandle, error) {
	for _, dir := range []string{workDir, homeDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("创建实例目录 %s 失败：%w", dir, err)
		}
	}
	logPath := filepath.Join(workDir, name+".log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, fmt.Errorf("打开实例日志文件 %s 失败：%w", logPath, err)
	}

	cmd := exec.Command(serverExe, "--data-dir", dataDir, "--listen", listenAddr)
	cmd.Dir = workDir
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.Env = buildIsolatedEnv(os.Environ(), homeDir, nil)
	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		return nil, fmt.Errorf("启动 compute-pilotd(%s) 失败：%w", name, err)
	}

	h := &daemonHandle{
		Name:       name,
		DataDir:    dataDir,
		HomeDir:    homeDir,
		ListenAddr: listenAddr,
		LogPath:    logPath,
		cmd:        cmd,
		logFile:    logFile,
		done:       make(chan struct{}),
	}
	go func() {
		wErr := cmd.Wait()
		h.waitMu.Lock()
		h.waitErr = wErr
		h.waitMu.Unlock()
		close(h.done)
	}()

	boundAddr, err := waitDaemonReady(ctx, h, defaultReadyTimeout)
	if err != nil {
		_ = h.Stop(context.Background())
		return nil, err
	}
	h.ListenAddr = boundAddr
	h.BaseURL = "http://" + boundAddr
	return h, nil
}

func parseReadyAddr(logText string) (string, bool) {
	match := readyLinePattern.FindStringSubmatch(logText)
	if len(match) < 2 {
		return "", false
	}
	return strings.TrimSpace(match[1]), true
}

func waitDaemonReady(ctx context.Context, h *daemonHandle, timeout time.Duration) (string, error) {
	deadline := time.Now().Add(timeout)
	probeCli := &http.Client{Timeout: healthProbeTimeout}
	defer probeCli.CloseIdleConnections()

	for {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-h.done:
			raw, _ := os.ReadFile(h.LogPath)
			h.waitMu.Lock()
			wErr := h.waitErr
			h.waitMu.Unlock()
			return "", fmt.Errorf("compute-pilotd(%s) 提前退出：%w\n%s", h.Name, wErr, strings.TrimSpace(string(raw)))
		default:
		}

		if raw, err := os.ReadFile(h.LogPath); err == nil {
			if addr, ok := parseReadyAddr(string(raw)); ok && probeHealthOK(ctx, probeCli, "http://"+addr) {
				return addr, nil
			}
		}
		if time.Now().After(deadline) {
			raw, _ := os.ReadFile(h.LogPath)
			return "", fmt.Errorf("等待 compute-pilotd(%s) 就绪超时（%s）：\n%s", h.Name, timeout, strings.TrimSpace(string(raw)))
		}
		if err := waitTick(ctx, readyPollInterval); err != nil {
			return "", err
		}
	}
}

func probeHealthOK(ctx context.Context, cli *http.Client, baseURL string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/api/health", nil)
	if err != nil {
		return false
	}
	resp, err := cli.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func (h *daemonHandle) Stop(ctx context.Context) error {
	if h == nil {
		return nil
	}
	h.stopOnce.Do(func() {
		terminateProcess(h.cmd, h.done)
		if h.logFile != nil {
			_ = h.logFile.Close()
			h.logFile = nil
		}
		if h.ListenAddr != "" {
			h.stopErr = waitPortReleased(ctx, h.ListenAddr, defaultStopTimeout)
		}
	})
	return h.stopErr
}

func waitPortReleased(ctx context.Context, addr string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		ln, err := net.Listen("tcp", addr)
		if err == nil {
			_ = ln.Close()
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("端口 %s 在 %s 内未释放：%w", addr, timeout, err)
		}
		if err := waitTick(ctx, readyPollInterval); err != nil {
			return err
		}
	}
}

func runIsolatedCmd(ctx context.Context, exe string, args []string, workDir, homeDir string) (cmdOutput, error) {
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		return cmdOutput{}, err
	}
	if err := os.MkdirAll(homeDir, 0o755); err != nil {
		return cmdOutput{}, err
	}
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Dir = workDir
	cmd.Env = buildIsolatedEnv(os.Environ(), homeDir, nil)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	out := cmdOutput{
		Stdout: stdout.String(),
		Stderr: stderr.String(),
	}
	if err == nil {
		return out, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		out.ExitCode = exitErr.ExitCode()
		return out, err
	}
	out.ExitCode = -1
	return out, err
}

func ensureDirEmpty(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("检查哨兵主目录 %s 失败：%w", dir, err)
	}
	if len(entries) > 0 {
		names := make([]string, 0, len(entries))
		for _, ent := range entries {
			names = append(names, ent.Name())
		}
		return fmt.Errorf("哨兵主目录 %s 遭到污染，出现越界写入：%s", dir, strings.Join(names, ", "))
	}
	return nil
}

func captureGitStatus(ctx context.Context, repoRoot string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", "status", "--porcelain")
	cmd.Dir = repoRoot
	raw, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("采集 git status 失败：%w\n%s", err, strings.TrimSpace(string(raw)))
	}
	return string(raw), nil
}

func snapshotDir(dir string) (string, error) {
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return "ABSENT", nil
	}
	var lines []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		lines = append(lines, fmt.Sprintf("%s|%t|%d", filepath.ToSlash(rel), d.IsDir(), info.Size()))
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(lines)
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:]), nil
}
