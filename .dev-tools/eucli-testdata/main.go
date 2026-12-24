// Command eucli-testdata is the deterministic testdata generator for compute-pilot.
// It seeds isolated compute-pilotd/compute-pilot data and configuration directories
// with authentic schemas and protects non-managed/repository directories on clean/reset.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"devtools/eucli-testdata/engine"
	_ "devtools/eucli-testdata/presets"
	_ "devtools/eucli-testdata/topics/base"
	_ "devtools/eucli-testdata/topics/outputs"
	_ "devtools/eucli-testdata/topics/plugincatalog"
)

const defaultSeed = 20261211

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stderr)
		return 2
	}
	switch args[0] {
	case "list":
		return runList(args[1:], stdout, stderr)
	case "seed":
		return runSeed(args[1:], stdout, stderr)
	case "clean":
		return runClean(args[1:], stdout, stderr)
	case "help", "-h", "--help":
		printUsage(stdout)
		return 0
	default:
		_, _ = fmt.Fprintf(stderr, "未知子命令：%s\n\n", args[0])
		printUsage(stderr)
		return 2
	}
}

type listTopicItem struct {
	Name        string `json:"name"`
	Category    string `json:"category"`
	Description string `json:"description"`
}

type listPresetItem struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Topics      []string `json:"topics"`
}

type listResult struct {
	OK      bool             `json:"ok"`
	Presets []listPresetItem `json:"presets"`
	Topics  []listTopicItem  `json:"topics"`
}

func runList(args []string, stdout, stderr io.Writer) int {
	jsonOutput := false
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.BoolVar(&jsonOutput, "json", false, "输出稳定结构化 JSON")
	err := fs.Parse(args)
	if errors.Is(err, flag.ErrHelp) {
		printListUsage(stdout)
		return 0
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "参数错误："+err.Error())
		printListUsage(stderr)
		return 2
	}
	if fs.NArg() != 0 {
		_, _ = fmt.Fprintln(stderr, "参数错误：不接受位置参数")
		printListUsage(stderr)
		return 2
	}

	presets := engine.DefaultRegistry.ListPresets()
	topics := engine.DefaultRegistry.ListTopics()
	if jsonOutput {
		if err := writeJSON(stdout, buildListResult(presets, topics)); err != nil {
			_, _ = fmt.Fprintln(stderr, err.Error())
			return 1
		}
		return 0
	}
	printList(stdout, presets, topics)
	return 0
}

func buildListResult(presets []engine.Preset, topics []engine.Topic) listResult {
	pItems := make([]listPresetItem, 0, len(presets))
	for _, p := range presets {
		pItems = append(pItems, listPresetItem{
			Name:        p.Name,
			Description: p.Description,
			Topics:      append([]string(nil), p.Topics...),
		})
	}
	tItems := make([]listTopicItem, 0, len(topics))
	for _, t := range topics {
		tItems = append(tItems, listTopicItem{
			Name:        t.Name(),
			Category:    string(t.Category()),
			Description: t.Description(),
		})
	}
	return listResult{OK: true, Presets: pItems, Topics: tItems}
}

type seedCLIOptions struct {
	dir        string
	repoRoot   string
	preset     string
	topics     string
	seed       int64
	listenAddr string
	reset      bool
	jsonOutput bool
}

func runSeed(args []string, stdout, stderr io.Writer) int {
	opts, err := parseSeedOptions(args)
	if errors.Is(err, flag.ErrHelp) {
		printSeedUsage(stdout)
		return 0
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "参数错误："+err.Error())
		printSeedUsage(stderr)
		return 2
	}
	if strings.TrimSpace(opts.dir) == "" {
		_, _ = fmt.Fprintln(stderr, "参数错误：必须通过 --dir 指定目标隔离目录")
		printSeedUsage(stderr)
		return 2
	}

	result, err := engine.Seed(context.Background(), engine.SeedRequest{
		Dir:        opts.dir,
		RepoRoot:   opts.repoRoot,
		Preset:     opts.preset,
		Topics:     splitCSV(opts.topics),
		Seed:       opts.seed,
		ListenAddr: opts.listenAddr,
		Reset:      opts.reset,
	})
	if err != nil {
		return reportError(opts.jsonOutput, stdout, stderr, "铺设测试数据失败", err)
	}
	if opts.jsonOutput {
		if err := writeJSON(stdout, result); err != nil {
			_, _ = fmt.Fprintln(stderr, err.Error())
			return 1
		}
		return 0
	}
	printSeedResult(stdout, result)
	return 0
}

