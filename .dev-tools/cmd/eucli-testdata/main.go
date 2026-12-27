package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"compute-pilot-devtools/common/testdatagen"
)

type multiString []string

func (m *multiString) String() string { return strings.Join(*m, ",") }
func (m *multiString) Set(v string) error {
	for _, part := range strings.Split(v, ",") {
		if t := strings.TrimSpace(part); t != "" {
			*m = append(*m, t)
		}
	}
	return nil
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		printTopUsage(stdout)
		return 0
	}
	reg := testdatagen.NewReferenceRegistry()
	switch args[0] {
	case "list":
		return runList(reg, args[1:], stdout, stderr)
	case "generate":
		return runGenerate(reg, args[1:], stdout, stderr)
	case "seed":
		return runSeed(reg, args[1:], stdout, stderr)
	case "clean":
		return runClean(args[1:], stdout, stderr)
	default:
		_, _ = fmt.Fprintf(stderr, "[eucli-testdata] 未知子命令 %q（可选: list | generate | seed | clean）\n", args[0])
		return 2
	}
}

func printTopUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, "用法: eucli-testdata <list|generate|seed|clean> [选项]")
	_, _ = fmt.Fprintln(w, "  list      列出已注册预设与主题原子")
	_, _ = fmt.Fprintln(w, "  generate  向显式外部目录 --out 生成/追加/重置确定性测试数据")
	_, _ = fmt.Fprintln(w, "  seed      向外部目录 --dir 铺设可直接供 compute-pilotd / CLI 使用的本地隔离数据（含 file:// 离线目录绑定）")
	_, _ = fmt.Fprintln(w, "  clean     按标记清单安全清理已生成的外部测试数据目录")
}

func runList(reg *testdatagen.Registry, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "以 JSON 输出清单")
	fs.Usage = func() {
		_, _ = fmt.Fprintln(stdout, "用法: eucli-testdata list [--json]")
		fs.SetOutput(stdout)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	cat := reg.Catalog()
	if *asJSON {
		return encodeJSON(stdout, stderr, cat)
	}
	_, _ = fmt.Fprintln(stdout, "Presets:")
	for _, p := range cat.Presets {
		_, _ = fmt.Fprintf(stdout, "  %-22s [%s] %s\n", p.Name, strings.Join(p.Topics, ","), p.Description)
	}
	_, _ = fmt.Fprintln(stdout, "Topics:")
	for _, t := range cat.Topics {
		_, _ = fmt.Fprintf(stdout, "  %-22s %s\n", t.Name, t.Description)
	}
	return 0
}

func runGenerate(reg *testdatagen.Registry, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("generate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	outDir := fs.String("out", "", "必填：外部输出目录路径")
	repoRoot := fs.String("repo-root", ".", "受保护源码仓库根目录")
	preset := fs.String("preset", "", "场景预设名")
	var topics multiString
	fs.Var(&topics, "topic", "主题原子名（可重复或逗号分隔）")
	seed := fs.Int64("seed", testdatagen.DefaultSeed, "确定性随机种子")
	scale := fs.Int("scale", testdatagen.DefaultScale, "随机/压力主题规模")
	listenAddr := fs.String("listen", "", "可选：写入 server-config.json 的监听地址")
	appendMode := fs.Bool("append", false, "在既有合法数据目录防重增量追加")
	resetMode := fs.Bool("reset", false, "清空既有合法数据目录并重建")
	customJSON := fs.String("custom-json", "", "自定义参数 JSON 对象")
	customFile := fs.String("custom-file", "", "自定义参数 JSON 文件路径")
	asJSON := fs.Bool("json", false, "以 JSON 输出结果")
	fs.Usage = func() {
		_, _ = fmt.Fprintln(stdout, "用法: eucli-testdata generate --out <DIR> [选项]")
		fs.SetOutput(stdout)
		fs.PrintDefaults()
	}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	custom, err := loadCustomParams(*customJSON, *customFile)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "[eucli-testdata] %v\n", err)
		return 2
	}
	if strings.TrimSpace(*listenAddr) != "" {
		if custom == nil {
			custom = map[string]any{}
		}
		custom["listen"] = strings.TrimSpace(*listenAddr)
	}

	res, err := reg.Generate(testdatagen.GenerateOptions{
		OutDir:   *outDir,
		RepoRoot: *repoRoot,
		Preset:   *preset,
		Topics:   topics,
		Seed:     *seed,
		Scale:    *scale,
		Append:   *appendMode,
		Reset:    *resetMode,
		Custom:   custom,
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "[eucli-testdata] 生成失败: %v\n", err)
		return 1
	}
	if *asJSON {
		return encodeJSON(stdout, stderr, res)
	}
	_, _ = fmt.Fprintf(stdout, "[eucli-testdata] OK mode=%s batch=%s topics=%s out=%s\n",
		res.Mode, res.BatchPrefix, strings.Join(res.Topics, ","), res.OutDir)
	return 0
}

