package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

type healthResp struct {
	Status        string `json:"status"`
	ServerVersion string `json:"server_version"`
}

type serverAccessResp struct {
	ServerURL  string `json:"server_url"`
	ListenAddr string `json:"listen_addr"`
	APIKey     string `json:"api_key"`
	APIKeySet  bool   `json:"api_key_set"`
	ConfigFile string `json:"config_file"`
}

type storeCatalogResp struct {
	IndexURL    string `json:"index_url"`
	PlatformKey string `json:"platform_key"`
	Plugins     []struct {
		ID            string `json:"id"`
		Version       string `json:"version"`
		PlatformReady bool   `json:"platform_ready"`
	} `json:"plugins"`
}

type seedCLIResp struct {
	OK               bool     `json:"ok"`
	Dir              string   `json:"dir"`
	ServerVersion    string   `json:"serverVersion"`
	APIKey           string   `json:"apiKey"`
	ServerConfigPath string   `json:"serverConfigPath"`
	CLIConfigPath    string   `json:"cliConfigPath"`
	CatalogPath      string   `json:"catalogPath"`
	OutputFiles      []string `json:"outputFiles"`
}

type verifier struct {
	repoRoot   string
	keepTemp   bool
	stdout     io.Writer
	sessionDir string
	bins       builtBinaries
	client     *probeClient
	wantVer    string
	gitBefore  string
	dataBefore string
	daemons    []*daemonHandle
	homeDirs   []string
}

func newVerifier(repoRoot string, keepTemp bool, stdout io.Writer) *verifier {
	return &verifier{
		repoRoot: repoRoot,
		keepTemp: keepTemp,
		stdout:   stdout,
		client:   newProbeClient(),
	}
}

func (v *verifier) logf(format string, args ...any) {
	_, _ = fmt.Fprintf(v.stdout, "[verify-inst-server] "+format+"\n", args...)
}

func (v *verifier) Run(ctx context.Context) (retErr error) {
	if err := v.prepare(ctx); err != nil {
		return err
	}
	defer v.cleanup(ctx, &retErr)

	ports, err := reserveDistinctPorts(2)
	if err != nil {
		return err
	}
	addrA := fmt.Sprintf("127.0.0.1:%d", ports[0])
	addrB := fmt.Sprintf("127.0.0.1:%d", ports[1])

	seedA, seedB, err := v.seedIsolatedDirs(ctx, addrA, addrB)
	if err != nil {
		return err
	}

	alpha, err := v.startAndVerifyAlpha(ctx, seedA, addrA)
	if err != nil {
		return err
	}

	cliDataDir := filepath.Join(v.sessionDir, "cli-data")
	cliHomeDir := v.registerHome("home-cli")
	if err := v.verifyCLIRoundTrip(ctx, alpha, seedA.APIKey, cliDataDir, cliHomeDir); err != nil {
		return err
	}

	alpha, rotatedKey, err := v.verifyKeyRotationAndRestart(ctx, alpha, seedA, cliDataDir, cliHomeDir)
	if err != nil {
		return err
	}

	if err := v.verifyDualInstanceIsolation(ctx, alpha, seedA, rotatedKey, seedB, addrB, cliHomeDir); err != nil {
		return err
	}

	if err := v.verifyPortConflictRejected(ctx, addrA); err != nil {
		return err
	}

	if err := v.stopAllDaemons(ctx); err != nil {
		return err
	}

	if err := v.verifyOfflineCLIAndCleanTestdata(ctx, seedA.Dir, seedB.Dir, cliDataDir, cliHomeDir); err != nil {
		return err
	}

	if err := v.verifyZeroLeakage(ctx); err != nil {
		return err
	}

	v.logf("PASS：实机服务端/CLI 全链路、持久化重启、双实例隔离、端口冲突与零污染核验全部通过")
	return nil
}