func parseSeedOptions(args []string) (seedCLIOptions, error) {
	var opts seedCLIOptions
	fs := flag.NewFlagSet("seed", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&opts.dir, "dir", "", "目标隔离数据目录（必填）")
	fs.StringVar(&opts.repoRoot, "root", "", "compute-pilot 仓库根（默认向上自动定位）")
	fs.StringVar(&opts.preset, "preset", "", "预设名称（未指定主题时默认 baseline-ready）")
	fs.StringVar(&opts.topics, "topics", "", "逗号分隔的额外主题名，可与 --preset 叠加去重")
	fs.Int64Var(&opts.seed, "seed", defaultSeed, "确定性随机种子")
	fs.StringVar(&opts.listenAddr, "listen", engine.DefaultListenAddr, "写入配置的默认监听地址")
	fs.BoolVar(&opts.reset, "reset", false, "清空已受管测试数据目录后重建（非受管目录拒绝）")
	fs.BoolVar(&opts.jsonOutput, "json", false, "输出稳定结构化 JSON")
	if err := fs.Parse(args); err != nil {
		return seedCLIOptions{}, err
	}
	if fs.NArg() != 0 {
		return seedCLIOptions{}, errors.New("不接受位置参数")
	}
	return opts, nil
}

type cleanCLIOptions struct {
	dir        string
	repoRoot   string
	jsonOutput bool
}

func runClean(args []string, stdout, stderr io.Writer) int {
	opts, err := parseCleanOptions(args)
	if errors.Is(err, flag.ErrHelp) {
		printCleanUsage(stdout)
		return 0
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "参数错误："+err.Error())
		printCleanUsage(stderr)
		return 2
	}
	if strings.TrimSpace(opts.dir) == "" {
		_, _ = fmt.Fprintln(stderr, "参数错误：必须通过 --dir 指定要清理的目录")
		printCleanUsage(stderr)
		return 2
	}

	result, err := engine.Clean(engine.CleanRequest{
		Dir:      opts.dir,
		RepoRoot: opts.repoRoot,
	})
	if err != nil {
		return reportError(opts.jsonOutput, stdout, stderr, "清理测试数据失败", err)
	}
	if opts.jsonOutput {
		if err := writeJSON(stdout, result); err != nil {
			_, _ = fmt.Fprintln(stderr, err.Error())
			return 1
		}
		return 0
	}
	_, _ = fmt.Fprintf(stdout, "已安全清理测试数据目录：%s\n", result.Dir)
	return 0
}

func parseCleanOptions(args []string) (cleanCLIOptions, error) {
	var opts cleanCLIOptions
	fs := flag.NewFlagSet("clean", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&opts.dir, "dir", "", "要清理的受管测试数据目录（必填）")
	fs.StringVar(&opts.repoRoot, "root", "", "compute-pilot 仓库根（默认向上自动定位）")
	fs.BoolVar(&opts.jsonOutput, "json", false, "输出稳定结构化 JSON")
	if err := fs.Parse(args); err != nil {
		return cleanCLIOptions{}, err
	}
	if fs.NArg() != 0 {
		return cleanCLIOptions{}, errors.New("不接受位置参数")
	}
	return opts, nil
}

