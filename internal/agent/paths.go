package agent

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// PathGuard confines every filesystem operation to the roots assigned by the
// control service. Existing paths are canonicalized before they are used.
type PathGuard struct {
	mu    sync.RWMutex
	roots []string
}

var ErrPathOutsideRoot = errors.New("path is outside the allowed roots")

func NewPathGuard(roots []string) (*PathGuard, error) {
	if len(roots) == 0 {
		return nil, errors.New("no allowed roots configured")
	}

	guard := &PathGuard{}
	seen := make(map[string]struct{}, len(roots))
	for _, root := range roots {
		if root == "" || strings.IndexByte(root, 0) >= 0 {
			return nil, fmt.Errorf("invalid allowed root %q", root)
		}
		absolute, err := filepath.Abs(root)
		if err != nil {
			return nil, fmt.Errorf("resolve allowed root %q: %w", root, err)
		}
		canonical, err := filepath.EvalSymlinks(absolute)
		if err != nil {
			return nil, fmt.Errorf("resolve allowed root %q: %w", root, err)
		}
		info, err := os.Stat(canonical)
		if err != nil {
			return nil, fmt.Errorf("stat allowed root %q: %w", root, err)
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("allowed root %q is not a directory", root)
		}
		canonical = filepath.Clean(canonical)
		if _, ok := seen[canonical]; ok {
			continue
		}
		seen[canonical] = struct{}{}
		guard.roots = append(guard.roots, canonical)
	}
	return guard, nil
}

func (g *PathGuard) Roots() []string {
	if g == nil {
		return nil
	}
	g.mu.RLock()
	defer g.mu.RUnlock()
	return append([]string(nil), g.roots...)
}

func (g *PathGuard) FirstRoot() string {
	if g == nil {
		return ""
	}
	g.mu.RLock()
	defer g.mu.RUnlock()
	if len(g.roots) == 0 {
		return ""
	}
	return g.roots[0]
}

func (g *PathGuard) ReplaceRoots(roots []string) error {
	updated, err := NewPathGuard(roots)
	if err != nil {
		return err
	}
	g.replaceRoots(updated.roots)
	return nil
}

func (g *PathGuard) replaceRoots(roots []string) {
	g.mu.Lock()
	g.roots = append([]string(nil), roots...)
	g.mu.Unlock()
}

// Resolve resolves a relative path against base. An empty base means the first
// allowed root. Missing leaf paths are permitted, but every existing ancestor
// is resolved and checked, including ancestors of a not-yet-created path.
func (g *PathGuard) Resolve(raw string, base string) (string, error) {
	if g == nil {
		return "", errors.New("path guard is not configured")
	}
	g.mu.RLock()
	roots := append([]string(nil), g.roots...)
	g.mu.RUnlock()
	if len(roots) == 0 {
		return "", errors.New("path guard is not configured")
	}
	if raw == "" || strings.IndexByte(raw, 0) >= 0 {
		return "", errors.New("path is empty or contains a NUL byte")
	}
	if base != "" {
		resolvedBase, err := g.Resolve(base, "")
		if err != nil {
			return "", fmt.Errorf("invalid base path: %w", err)
		}
		base = resolvedBase
	} else {
		base = roots[0]
	}

	candidate := raw
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(base, candidate)
	}
	candidate, err := filepath.Abs(candidate)
	if err != nil {
		return "", fmt.Errorf("make path absolute: %w", err)
	}
	candidate = filepath.Clean(candidate)
	resolved, err := resolveWithMissingAncestors(candidate)
	if err != nil {
		return "", fmt.Errorf("resolve path %q: %w", raw, err)
	}
	if !containsRoots(resolved, roots) {
		return "", fmt.Errorf("%w: %q", ErrPathOutsideRoot, raw)
	}
	return resolved, nil
}

// ResolveNoFollowFinal resolves and checks the parent but deliberately leaves
// the final component unresolved. It is used by rename/delete, where operating
// on a symlink itself is safe and must not delete or rename its target.
func (g *PathGuard) ResolveNoFollowFinal(raw string, base string) (string, error) {
	if g == nil {
		return "", errors.New("path guard is not configured")
	}
	g.mu.RLock()
	roots := append([]string(nil), g.roots...)
	g.mu.RUnlock()
	if len(roots) == 0 {
		return "", errors.New("path guard is not configured")
	}
	if raw == "" || strings.IndexByte(raw, 0) >= 0 {
		return "", errors.New("path is empty or contains a NUL byte")
	}
	resolvedBase := roots[0]
	if base != "" {
		var err error
		resolvedBase, err = g.Resolve(base, "")
		if err != nil {
			return "", fmt.Errorf("invalid base path: %w", err)
		}
	}
	candidate := raw
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(resolvedBase, candidate)
	}
	var err error
	candidate, err = filepath.Abs(candidate)
	if err != nil {
		return "", fmt.Errorf("make path absolute: %w", err)
	}
	candidate = filepath.Clean(candidate)
	parent, err := filepath.EvalSymlinks(filepath.Dir(candidate))
	if err != nil {
		return "", fmt.Errorf("resolve parent of %q: %w", raw, err)
	}
	candidate = filepath.Join(parent, filepath.Base(candidate))
	if !containsRoots(candidate, roots) {
		return "", fmt.Errorf("%w: %q", ErrPathOutsideRoot, raw)
	}
	return candidate, nil
}

func containsRoots(candidate string, roots []string) bool {
	for _, root := range roots {
		relative, err := filepath.Rel(root, candidate)
		if err != nil || filepath.IsAbs(relative) {
			continue
		}
		if relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func (g *PathGuard) IsRoot(path string) bool {
	if g == nil {
		return false
	}
	g.mu.RLock()
	defer g.mu.RUnlock()
	clean := filepath.Clean(path)
	for _, root := range g.roots {
		if clean == root {
			return true
		}
	}
	return false
}

func resolveWithMissingAncestors(path string) (string, error) {
	current := filepath.Clean(path)
	var missing []string
	for {
		resolved, err := filepath.EvalSymlinks(current)
		if err == nil {
			for i := len(missing) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, missing[i])
			}
			return filepath.Clean(resolved), nil
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", err
		}
		missing = append(missing, filepath.Base(current))
		current = parent
	}
}