func (v *verifier) prepare(ctx context.Context) error {
	wantVer, err := loadRepoVersion(v.repoRoot)
	if err != nil {
		return err
	}
	v.wantVer = wantVer

	gitBefore, err := captureGitStatus(ctx, v.repoRoot)
	if err != nil {
		return err
	}
	dataBefore, err := snapshotDir(filepath.Join(v.repoRoot, "data"))
	if err != nil {
		return err
	}
	v.gitBefore = gitBefore
	v.dataBefore = dataBefore

	sessionDir, err := os.MkdirTemp("", "compute-pilot-verify-inst-server-*")
	if err != nil {
		return fmt.Errorf("创建临时会话目录失败：%w", err)
	}
	v.sessionDir = sessionDir

	bins, err := buildBinaries(ctx, v.repoRoot, filepath.Join(sessionDir, "bin"))
	if err != nil {
		return err
	}
	v.bins = bins

	if err := v.verifyBinaryVersions(ctx); err != nil {
		return err
	}
	v.logf("编译完成：compute-pilotd / compute-pilot / eucli-testdata（version=%s）", v.wantVer)
	return nil
}

func (v *verifier) verifyBinaryVersions(ctx context.Context) error {
	home := v.registerHome("home-version")
	workDir := filepath.Join(v.sessionDir, "work-version")

	srvOut, err := runIsolatedCmd(ctx, v.bins.Server, []string{"--version"}, workDir, home)
	if err != nil {
		return fmt.Errorf("compute-pilotd --version 失败：%w (%s)", err, srvOut.Stderr)
	}
	if got := strings.TrimSpace(srvOut.Stdout); got != "compute-pilotd "+v.wantVer {
		return fmt.Errorf("compute-pilotd 版本不符：got=%q want=%q", got, "compute-pilotd "+v.wantVer)
	}

	cliOut, err := runIsolatedCmd(ctx, v.bins.CLI, []string{"--version"}, workDir, home)
	if err != nil {
		return fmt.Errorf("compute-pilot --version 失败：%w (%s)", err, cliOut.Stderr)
	}
	if got := strings.TrimSpace(cliOut.Stdout); got != "compute-pilot "+v.wantVer {
		return fmt.Errorf("compute-pilot 版本不符：got=%q want=%q", got, "compute-pilot "+v.wantVer)
	}
	return nil
}

func (v *verifier) registerHome(name string) string {
	dir := filepath.Join(v.sessionDir, name)
	v.homeDirs = append(v.homeDirs, dir)
	return dir
}

func (v *verifier) seedIsolatedDirs(ctx context.Context, addrA, addrB string) (seedCLIResp, seedCLIResp, error) {
	home := v.registerHome("home-testdata")
	workDir := filepath.Join(v.sessionDir, "work-testdata")

	listOut, err := runIsolatedCmd(ctx, v.bins.Testdata, []string{"list", "--json"}, workDir, home)
	if err != nil {
		return seedCLIResp{}, seedCLIResp{}, fmt.Errorf("eucli-testdata list 失败：%w\n%s", err, listOut.Stderr)
	}
	if !strings.Contains(listOut.Stdout, "baseline-ready") || !strings.Contains(listOut.Stdout, "multi-plugin-catalog") {
		return seedCLIResp{}, seedCLIResp{}, fmt.Errorf("eucli-testdata list 缺少内置预设：%s", listOut.Stdout)
	}

	seedOne := func(dir, preset, seedVal, listenAddr string) (seedCLIResp, error) {
		args := []string{
			"seed",
			"--root", v.repoRoot,
			"--dir", dir,
			"--preset", preset,
			"--seed", seedVal,
			"--listen", listenAddr,
			"--json",
		}
		out, runErr := runIsolatedCmd(ctx, v.bins.Testdata, args, workDir, home)
		if runErr != nil {
			return seedCLIResp{}, fmt.Errorf("eucli-testdata seed (%s) 失败：%w\nstdout=%s\nstderr=%s", preset, runErr, out.Stdout, out.Stderr)
		}
		var parsed seedCLIResp
		if uErr := json.Unmarshal([]byte(out.Stdout), &parsed); uErr != nil {
			return seedCLIResp{}, fmt.Errorf("解析 eucli-testdata seed 输出失败：%w", uErr)
		}
		if !parsed.OK || !strings.HasPrefix(parsed.APIKey, "cp_") {
			return seedCLIResp{}, fmt.Errorf("eucli-testdata seed 返回异常：%+v", parsed)
		}
		return parsed, nil
	}

	alphaData := filepath.Join(v.sessionDir, "alpha", "data")
	betaData := filepath.Join(v.sessionDir, "beta", "data")
	seedA, err := seedOne(alphaData, "multi-plugin-catalog", "20261211", addrA)
	if err != nil {
		return seedCLIResp{}, seedCLIResp{}, err
	}
	seedB, err := seedOne(betaData, "baseline-ready", "20261212", addrB)
	if err != nil {
		return seedCLIResp{}, seedCLIResp{}, err
	}
	if seedA.APIKey == seedB.APIKey {
		return seedCLIResp{}, seedCLIResp{}, errors.New("不同种子铺设的 Alpha 与 Beta 生成了相同 API Key")
	}
	v.logf("测试数据铺设通过：alpha(multi-plugin-catalog) 与 beta(baseline-ready) 独立密钥已生成")
	return seedA, seedB, nil
}