type seedOutputPayload struct {
	OK               bool     `json:"ok"`
	Dir              string   `json:"dir"`
	ServerVersion    string   `json:"serverVersion"`
	Seed             int64    `json:"seed"`
	Preset           string   `json:"preset"`
	Topics           []string `json:"topics"`
	ListenAddr       string   `json:"listenAddr"`
	APIKey           string   `json:"apiKey"`
	ServerConfigPath string   `json:"serverConfigPath"`
	CLIConfigPath    string   `json:"cliConfigPath"`
	CatalogPath      string   `json:"catalogPath,omitempty"`
	OutputFiles      []string `json:"outputFiles,omitempty"`
}

func runSeed(reg *testdatagen.Registry, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("seed", flag.ContinueOnError)
	fs.SetOutput(stderr)
	outDir := fs.String("dir", "", "必填：目标隔离数据目录")
	repoRoot := fs.String("root", ".", "compute-pilot 仓库根目录")
	preset := fs.String("preset", "", "预设名称（默认 baseline-ready）")
	var topics multiString
	fs.Var(&topics, "topics", "逗号分隔的额外主题名")
	seed := fs.Int64("seed", testdatagen.DefaultSeed, "确定性随机种子")
	listenAddr := fs.String("listen", testdatagen.DefaultListenAddr, "写入配置的默认监听地址")
	resetMode := fs.Bool("reset", false, "清空已受管测试数据目录后重建")
	asJSON := fs.Bool("json", false, "以 JSON 输出结果")
	fs.Usage = func() {
		_, _ = fmt.Fprintln(stdout, "用法: eucli-testdata seed --dir <DIR> [--root <DIR>] [--preset <NAME>] [--topics <a,b>] [--seed <N>] [--listen <ADDR>] [--reset] [--json]")
		fs.SetOutput(stdout)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if strings.TrimSpace(*outDir) == "" {
		_, _ = fmt.Fprintln(stderr, "[eucli-testdata] 必须通过 --dir 指定目标隔离目录")
		return 2
	}

	resolvedPreset := strings.TrimSpace(*preset)
	if resolvedPreset == "" && len(topics) == 0 {
		resolvedPreset = "baseline-ready"
	}
	serverVer := readServerVersion(*repoRoot)
	listen := strings.TrimSpace(*listenAddr)
	if listen == "" {
		listen = testdatagen.DefaultListenAddr
	}

	res, err := reg.Generate(testdatagen.GenerateOptions{
		OutDir:   *outDir,
		RepoRoot: *repoRoot,
		Preset:   resolvedPreset,
		Topics:   topics,
		Seed:     *seed,
		Reset:    *resetMode,
		Custom: map[string]any{
			"listen":         listen,
			"serverVersion":  serverVer,
			"bindLocalPaths": true,
		},
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "[eucli-testdata] 铺设测试数据失败: %v\n", err)
		return 1
	}

	payload, err := buildSeedPayload(res, resolvedPreset, serverVer, listen)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "[eucli-testdata] 汇总铺设结果失败: %v\n", err)
		return 1
	}
	if *asJSON {
		return encodeJSON(stdout, stderr, payload)
	}
	_, _ = fmt.Fprintf(stdout, "[eucli-testdata] SEEDED preset=%s topics=%s listen=%s dir=%s\n",
		payload.Preset, strings.Join(payload.Topics, ","), payload.ListenAddr, payload.Dir)
	return 0
}

