package agent

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPathGuardResolveAndContainment(t *testing.T) {
	root := t.TempDir()
	base := filepath.Join(root, "base")
	if err := os.Mkdir(base, 0o755); err != nil {
		t.Fatal(err)
	}
	guard, err := NewPathGuard([]string{root})
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		path string
		base string
		want string
	}{
		{name: "relative to first root", path: "file.txt", want: filepath.Join(root, "file.txt")},
		{name: "clean traversal inside root", path: "base/../file.txt", want: filepath.Join(root, "file.txt")},
		{name: "relative to task root", path: "child/file.txt", base: "base", want: filepath.Join(base, "child", "file.txt")},
		{name: "missing ancestors", path: "one/two/file.txt", want: filepath.Join(root, "one", "two", "file.txt")},
		{name: "absolute inside root", path: filepath.Join(base, "file.txt"), want: filepath.Join(base, "file.txt")},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := guard.Resolve(test.path, test.base)
			if err != nil {
				t.Fatal(err)
			}
			if got != test.want {
				t.Fatalf("Resolve(%q, %q) = %q, want %q", test.path, test.base, got, test.want)
			}
		})
	}

	outside := filepath.Join(t.TempDir(), "outside.txt")
	for _, path := range []string{
		"../outside.txt",
		outside,
	} {
		if _, err := guard.Resolve(path, ""); !errors.Is(err, ErrPathOutsideRoot) {
			t.Fatalf("Resolve(%q) error = %v, want ErrPathOutsideRoot", path, err)
		}
	}
	if _, err := guard.Resolve("file.txt", "../"); !errors.Is(err, ErrPathOutsideRoot) {
		t.Fatalf("outside base error = %v, want ErrPathOutsideRoot", err)
	}
	if _, err := guard.Resolve("bad\x00path", ""); err == nil {
		t.Fatal("expected NUL path to be rejected")
	}
}

func TestPathGuardRejectsSiblingPrefixEscape(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "root")
	sibling := root + "-other"
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(sibling, 0o755); err != nil {
		t.Fatal(err)
	}
	guard, err := NewPathGuard([]string{root})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := guard.Resolve(filepath.Join(sibling, "file"), ""); !errors.Is(err, ErrPathOutsideRoot) {
		t.Fatalf("sibling prefix error = %v, want ErrPathOutsideRoot", err)
	}
}

func TestPathGuardSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	link := filepath.Join(root, "link")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlinks are unavailable: %v", err)
	}
	guard, err := NewPathGuard([]string{root})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := guard.Resolve(filepath.Join("link", "new.txt"), ""); !errors.Is(err, ErrPathOutsideRoot) {
		t.Fatalf("symlink escape error = %v, want ErrPathOutsideRoot", err)
	}
	if _, err := guard.Resolve("link", ""); !errors.Is(err, ErrPathOutsideRoot) {
		t.Fatalf("symlink root error = %v, want ErrPathOutsideRoot", err)
	}

	// Renaming or deleting the link itself does not follow it and is safe.
	resolved, err := guard.ResolveNoFollowFinal("link", "")
	if err != nil {
		t.Fatal(err)
	}
	if resolved != link {
		t.Fatalf("ResolveNoFollowFinal = %q, want %q", resolved, link)
	}
	if _, err := guard.ResolveNoFollowFinal(filepath.Join("link", "victim.txt"), ""); !errors.Is(err, ErrPathOutsideRoot) {
		t.Fatalf("symlink parent error = %v, want ErrPathOutsideRoot", err)
	}
}

func TestPathGuardAllowsSymlinkThatStaysInsideRoot(t *testing.T) {
	root := t.TempDir()
	realDirectory := filepath.Join(root, "real")
	if err := os.Mkdir(realDirectory, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realDirectory, filepath.Join(root, "alias")); err != nil {
		t.Skipf("symlinks are unavailable: %v", err)
	}
	guard, err := NewPathGuard([]string{root})
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := guard.Resolve(filepath.Join("alias", "file.txt"), "")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(realDirectory, "file.txt"); resolved != want {
		t.Fatalf("resolved = %q, want %q", resolved, want)
	}
}

func TestPathGuardReplacesAllowedRoots(t *testing.T) {
	first := t.TempDir()
	second := t.TempDir()
	guard, err := NewPathGuard([]string{first})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := guard.Resolve("file.txt", ""); err != nil {
		t.Fatal(err)
	}
	if err := guard.ReplaceRoots([]string{second}); err != nil {
		t.Fatal(err)
	}
	if _, err := guard.Resolve(filepath.Join(first, "file.txt"), ""); !errors.Is(err, ErrPathOutsideRoot) {
		t.Fatalf("old root error = %v, want ErrPathOutsideRoot", err)
	}
	resolved, err := guard.Resolve("file.txt", "")
	if err != nil || resolved != filepath.Join(second, "file.txt") {
		t.Fatalf("new root resolution = %q, %v", resolved, err)
	}
	if err := guard.ReplaceRoots([]string{filepath.Join(first, "missing")}); err == nil {
		t.Fatal("expected invalid replacement roots to fail")
	}
	if guard.FirstRoot() != second {
		t.Fatalf("failed replacement changed active root to %q", guard.FirstRoot())
	}
}

func TestNewPathGuardValidation(t *testing.T) {
	if _, err := NewPathGuard(nil); err == nil {
		t.Fatal("expected empty roots to fail")
	}
	if _, err := NewPathGuard([]string{filepath.Join(t.TempDir(), "missing")}); err == nil {
		t.Fatal("expected missing root to fail")
	}
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewPathGuard([]string{file}); err == nil {
		t.Fatal("expected a file root to fail")
	}
}