func (v *verifier) startAndVerifyAlpha(ctx context.Context, seedA seedCLIResp, addrA string) (*daemonHandle, error) {
	homeA := v.registerHome("home-alpha")
	alpha, err := startDaemon(ctx, v.bins.Server, "alpha", filepath.Join(v.sessionDir, "alpha"), seedA.Dir, homeA, addrA)
	if err != nil {
		return nil, err
	}
	v.daemons = append(v.daemons, alpha)

	var health healthResp
	if err := v.client.getJSON(ctx, alpha.BaseURL+"/api/health", "", &health); err != nil {
		return nil, fmt.Errorf("alpha /api/health 失败：%w", err)
	}
	if health.Status != "ok" || health.ServerVersion != v.wantVer {
		return nil, fmt.Errorf("alpha /api/health 返回异常：%+v", health)
	}

	// Auth boundaries: missing key and wrong key must return 401; seeded key returns 200.
	if _, err := v.client.requireStatus(ctx, http.MethodGet, alpha.BaseURL+"/api/plugins", "", nil, http.StatusUnauthorized); err != nil {
		return nil, fmt.Errorf("无密钥访问 /api/plugins 应被 401 拒绝：%w", err)
	}
	if _, err := v.client.requireStatus(ctx, http.MethodGet, alpha.BaseURL+"/api/plugins", "cp_invalid_key", nil, http.StatusUnauthorized); err != nil {
		return nil, fmt.Errorf("错误密钥访问 /api/plugins 应被 401 拒绝：%w", err)
	}

	// Offline plugin store catalog seeded by multi-plugin-catalog.
	var cat storeCatalogResp
	if err := v.client.getJSON(ctx, alpha.BaseURL+"/api/store/catalog", seedA.APIKey, &cat); err != nil {
		return nil, fmt.Errorf("alpha /api/store/catalog 离线读取失败：%w", err)
	}
	if len(cat.Plugins) != 3 {
		return nil, fmt.Errorf("期望离线插件目录包含 3 个插件，实际 %d", len(cat.Plugins))
	}
	for _, p := range cat.Plugins {
		if !p.PlatformReady {
			return nil, fmt.Errorf("插件 %q 在当前平台 %s 未标记 platform_ready", p.ID, cat.PlatformKey)
		}
	}

	// Seeded deterministic output download + traversal rejection.
	reportBody, err := v.client.requireStatus(ctx, http.MethodGet, alpha.BaseURL+"/api/outputs/sample-report.txt", seedA.APIKey, nil, http.StatusOK)
	if err != nil {
		return nil, fmt.Errorf("alpha /api/outputs/sample-report.txt 下载失败：%w", err)
	}
	if !strings.Contains(string(reportBody), "seed=20261211") {
		return nil, fmt.Errorf("下载的样例输出内容异常：%q", string(reportBody))
	}
	if _, err := v.client.requireStatus(ctx, http.MethodGet, alpha.BaseURL+"/api/outputs/..server-config.json", seedA.APIKey, nil, http.StatusBadRequest); err != nil {
		return nil, fmt.Errorf("非法路径下载应被 400 拒绝：%w", err)
	}

	v.logf("Alpha 冷启动与 HTTP 核验通过：listen=%s catalog=%d outputs=ok", alpha.ListenAddr, len(cat.Plugins))
	return alpha, nil
}

