// Command verify-inst-server is the cross-platform, zero-external-dependency real-instance
// verification atom for compute-pilotd and compute-pilot.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const defaultRunTimeout = 3 * time.Minute

func main() {
	os.Exit(runCLI(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}

func runCLI(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("verify-inst-server", flag.ContinueOnError)
	fs.SetOutput(stderr)
	rootFlag := fs.String("root", ".", "compute-pilot 仓库根目录路径")
	keepTempFlag := fs.Bool("keep-temp", false, "保留临时隔离会话目录以便排障（默认结束后自动删除）")
	timeoutFlag := fs.Duration("timeout", defaultRunTimeout, "单次全链路实机验证超时上限")
	fs.Usage = func() {
		_, _ = fmt.Fprintln(stderr, "用法：verify-inst-server [-root <repoRoot>] [-timeout <duration>] [-keep-temp]")
	}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		_, _ = fmt.Fprintln(stderr, "[verify-inst-server] 不接受位置参数")
		return 2
	}
	if *timeoutFlag <= 0 {
		_, _ = fmt.Fprintln(stderr, "[verify-inst-server] -timeout 必须大于 0")
		return 2
	}

	repoRoot, err := resolveRepoRoot(*rootFlag)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "[verify-inst-server] %v\n", err)
		return 2
	}

	runCtx, cancel := context.WithTimeout(ctx, *timeoutFlag)
	defer cancel()

	v := newVerifier(repoRoot, *keepTempFlag, stdout)
	if err := v.Run(runCtx); err != nil {
		_, _ = fmt.Fprintf(stderr, "[verify-inst-server] FAIL：%v\n", err)
		return 1
	}
	return 0
}

func resolveRepoRoot(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		trimmed = "."
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return "", fmt.Errorf("解析仓库根目录失败：%w", err)
	}
	sentinels := []string{
		"go.mod",
		filepath.Join("cmd", "compute-pilotd", "main.go"),
		filepath.Join("cmd", "compute-pilot", "main.go"),
		filepath.Join("cmd", "compute-pilot", "release.json"),
	}
	for _, rel := range sentinels {
		info, statErr := os.Stat(filepath.Join(abs, rel))
		if statErr != nil || info.IsDir() {
			return "", fmt.Errorf("目录 %s 不是有效的 compute-pilot 仓库根（缺少 %s）", abs, rel)
		}
	}
	return abs, nil
}
