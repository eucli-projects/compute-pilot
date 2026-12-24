package engine

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestResolveRepoRootAndLoadServerVersion(t *testing.T) {
	root, err := FindRepoRoot(".")
	if err != nil {
		t.Fatalf("FindRepoRoot failed: %v", err)
	}
	resolved, err := ResolveRepoRoot(root)
	if err != nil {
		t.Fatalf("ResolveRepoRoot failed: %v", err)
	}
	if !samePath(root, resolved) {
		t.Fatalf("expected same repo root, got %q vs %q", root, resolved)
	}
	ver, err := LoadServerVersion(resolved)
	if err != nil {
		t.Fatalf("LoadServerVersion failed: %v", err)
	}
	if !isStrictSemVer(ver) {
		t.Fatalf("expected semver, got %q", ver)
	}
}

func TestResolveSafeDirGuards(t *testing.T) {
	fakeBase := t.TempDir()
	fakeRepo := filepath.Join(fakeBase, "repo")
	if err := os.MkdirAll(filepath.Join(fakeRepo, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Safe external directory should pass.
	safeDir := filepath.Join(t.TempDir(), "isolated-data")
	got, err := ResolveSafeDir(safeDir, fakeRepo)
	if err != nil {
		t.Fatalf("expected safe temp dir to pass, got error: %v", err)
	}
	if got == "" {
		t.Fatalf("expected resolved non-empty path")
	}

	// Repository root, inside repo, and parent of repo must all be rejected.
	for _, forbidden := range []string{
		"",
		fakeRepo,
		filepath.Join(fakeRepo, "nested"),
		filepath.Join(fakeRepo, "future-child"),
		fakeBase,
	} {
		if _, err := ResolveSafeDir(forbidden, fakeRepo); err == nil {
			t.Fatalf("expected ResolveSafeDir(%q) to fail", forbidden)
		}
	}

	// Current working directory and user home must be rejected.
	if cwd, err := os.Getwd(); err == nil {
		if _, err := ResolveSafeDir(cwd, fakeRepo); err == nil {
			t.Fatalf("expected CWD to be rejected")
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		if _, err := ResolveSafeDir(home, fakeRepo); err == nil {
			t.Fatalf("expected user home to be rejected")
		}
	}

	// Filesystem root must be rejected.
	fsRoot := "/"
	if runtime.GOOS == "windows" {
		fsRoot = filepath.VolumeName(fakeBase) + `\`
	}
	if _, err := ResolveSafeDir(fsRoot, fakeRepo); err == nil {
		t.Fatalf("expected filesystem root %q to be rejected", fsRoot)
	}
}

func TestFileURLFormat(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "store", "catalog.json")
	u := FileURL(p)
	if !strings.HasPrefix(u, "file:///") {
		t.Fatalf("expected file:/// prefix, got %q", u)
	}
	if !strings.HasSuffix(u, "/store/catalog.json") {
		t.Fatalf("unexpected FileURL suffix: %q", u)
	}
}