func (v *verifier) verifyCLIRoundTrip(ctx context.Context, alpha *daemonHandle, apiKey, cliDataDir, cliHomeDir string) error {
	workDir := filepath.Join(v.sessionDir, "work-cli")
	runCLI := func(args ...string) (cmdOutput, error) {
		full := append([]string{"--data-dir", cliDataDir, "--json"}, args...)
		return runIsolatedCmd(ctx, v.bins.CLI, full, workDir, cliHomeDir)
	}

	// Persist CLI connection config.
	if out, err := runCLI("config", "set", "--server", alpha.BaseURL, "--api-key", apiKey); err != nil {
		return fmt.Errorf("CLI config set 失败：%w\n%s", err, out.Stderr)
	}
	showOut, err := runCLI("config", "show")
	if err != nil {
		return fmt.Errorf("CLI config show 失败：%w\n%s", err, showOut.Stderr)
	}
	if strings.Contains(showOut.Stdout, apiKey) {
		return errors.New("CLI config show 不得回显明文 API Key")
	}
	var showDoc struct {
		ServerURL string `json:"server_url"`
		APIKeySet bool   `json:"api_key_set"`
	}
	if err := json.Unmarshal([]byte(showOut.Stdout), &showDoc); err != nil {
		return fmt.Errorf("解析 CLI config show 输出失败：%w", err)
	}
	if showDoc.ServerURL != alpha.BaseURL || !showDoc.APIKeySet {
		return fmt.Errorf("CLI 持久化配置不符：%+v", showDoc)
	}

	// Drive live daemon purely via persisted cli-config.json (no --server/--api-key override).
	pingOut, err := runCLI("ping")
	if err != nil {
		return fmt.Errorf("CLI ping 失败：%w\n%s", err, pingOut.Stderr)
	}
	if !strings.Contains(pingOut.Stdout, `"status": "ok"`) {
		return fmt.Errorf("CLI ping 返回异常：%s", pingOut.Stdout)
	}

	if out, err := runCLI("plugins"); err != nil {
		return fmt.Errorf("CLI plugins 失败：%w\n%s", err, out.Stderr)
	}
	instOut, err := runCLI("status")
	if err != nil {
		return fmt.Errorf("CLI status 失败：%w\n%s", err, instOut.Stderr)
	}
	if !strings.Contains(instOut.Stdout, `"active_count": 0`) {
		return fmt.Errorf("CLI status 返回异常：%s", instOut.Stdout)
	}

	guideOut, err := runCLI("guide")
	if err != nil {
		return fmt.Errorf("CLI guide 失败：%w\n%s", err, guideOut.Stderr)
	}
	if !strings.Contains(guideOut.Stdout, `"overview"`) || !strings.Contains(guideOut.Stdout, `"plugin-contract"`) {
		return fmt.Errorf("CLI guide 缺少核心主题：%s", guideOut.Stdout)
	}
	artOut, err := runCLI("guide", "overview")
	if err != nil {
		return fmt.Errorf("CLI guide overview 失败：%w\n%s", err, artOut.Stderr)
	}
	if !strings.Contains(artOut.Stdout, "Compute Pilot") {
		return fmt.Errorf("CLI guide overview 内容异常：%s", artOut.Stdout)
	}

	v.logf("真实 CLI 端到端链路通过：config set/show -> ping / plugins / status / guide")
	return nil
}

