package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

const (
	repoSentinelGoMod   = "go.mod"
	repoSentinelRelease = "cmd/compute-pilot/release.json"
)

// FindRepoRoot walks upward from start until a directory containing both go.mod
// and cmd/compute-pilot/release.json is located.
func FindRepoRoot(start string) (string, error) {
	begin := strings.TrimSpace(start)
	if begin == "" {
		begin = "."
	}
	resolved, err := resolveExistingPath(begin)
	if err != nil {
		return "", fmt.Errorf("解析起始目录失败：%w", err)
	}
	if info, statErr := os.Stat(resolved); statErr == nil && !info.IsDir() {
		resolved = filepath.Dir(resolved)
	}
	current := resolved
	for {
		if hasRepoSentinels(current) {
			return current, nil
		}
		parent := filepath.Dir(current)
		if parent == current {
			break
		}
		current = parent
	}
	return "", fmt.Errorf("未能从 %s 向上定位 compute-pilot 仓库根（缺少 %s 与 %s）", resolved, repoSentinelGoMod, repoSentinelRelease)
}

// ResolveRepoRoot validates an explicit repo root or auto-discovers it upward from CWD.
func ResolveRepoRoot(rawRoot string) (string, error) {
	root := strings.TrimSpace(rawRoot)
	if root == "" {
		return FindRepoRoot("")
	}
	resolved, err := resolveExistingPath(root)
	if err != nil {
		return "", fmt.Errorf("解析仓库根目录失败：%w", err)
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", fmt.Errorf("仓库根目录不可访问：%w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("仓库根目录不是目录：%s", resolved)
	}
	if !hasRepoSentinels(resolved) {
		return "", fmt.Errorf("仓库根目录缺少必需标识文件（%s、%s）：%s", repoSentinelGoMod, repoSentinelRelease, resolved)
	}
	return resolved, nil
}

// LoadServerVersion reads the authoritative server/CLI version from cmd/compute-pilot/release.json.
func LoadServerVersion(repoRoot string) (string, error) {
	root := strings.TrimSpace(repoRoot)
	if root == "" {
		return "", errors.New("仓库根目录不能为空")
	}
	releasePath := filepath.Join(root, filepath.FromSlash(repoSentinelRelease))
	raw, err := os.ReadFile(releasePath)
	if err != nil {
		return "", fmt.Errorf("读取版本事实文件失败：%w", err)
	}
	var payload struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return "", fmt.Errorf("解析版本事实文件失败：%w", err)
	}
	version := strings.TrimSpace(payload.Version)
	if !isStrictSemVer(version) {
		return "", fmt.Errorf("版本事实文件中的 version 无效：%q（%s）", version, releasePath)
	}
	return version, nil
}

// ResolveSafeDir normalizes rawDir (resolving existing-prefix symlinks) and enforces
// strict safety guards so neither seed nor clean can ever touch filesystem roots,
// user home, CWD, or the compute-pilot repository (inside or ancestor).
func ResolveSafeDir(rawDir, repoRoot string) (string, error) {
	dir := strings.TrimSpace(rawDir)
	if dir == "" {
		return "", errors.New("目标目录不能为空")
	}
	resolved, err := resolveExistingPath(dir)
	if err != nil {
		return "", fmt.Errorf("解析目标目录失败：%w", err)
	}
	if isFilesystemRoot(resolved) {
		return "", fmt.Errorf("拒绝使用文件系统根目录作为目标目录：%s", resolved)
	}
	if err := rejectSpecialDir(resolved, os.UserHomeDir, "当前用户主目录"); err != nil {
		return "", err
	}
	if err := rejectSpecialDir(resolved, os.Getwd, "当前工作目录"); err != nil {
		return "", err
	}
	if err := rejectRepoOverlap(resolved, repoRoot); err != nil {
		return "", err
	}
	return resolved, nil
}

// FileURL converts an absolute local filesystem path into a cross-platform file:// URL
// compatible with compute-pilot/internal/store's decodeFileURL.
func FileURL(absPath string) string {
	slash := filepath.ToSlash(filepath.Clean(absPath))
	if !strings.HasPrefix(slash, "/") {
		slash = "/" + slash
	}
	u := &url.URL{
		Scheme: "file",
		Path:   slash,
	}
	return u.String()
}

func hasRepoSentinels(dir string) bool {
	for _, rel := range []string{repoSentinelGoMod, repoSentinelRelease} {
		info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil || info.IsDir() {
			return false
		}
	}
	return true
}

func isStrictSemVer(v string) bool {
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return false
	}
	for _, part := range parts {
		if part == "" {
			return false
		}
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return false
		}
	}
	return true
}

func rejectSpecialDir(resolved string, lookup func() (string, error), label string) error {
	special, err := lookup()
	if err != nil {
		return fmt.Errorf("获取%s失败：%w", label, err)
	}
	if strings.TrimSpace(special) == "" {
		return nil
	}
	specialResolved, resolveErr := resolveExistingPath(special)
	if resolveErr != nil {
		return fmt.Errorf("解析%s失败：%w", label, resolveErr)
	}
	if samePath(resolved, specialResolved) {
		return fmt.Errorf("拒绝使用%s作为目标目录：%s", label, resolved)
	}
	return nil
}

func rejectRepoOverlap(resolved, repoRoot string) error {
	root := strings.TrimSpace(repoRoot)
	if root == "" {
		return nil
	}
	rootResolved, err := resolveExistingPath(root)
	if err != nil {
		return fmt.Errorf("解析仓库根目录失败：%w", err)
	}
	if isWithin(resolved, rootResolved) {
		return fmt.Errorf("目标目录不能是 compute-pilot 仓库根目录或其内部路径：%s", resolved)
	}
	if isWithin(rootResolved, resolved) {
		return fmt.Errorf("目标目录不能是 compute-pilot 仓库根目录的上级目录：%s", resolved)
	}
	return nil
}

func resolveExistingPath(rawPath string) (string, error) {
	abs, err := filepath.Abs(rawPath)
	if err != nil {
		return "", err
	}
	return resolveSymlinks(filepath.Clean(abs))
}

func resolveSymlinks(absPath string) (string, error) {
	current := absPath
	suffix := make([]string, 0, 4)
	for {
		resolved, err := filepath.EvalSymlinks(current)
		if err == nil {
			for i := len(suffix) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, suffix[i])
			}
			return filepath.Clean(resolved), nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(current)
		if parent == current {
			return filepath.Clean(absPath), nil
		}
		suffix = append(suffix, filepath.Base(current))
		current = parent
	}
}

func isFilesystemRoot(p string) bool {
	cleaned := filepath.Clean(p)
	return filepath.Dir(cleaned) == cleaned
}

func normalizeComparePath(p string) string {
	cleaned := filepath.Clean(p)
	if runtime.GOOS == "windows" {
		return strings.ToLower(cleaned)
	}
	return cleaned
}

func samePath(left, right string) bool {
	rel, err := filepath.Rel(normalizeComparePath(left), normalizeComparePath(right))
	return err == nil && rel == "."
}

func isWithin(candidate, parent string) bool {
	rel, err := filepath.Rel(normalizeComparePath(parent), normalizeComparePath(candidate))
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