func splitCSV(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

type errorPayload struct {
	OK    bool   `json:"ok"`
	Error string `json:"error"`
}

func reportError(jsonOutput bool, stdout, stderr io.Writer, prefix string, failure error) int {
	if jsonOutput {
		if err := writeJSON(stdout, errorPayload{OK: false, Error: failure.Error()}); err != nil {
			_, _ = fmt.Fprintln(stderr, err.Error())
		}
		return 1
	}
	_, _ = fmt.Fprintln(stderr, prefix+"："+failure.Error())
	return 1
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return fmt.Errorf("输出 JSON 失败：%w", err)
	}
	return nil
}

func printList(w io.Writer, presets []engine.Preset, topics []engine.Topic) {
	_, _ = fmt.Fprintln(w, "可用预设（presets）：")
	for _, p := range presets {
		_, _ = fmt.Fprintf(w, "  %s：%s\n", p.Name, p.Description)
	}
	_, _ = fmt.Fprintln(w, "可用主题（topics）：")
	for _, t := range topics {
		_, _ = fmt.Fprintf(w, "  %s [%s]：%s\n", t.Name(), t.Category(), t.Description())
	}
}

func printSeedResult(w io.Writer, res engine.SeedResult) {
	_, _ = fmt.Fprintln(w, "compute-pilot 隔离测试数据铺设完成。")
	_, _ = fmt.Fprintf(w, "目标目录：%s\n", res.Dir)
	_, _ = fmt.Fprintf(w, "服务端版本：%s\n", res.ServerVersion)
	_, _ = fmt.Fprintf(w, "随机种子：%d\n", res.Seed)
	_, _ = fmt.Fprintf(w, "预设：%s\n", res.Preset)
	_, _ = fmt.Fprintf(w, "主题：%s\n", strings.Join(res.Topics, "、"))
	_, _ = fmt.Fprintf(w, "监听地址：%s\n", res.ListenAddr)
	_, _ = fmt.Fprintf(w, "服务端配置：%s\n", res.ServerConfigPath)
	_, _ = fmt.Fprintf(w, "CLI 配置：%s\n", res.CLIConfigPath)
	if res.CatalogPath != "" {
		_, _ = fmt.Fprintf(w, "离线插件目录：%s\n", res.CatalogPath)
	}
	_, _ = fmt.Fprintln(w, "主题报告：")
	for _, rep := range res.Reports {
		_, _ = fmt.Fprintf(w, "  %s：%s\n", rep.Topic, rep.Summary)
	}
}

func printUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, `eucli-testdata：compute-pilot 确定性测试数据生成器

用法：
  eucli-testdata <子命令> [参数]

子命令：
  list    列出全部已注册预设与主题
  seed    向独立隔离目录确定性铺设 compute-pilotd / compute-pilot 数据与配置
  clean   安全清理含合法 .testdata-manifest.json 的受管目录

示例：
  eucli-testdata list --json
  eucli-testdata seed --dir <隔离目录> --preset baseline-ready --json
  eucli-testdata seed --dir <隔离目录> --preset multi-plugin-catalog --json
  eucli-testdata clean --dir <隔离目录> --json`)
}

func printListUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, `用法：
  eucli-testdata list [--json]`)
}

func printSeedUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, `用法：
  eucli-testdata seed --dir <path> [参数]

参数：
  --dir <path>      目标隔离目录（必填；拒绝仓库目录、主目录、CWD 与根目录）
  --preset <name>   预设名称（默认 baseline-ready）
  --topics <a,b>    逗号分隔的额外主题名
  --seed <int64>    确定性随机种子（默认 20261211）
  --listen <addr>   写入配置的默认监听地址（默认 127.0.0.1:8189）
  --root <path>     compute-pilot 仓库根（默认向上自动定位）
  --reset           重建已受管测试数据目录（非受管目录拒绝）
  --json            输出稳定结构化 JSON`)
}

func printCleanUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, `用法：
  eucli-testdata clean --dir <path> [--root <path>] [--json]`)
}