func (v *verifier) verifyKeyRotationAndRestart(ctx context.Context, alpha *daemonHandle, seedA seedCLIResp, cliDataDir, cliHomeDir string) (*daemonHandle, string, error) {
	var rotated serverAccessResp
	if err := v.client.postJSON(ctx, alpha.BaseURL+"/api/server/access/rotate", seedA.APIKey, map[string]any{}, &rotated); err != nil {
		return alpha, "", fmt.Errorf("轮换 Alpha API Key 失败：%w", err)
	}
	if rotated.APIKey == "" || rotated.APIKey == seedA.APIKey || !strings.HasPrefix(rotated.APIKey, "cp_") {
		return alpha, "", fmt.Errorf("轮换后的 API Key 无效：%+v", rotated)
	}

	// Old key in persisted cli-config.json must immediately fail with exit code 4 (UNAUTHORIZED).
	workDir := filepath.Join(v.sessionDir, "work-cli")
	oldOut, oldErr := runIsolatedCmd(ctx, v.bins.CLI, []string{"--data-dir", cliDataDir, "--json", "plugins"}, workDir, cliHomeDir)
	if oldErr == nil {
		return alpha, "", errors.New("旧密钥在轮换后意外返回退出码 0，期望退出码 4")
	}
	if oldOut.ExitCode != 4 {
		return alpha, "", fmt.Errorf("旧密钥在轮换后应返回退出码 4，实际 exit=%d：%w", oldOut.ExitCode, oldErr)
	}

	// Persist rotated key in CLI config and confirm live access.
	if out, err := runIsolatedCmd(ctx, v.bins.CLI, []string{"--data-dir", cliDataDir, "--json", "config", "set", "--api-key", rotated.APIKey}, workDir, cliHomeDir); err != nil {
		return alpha, "", fmt.Errorf("更新 CLI 轮换密钥失败：%w\n%s", err, out.Stderr)
	}
	if out, err := runIsolatedCmd(ctx, v.bins.CLI, []string{"--data-dir", cliDataDir, "--json", "plugins"}, workDir, cliHomeDir); err != nil {
		return alpha, "", fmt.Errorf("CLI 使用轮换后密钥访问失败：%w\n%s", err, out.Stderr)
	}

	// Stop Alpha cleanly, confirm port released, and cold-restart on the same data dir & port.
	v.client.CloseIdleConnections()
	if err := alpha.Stop(ctx); err != nil {
		return alpha, "", fmt.Errorf("重启前停止 Alpha 失败：%w", err)
	}
	restarted, err := startDaemon(ctx, v.bins.Server, "alpha-restarted", filepath.Join(v.sessionDir, "alpha"), seedA.Dir, alpha.HomeDir, alpha.ListenAddr)
	if err != nil {
		return nil, "", fmt.Errorf("重启 Alpha 失败：%w", err)
	}
	v.daemons = append(v.daemons, restarted)

	// Confirm rotated key persisted to server-config.json across process restart!
	if _, err := v.client.requireStatus(ctx, http.MethodGet, restarted.BaseURL+"/api/plugins", seedA.APIKey, nil, http.StatusUnauthorized); err != nil {
		return restarted, "", fmt.Errorf("重启后旧密钥仍被放行：%w", err)
	}
	if out, err := runIsolatedCmd(ctx, v.bins.CLI, []string{"--data-dir", cliDataDir, "--json", "plugins"}, workDir, cliHomeDir); err != nil {
		return restarted, "", fmt.Errorf("重启后持久化轮换密钥不可用：%w\n%s", err, out.Stderr)
	}

	v.logf("持久化写回与冷重启核验通过：密钥轮换落盘并在进程重启后保持生效")
	return restarted, rotated.APIKey, nil
}