func buildSeedPayload(res testdatagen.GenerateResult, preset, serverVer, listen string) (seedOutputPayload, error) {
	serverCfgPath := filepath.Join(res.OutDir, "server-config.json")
	cliCfgPath := filepath.Join(res.OutDir, "cli-config.json")
	raw, err := os.ReadFile(serverCfgPath)
	if err != nil {
		return seedOutputPayload{}, err
	}
	var cfg testdatagen.ServerConfigDoc
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return seedOutputPayload{}, err
	}

	payload := seedOutputPayload{
		OK:               true,
		Dir:              res.OutDir,
		ServerVersion:    serverVer,
		Seed:             res.Seed,
		Preset:           preset,
		Topics:           res.Topics,
		ListenAddr:       listen,
		APIKey:           cfg.APIKey,
		ServerConfigPath: serverCfgPath,
		CLIConfigPath:    cliCfgPath,
	}
	catalogPath := filepath.Join(res.OutDir, "store", "catalog.json")
	if _, err := os.Stat(catalogPath); err == nil {
		payload.CatalogPath = catalogPath
	}
	for _, rel := range []string{"sample-report.txt", "sample-metadata.json"} {
		if _, err := os.Stat(filepath.Join(res.OutDir, "outputs", rel)); err == nil {
			payload.OutputFiles = append(payload.OutputFiles, rel)
		}
	}
	return payload, nil
}

func runClean(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("clean", flag.ContinueOnError)
	fs.SetOutput(stderr)
	outDir := fs.String("out", "", "必填：待清理外部目录路径")
	legacyDir := fs.String("dir", "", "待清理外部目录路径（--out 别名）")
	repoRoot := fs.String("repo-root", ".", "受保护源码仓库根目录")
	legacyRoot := fs.String("root", "", "受保护源码仓库根目录（--repo-root 别名）")
	asJSON := fs.Bool("json", false, "以 JSON 输出清理结果")
	fs.Usage = func() {
		_, _ = fmt.Fprintln(stdout, "用法: eucli-testdata clean --out <DIR> [--repo-root <DIR>] [--json]")
		fs.SetOutput(stdout)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	target := strings.TrimSpace(*outDir)
	if target == "" {
		target = strings.TrimSpace(*legacyDir)
	}
	root := strings.TrimSpace(*repoRoot)
	if strings.TrimSpace(*legacyRoot) != "" {
		root = strings.TrimSpace(*legacyRoot)
	}
	if err := testdatagen.Clean(testdatagen.CleanOptions{OutDir: target, RepoRoot: root}); err != nil {
		_, _ = fmt.Fprintf(stderr, "[eucli-testdata] 清理失败: %v\n", err)
		return 1
	}
	if *asJSON {
		return encodeJSON(stdout, stderr, map[string]any{"ok": true, "dir": target, "removed": true})
	}
	_, _ = fmt.Fprintf(stdout, "[eucli-testdata] CLEANED %s\n", target)
	return 0
}

func readServerVersion(repoRoot string) string {
	raw, err := os.ReadFile(filepath.Join(repoRoot, "cmd", "compute-pilot", "release.json"))
	if err != nil {
		return "0.0.0-testdata"
	}
	var doc struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil || strings.TrimSpace(doc.Version) == "" {
		return "0.0.0-testdata"
	}
	return strings.TrimSpace(doc.Version)
}

func loadCustomParams(rawJSON, filePath string) (map[string]any, error) {
	if strings.TrimSpace(rawJSON) != "" && strings.TrimSpace(filePath) != "" {
		return nil, fmt.Errorf("--custom-json 与 --custom-file 不能同时指定")
	}
	var payload []byte
	switch {
	case strings.TrimSpace(rawJSON) != "":
		payload = []byte(rawJSON)
	case strings.TrimSpace(filePath) != "":
		b, err := os.ReadFile(filePath)
		if err != nil {
			return nil, fmt.Errorf("读取 --custom-file 失败: %w", err)
		}
		payload = b
	default:
		return nil, nil
	}
	var m map[string]any
	if err := json.Unmarshal(payload, &m); err != nil {
		return nil, fmt.Errorf("解析自定义 JSON 参数失败: %w", err)
	}
	return m, nil
}

func encodeJSON(stdout, stderr io.Writer, v any) int {
	enc := json.NewEncoder(stdout)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		_, _ = fmt.Fprintf(stderr, "[eucli-testdata] 编码 JSON 失败: %v\n", err)
		return 1
	}
	return 0
}
