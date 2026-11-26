package agent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"orbit-console/internal/shared"
)

func newTestExecutor(t *testing.T, roots ...string) (*Executor, string) {
	t.Helper()
	if len(roots) == 0 {
		roots = []string{t.TempDir()}
	}
	guard, err := NewPathGuard(roots)
	if err != nil {
		t.Fatal(err)
	}
	return NewExecutor(guard), roots[0]
}

func TestExecutorTaskStepsAndStats(t *testing.T) {
	executor, root := newTestExecutor(t)
	if err := os.Mkdir(filepath.Join(root, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "data", "delete-me.txt"), []byte("delete"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "data", "keep.txt"), []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}

	task := shared.ChangeTask{
		ID:     11,
		HostID: 7,
		Name:   "all steps",
		Root:   root,
		Steps: []shared.TaskStep{
			{Type: "create_file", Path: "data/file.txt", Content: "a"},
			{Type: "append_file", Path: "data/file.txt", Content: "b", Repeat: 3},
			{Type: "overwrite_file", Path: "data/overwrite.txt", Content: "x", Repeat: 2},
			{Type: "create_dir", Path: "new/nested"},
			{Type: "rename_file", Path: "data/file.txt", Destination: "new/nested/moved.txt"},
			{Type: "delete_files", Path: "data", Pattern: "delete-*.txt"},
		},
	}
	report := executor.Run(context.Background(), task, "manual")
	if report.Status != "success" {
		t.Fatalf("run failed: %s; logs: %+v", report.Error, report.StepLogs)
	}
	if report.RunID == "" || report.HostID != 7 || report.TaskID != 11 || report.FinishedAt == nil {
		t.Fatalf("incomplete report: %+v", report)
	}
	wantStats := shared.RunStats{FilesCreated: 2, FilesModified: 2, FilesDeleted: 1, BytesWritten: 6}
	if report.Stats != wantStats {
		t.Fatalf("stats = %+v, want %+v", report.Stats, wantStats)
	}
	if len(report.StepLogs) != 6 {
		t.Fatalf("step logs = %d, want 6", len(report.StepLogs))
	}
	for index, log := range report.StepLogs {
		if log.Step != index+1 || log.Error != "" {
			t.Fatalf("unexpected step log %d: %+v", index, log)
		}
	}
	assertFileContents(t, filepath.Join(root, "new", "nested", "moved.txt"), "abbb")
	assertFileContents(t, filepath.Join(root, "data", "overwrite.txt"), "xx")
	assertFileContents(t, filepath.Join(root, "data", "keep.txt"), "keep")
	if _, err := os.Stat(filepath.Join(root, "data", "delete-me.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("deleted file still exists: %v", err)
	}
}

func TestExecutorTemplates(t *testing.T) {
	executor, root := newTestExecutor(t)
	task := shared.ChangeTask{
		Root: root,
		Steps: []shared.TaskStep{{
			Type:    "create_file",
			Path:    "templates/{{hostname}}-{{random}}.txt",
			Content: "{{timestamp}}|{{random}}|{{hostname}}",
		}},
	}
	report := executor.Run(context.Background(), task, "manual")
	if report.Status != "success" {
		t.Fatal(report.Error)
	}
	entries, err := os.ReadDir(filepath.Join(root, "templates"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("generated entries = %d, want 1", len(entries))
	}
	if strings.Contains(entries[0].Name(), "{{") || !strings.Contains(entries[0].Name(), executor.hostname) {
		t.Fatalf("path template was not expanded: %q", entries[0].Name())
	}
	contents, err := os.ReadFile(filepath.Join(root, "templates", entries[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	text := string(contents)
	if strings.Contains(text, "{{") || !strings.Contains(text, executor.hostname) || !strings.Contains(text, "T") {
		t.Fatalf("content template was not expanded: %q", text)
	}
}

func TestExecutorGeneratedFilesAndRandomSizes(t *testing.T) {
	executor, root := newTestExecutor(t)
	task := shared.ChangeTask{
		Root: root,
		Steps: []shared.TaskStep{{
			Type:     "create_file",
			Path:     "generated",
			Prefix:   "pre-",
			Suffix:   ".bin",
			Count:    3,
			Encoding: "random",
			MinSize:  "4",
			MaxSize:  "4",
		}},
	}
	report := executor.Run(context.Background(), task, "scheduled")
	if report.Status != "success" {
		t.Fatal(report.Error)
	}
	if report.Stats.FilesCreated != 3 || report.Stats.BytesWritten != 12 {
		t.Fatalf("unexpected stats: %+v", report.Stats)
	}
	entries, err := os.ReadDir(filepath.Join(root, "generated"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 {
		t.Fatalf("entries = %d, want 3", len(entries))
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), "pre-") || !strings.HasSuffix(entry.Name(), ".bin") {
			t.Fatalf("unexpected generated name %q", entry.Name())
		}
		info, err := entry.Info()
		if err != nil {
			t.Fatal(err)
		}
		if info.Size() != 4 {
			t.Fatalf("size of %s = %d, want 4", entry.Name(), info.Size())
		}
	}
}

func TestExecutorDryRunDoesNotMutateFiles(t *testing.T) {
	executor, root := newTestExecutor(t)
	if err := os.WriteFile(filepath.Join(root, "existing.txt"), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "delete.txt"), []byte("delete"), 0o600); err != nil {
		t.Fatal(err)
	}
	task := shared.ChangeTask{
		Root:   root,
		DryRun: true,
		Steps: []shared.TaskStep{
			{Type: "create_file", Path: "new/file.txt", Content: "abc"},
			{Type: "append_file", Path: "existing.txt", Content: "x"},
			{Type: "create_dir", Path: "new/directory"},
			{Type: "delete_files", Path: ".", Pattern: "delete.txt"},
		},
	}
	report := executor.Run(context.Background(), task, "manual")
	if report.Status != "success" {
		t.Fatal(report.Error)
	}
	want := shared.RunStats{FilesCreated: 1, FilesModified: 1, FilesDeleted: 1, BytesWritten: 4}
	if report.Stats != want {
		t.Fatalf("dry-run stats = %+v, want %+v", report.Stats, want)
	}
	for _, log := range report.StepLogs {
		if !log.DryRun {
			t.Fatalf("dry-run flag missing from log: %+v", log)
		}
	}
	assertFileContents(t, filepath.Join(root, "existing.txt"), "old")
	if _, err := os.Stat(filepath.Join(root, "new")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("dry-run created a path: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "delete.txt")); err != nil {
		t.Fatalf("dry-run deleted a file: %v", err)
	}
}

func TestExecutorLimitsAndErrorPolicy(t *testing.T) {
	t.Run("max files", func(t *testing.T) {
		executor, root := newTestExecutor(t)
		task := shared.ChangeTask{Root: root, MaxFiles: 1, Steps: []shared.TaskStep{
			{Type: "create_file", Path: "one", Content: "1"},
			{Type: "create_file", Path: "two", Content: "2"},
		}}
		report := executor.Run(context.Background(), task, "manual")
		if report.Status != "failed" || !strings.Contains(report.Error, ErrMaxFiles.Error()) {
			t.Fatalf("unexpected report: %+v", report)
		}
		assertFileContents(t, filepath.Join(root, "one"), "1")
		if _, err := os.Stat(filepath.Join(root, "two")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("second file should not exist: %v", err)
		}
	})

	t.Run("max bytes", func(t *testing.T) {
		executor, root := newTestExecutor(t)
		task := shared.ChangeTask{Root: root, MaxBytes: 3, Steps: []shared.TaskStep{
			{Type: "create_file", Path: "too-large", Content: "1234"},
		}}
		report := executor.Run(context.Background(), task, "manual")
		if report.Status != "failed" || !strings.Contains(report.Error, ErrMaxBytes.Error()) {
			t.Fatalf("unexpected report: %+v", report)
		}
		if _, err := os.Stat(filepath.Join(root, "too-large")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("over-limit file should not exist: %v", err)
		}
	})

	t.Run("stop on error", func(t *testing.T) {
		executor, root := newTestExecutor(t)
		task := shared.ChangeTask{Root: root, StopOnError: true, Steps: []shared.TaskStep{
			{Type: "not-supported"},
			{Type: "create_file", Path: "later", Content: "x"},
		}}
		report := executor.Run(context.Background(), task, "manual")
		if report.Status != "failed" {
			t.Fatal("expected failure")
		}
		if _, err := os.Stat(filepath.Join(root, "later")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("later step should not run: %v", err)
		}
	})

	t.Run("continue on error", func(t *testing.T) {
		executor, root := newTestExecutor(t)
		task := shared.ChangeTask{Root: root, Steps: []shared.TaskStep{
			{Type: "not-supported"},
			{Type: "create_file", Path: "later", Content: "x"},
		}}
		report := executor.Run(context.Background(), task, "manual")
		if report.Status != "failed" {
			t.Fatal("expected overall failure")
		}
		assertFileContents(t, filepath.Join(root, "later"), "x")
	})

	t.Run("cancelled context", func(t *testing.T) {
		executor, root := newTestExecutor(t)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		task := shared.ChangeTask{Root: root, Steps: []shared.TaskStep{{Type: "create_file", Path: "never", Content: "x"}}}
		report := executor.Run(ctx, task, "manual")
		if report.Status != "failed" || report.FinishedAt == nil {
			t.Fatalf("unexpected cancelled report: %+v", report)
		}
		if _, err := os.Stat(filepath.Join(root, "never")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("cancelled task created a file: %v", err)
		}
	})
}

func TestExecutorRejectsPathAndSymlinkEscapes(t *testing.T) {
	executor, root := newTestExecutor(t)
	outside := t.TempDir()
	victim := filepath.Join(outside, "victim.txt")
	if err := os.WriteFile(victim, []byte("safe"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Skipf("symlinks are unavailable: %v", err)
	}

	task := shared.ChangeTask{Root: root, Steps: []shared.TaskStep{
		{Type: "create_file", Path: filepath.Join("link", "new.txt"), Content: "bad"},
		{Type: "append_file", Path: filepath.Join("link", "victim.txt"), Content: "bad"},
	}}
	report := executor.Run(context.Background(), task, "manual")
	if report.Status != "failed" {
		t.Fatalf("expected symlink escape failure: %+v", report)
	}
	assertFileContents(t, victim, "safe")
	if _, err := os.Stat(filepath.Join(outside, "new.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("outside file was created: %v", err)
	}

	traversal := shared.ChangeTask{Root: root, Steps: []shared.TaskStep{{Type: "create_file", Path: "../escape", Content: "bad"}}}
	if report := executor.Run(context.Background(), traversal, "manual"); report.Status != "failed" {
		t.Fatalf("expected traversal failure: %+v", report)
	}
}

func TestExecutorDeleteFilesAgeAndPattern(t *testing.T) {
	executor, root := newTestExecutor(t)
	oldPath := filepath.Join(root, "old.tmp")
	freshPath := filepath.Join(root, "fresh.tmp")
	keepPath := filepath.Join(root, "keep.txt")
	for _, path := range []string{oldPath, freshPath, keepPath} {
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(oldPath, old, old); err != nil {
		t.Fatal(err)
	}
	task := shared.ChangeTask{Root: root, Steps: []shared.TaskStep{{
		Type: "delete_files", Path: ".", Pattern: "*.tmp", OlderThan: "24h",
	}}}
	report := executor.Run(context.Background(), task, "manual")
	if report.Status != "success" || report.Stats.FilesDeleted != 1 {
		t.Fatalf("unexpected report: %+v", report)
	}
	if _, err := os.Stat(oldPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("old file was not deleted: %v", err)
	}
	for _, path := range []string{freshPath, keepPath} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("unexpected deletion of %s: %v", path, err)
		}
	}
}

func TestExecutorValidatesSizeRanges(t *testing.T) {
	executor, root := newTestExecutor(t)
	task := shared.ChangeTask{Root: root, Steps: []shared.TaskStep{
		{Type: "create_file", Path: "text", Content: "abc", MinSize: "4"},
		{Type: "create_file", Path: "random", Encoding: "random", MinSize: "8"},
	}}
	report := executor.Run(context.Background(), task, "manual")
	if report.Status != "failed" {
		t.Fatalf("expected text size validation to fail: %+v", report)
	}
	if _, err := os.Stat(filepath.Join(root, "text")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("invalid text file exists: %v", err)
	}
	info, err := os.Stat(filepath.Join(root, "random"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() != 8 {
		t.Fatalf("random size = %d, want 8", info.Size())
	}
}

func assertFileContents(t *testing.T, path string, want string) {
	t.Helper()
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(contents) != want {
		t.Fatalf("%s contains %q, want %q", path, contents, want)
	}
}