func (v *verifier) verifyDualInstanceIsolation(ctx context.Context, alpha *daemonHandle, seedA seedCLIResp, alphaKey string, seedB seedCLIResp, addrB, cliHomeDir string) error {
	homeB := v.registerHome("home-beta")
	beta, err := startDaemon(ctx, v.bins.Server, "beta", filepath.Join(v.sessionDir, "beta"), seedB.Dir, homeB, addrB)
	if err != nil {
		return fmt.Errorf("并发启动第二实例 Beta 失败：%w", err)
	}
	v.daemons = append(v.daemons, beta)

	if alpha.ListenAddr == beta.ListenAddr {
		return fmt.Errorf("Alpha 与 Beta 监听了相同地址 %s", alpha.ListenAddr)
	}

	// Cross-instance auth isolation: Alpha key rejected by Beta, Beta key rejected by Alpha.
	if _, err := v.client.requireStatus(ctx, http.MethodGet, beta.BaseURL+"/api/plugins", alphaKey, nil, http.StatusUnauthorized); err != nil {
		return fmt.Errorf("跨实例鉴权隔离失败（Alpha 密钥访问 Beta）：%w", err)
	}
	if _, err := v.client.requireStatus(ctx, http.MethodGet, alpha.BaseURL+"/api/plugins", seedB.APIKey, nil, http.StatusUnauthorized); err != nil {
		return fmt.Errorf("跨实例鉴权隔离失败（Beta 密钥访问 Alpha）：%w", err)
	}

	// Verify /api/server/access reports completely isolated config files and URLs.
	var accA, accB serverAccessResp
	if err := v.client.getJSON(ctx, alpha.BaseURL+"/api/server/access", alphaKey, &accA); err != nil {
		return fmt.Errorf("读取 Alpha /api/server/access 失败：%w", err)
	}
	if err := v.client.getJSON(ctx, beta.BaseURL+"/api/server/access", seedB.APIKey, &accB); err != nil {
		return fmt.Errorf("读取 Beta /api/server/access 失败：%w", err)
	}
	if err := assertSameFile(accA.ConfigFile, seedA.ServerConfigPath); err != nil {
		return fmt.Errorf("Alpha 配置文件落点异常：%w", err)
	}
	if err := assertSameFile(accB.ConfigFile, seedB.ServerConfigPath); err != nil {
		return fmt.Errorf("Beta 配置文件落点异常：%w", err)
	}
	if accA.ServerURL != alpha.BaseURL || accB.ServerURL != beta.BaseURL {
		return fmt.Errorf("双实例绑定 URL 串扰：alpha=%s beta=%s", accA.ServerURL, accB.ServerURL)
	}

	// Drive CLI directly against Beta using explicit flags without disturbing Alpha's cli-config.
	workDir := filepath.Join(v.sessionDir, "work-cli")
	out, err := runIsolatedCmd(ctx, v.bins.CLI, []string{
		"--server", beta.BaseURL,
		"--api-key", seedB.APIKey,
		"--json",
		"ping",
	}, workDir, cliHomeDir)
	if err != nil {
		return fmt.Errorf("CLI 直连第二实例 Beta 失败（stdout=%s stderr=%s）：%w", out.Stdout, out.Stderr, err)
	}
	if !strings.Contains(out.Stdout, `"status": "ok"`) {
		return fmt.Errorf("CLI 直连第二实例 Beta 返回异常：stdout=%s", out.Stdout)
	}

	v.logf("双实例并发隔离通过：alpha=%s beta=%s 鉴权与配置文件零串扰", alpha.ListenAddr, beta.ListenAddr)
	return nil
}

func (v *verifier) verifyPortConflictRejected(ctx context.Context, occupiedAddr string) error {
	conflictDir := filepath.Join(v.sessionDir, "conflict")
	conflictData := filepath.Join(conflictDir, "data")
	conflictHome := v.registerHome("home-conflict")

	seedOut, err := runIsolatedCmd(ctx, v.bins.Testdata, []string{
		"seed",
		"--root", v.repoRoot,
		"--dir", conflictData,
		"--preset", "baseline-ready",
		"--seed", "20261213",
		"--listen", occupiedAddr,
		"--json",
	}, conflictDir, conflictHome)
	if err != nil {
		return fmt.Errorf("铺设冲突测试数据失败：%w\n%s", err, seedOut.Stderr)
	}

	out, runErr := runIsolatedCmd(ctx, v.bins.Server, []string{
		"--data-dir", conflictData,
		"--listen", occupiedAddr,
	}, conflictDir, conflictHome)
	if runErr == nil {
		return fmt.Errorf("占用端口 %s 的冲突实例意外正常退出", occupiedAddr)
	}
	if strings.Contains(out.Stdout+out.Stderr, "[compute-pilotd] READY") {
		return fmt.Errorf("端口冲突实例误报了 READY 信号：%s", out.Stdout+out.Stderr)
	}

	v.logf("端口冲突显式拒绝通过：occupied=%s exit=%d", occupiedAddr, out.ExitCode)
	return nil
}

func (v *verifier) verifyOfflineCLIAndCleanTestdata(ctx context.Context, alphaData, betaData, cliDataDir, cliHomeDir string) error {
	workDir := filepath.Join(v.sessionDir, "work-cli")
	out, err := runIsolatedCmd(ctx, v.bins.CLI, []string{"--data-dir", cliDataDir, "--json", "ping"}, workDir, cliHomeDir)
	if err == nil {
		return errors.New("停机后 CLI ping 意外成功（exit=0），期望退出码 3（ExitUnavailable）")
	}
	if out.ExitCode != 3 {
		return fmt.Errorf("停机后 CLI ping 应返回退出码 3（ExitUnavailable），实际 exit=%d：%w", out.ExitCode, err)
	}

	homeTD := filepath.Join(v.sessionDir, "home-testdata")
	tdWork := filepath.Join(v.sessionDir, "work-testdata")
	for _, dir := range []string{alphaData, betaData} {
		cleanOut, cleanErr := runIsolatedCmd(ctx, v.bins.Testdata, []string{"clean", "--root", v.repoRoot, "--dir", dir, "--json"}, tdWork, homeTD)
		if cleanErr != nil {
			return fmt.Errorf("eucli-testdata clean %s 失败：%w\n%s", dir, cleanErr, cleanOut.Stderr)
		}
		if _, statErr := os.Stat(dir); !errors.Is(statErr, os.ErrNotExist) {
			return fmt.Errorf("期望已清理目录 %s 不再存在", dir)
		}
	}
	v.logf("离线 CLI 语义与受管测试数据清理通过：停机返回 exit=3 且双实例数据目录已回收")
	return nil
}

func (v *verifier) verifyZeroLeakage(ctx context.Context) error {
	for _, home := range v.homeDirs {
		if err := ensureDirEmpty(home); err != nil {
			return err
		}
	}
	dataAfter, err := snapshotDir(filepath.Join(v.repoRoot, "data"))
	if err != nil {
		return err
	}
	if dataAfter != v.dataBefore {
		return errors.New("仓库根 data/ 目录在验证前后发生变化")
	}
	gitAfter, err := captureGitStatus(ctx, v.repoRoot)
	if err != nil {
		return err
	}
	if gitAfter != v.gitBefore {
		return errors.New("仓库 git 工作树状态在验证前后发生变化")
	}
	v.logf("零越界与零污染核验通过：%d 个哨兵主目录 0 写入、仓库 data/ 与 git 状态完全不变", len(v.homeDirs))
	return nil
}

func (v *verifier) stopAllDaemons(ctx context.Context) error {
	v.client.CloseIdleConnections()
	var firstErr error
	for _, h := range v.daemons {
		if err := h.Stop(ctx); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	v.daemons = nil
	return firstErr
}

func (v *verifier) cleanup(ctx context.Context, retErr *error) {
	if stopErr := v.stopAllDaemons(ctx); stopErr != nil && *retErr == nil {
		*retErr = stopErr
	}
	if v.sessionDir != "" && !v.keepTemp {
		_ = os.RemoveAll(v.sessionDir)
	}
}

func loadRepoVersion(repoRoot string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(repoRoot, "cmd", "compute-pilot", "release.json"))
	if err != nil {
		return "", fmt.Errorf("读取 cmd/compute-pilot/release.json 失败：%w", err)
	}
	var payload struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return "", fmt.Errorf("解析 release.json 失败：%w", err)
	}
	ver := strings.TrimSpace(payload.Version)
	if ver == "" {
		return "", errors.New("cmd/compute-pilot/release.json 缺少 version 字段")
	}
	return ver, nil
}

func assertSameFile(gotPath, wantPath string) error {
	gotInfo, err := os.Stat(gotPath)
	if err != nil {
		return fmt.Errorf("stat %q: %w", gotPath, err)
	}
	wantInfo, err := os.Stat(wantPath)
	if err != nil {
		return fmt.Errorf("stat %q: %w", wantPath, err)
	}
	if !os.SameFile(gotInfo, wantInfo) {
		return fmt.Errorf("路径不一致：got=%q want=%q", gotPath, wantPath)
	}
	return nil
}
