package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"orbit-console/internal/shared"
)

func generatorTask(root string, step shared.TaskStep) shared.ChangeTask {
	return shared.ChangeTask{
		ID:             21,
		HostID:         3,
		Name:           "generate tree",
		Root:           root,
		MaxFiles:       1000,
		MaxBytes:       1 << 30,
		TimeoutSeconds: 60,
		Steps:          []shared.TaskStep{step},
	}
}

func TestGenerateTreeRecursive(t *testing.T) {
	executor, root := newTestExecutor(t)
	task := generatorTask(root, shared.TaskStep{
		Type:         "generate_tree",
		Path:         "tree",
		Levels:       2,
		DirsPerLevel: 2,
		FilesPerDir:  2,
		MinSize:      "10",
		MaxSize:      "20",
	})
	report := executor.Run(context.Background(), task, "manual")
	if report.Status != "success" {
		t.Fatalf("run failed: %s; logs: %+v", report.Error, report.StepLogs)
	}
	if report.Stats.FilesCreated != 12 {
		t.Fatalf("files_created = %d, want 12", report.Stats.FilesCreated)
	}
	if report.Stats.BytesWritten < 120 || report.Stats.BytesWritten > 240 {
		t.Fatalf("bytes_written = %d, want within [120,240]", report.Stats.BytesWritten)
	}
	if len(report.StepLogs) != 2 {
		t.Fatalf("step logs = %d, want one summary per level", len(report.StepLogs))
	}
	for _, log := range report.StepLogs {
		if log.Type != "generate_tree" || log.Error != "" || log.DryRun {
			t.Fatalf("unexpected step log: %+v", log)
		}
	}

	base := filepath.Join(root, "tree")
	total := 0
	for _, levelDir := range []string{"dir-L1-1", "dir-L1-2"} {
		for _, dir := range []string{
			filepath.Join(base, levelDir),
			filepath.Join(base, levelDir, "dir-L2-1"),
			filepath.Join(base, levelDir, "dir-L2-2"),
		} {
			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatalf("read %s: %v", dir, err)
			}
			files := make([]os.DirEntry, 0, 2)
			for _, entry := range entries {
				if !entry.IsDir() {
					files = append(files, entry)
				}
			}
			if len(files) != 2 {
				t.Fatalf("%s has %d files, want 2", dir, len(files))
			}
			for _, entry := range files {
				info, err := entry.Info()
				if err != nil {
					t.Fatal(err)
				}
				if info.Size() < 10 || info.Size() > 20 {
					t.Fatalf("%s size = %d, want within [10,20]", entry.Name(), info.Size())
				}
				total++
			}
		}
	}
	if total != 12 {
		t.Fatalf("found %d files, want 12", total)
	}
}

func TestGenerateTreeFilesOnlyDryRun(t *testing.T) {
	executor, root := newTestExecutor(t)
	task := generatorTask(root, shared.TaskStep{
		Type:        "generate_tree",
		Path:        "dry/tree",
		FilesPerDir: 3,
		MinSize:     "1KB",
		MaxSize:     "1KB",
	})
	task.DryRun = true
	report := executor.Run(context.Background(), task, "manual")
	if report.Status != "success" {
		t.Fatalf("dry run failed: %s; logs: %+v", report.Error, report.StepLogs)
	}
	if report.Stats.FilesCreated != 3 || report.Stats.BytesWritten != 3*1024 {
		t.Fatalf("dry-run stats = %+v, want 3 files and 3072 bytes", report.Stats)
	}
	if _, err := os.Stat(filepath.Join(root, "dry")); !os.IsNotExist(err) {
		t.Fatalf("dry run created filesystem entries: %v", err)
	}
}

func TestGenerateTreeRespectsMaxFiles(t *testing.T) {
	executor, root := newTestExecutor(t)
	task := generatorTask(root, shared.TaskStep{
		Type:         "generate_tree",
		Path:         "tree",
		Levels:       2,
		DirsPerLevel: 2,
		FilesPerDir:  2,
		MinSize:      "10",
		MaxSize:      "10",
	})
	task.MaxFiles = 5
	report := executor.Run(context.Background(), task, "manual")
	if report.Status != "failed" || !strings.Contains(report.Error, "max_files") {
		t.Fatalf("report = %+v, want max_files failure", report)
	}
	if _, err := os.Stat(filepath.Join(root, "tree")); !os.IsNotExist(err) {
		t.Fatalf("rejected run left files behind: %v", err)
	}
}

func TestGenerateTreeRejectsPathInName(t *testing.T) {
	executor, root := newTestExecutor(t)
	task := generatorTask(root, shared.TaskStep{
		Type:         "generate_tree",
		Path:         "tree",
		Levels:       1,
		DirsPerLevel: 1,
		FilesPerDir:  1,
		DirName:      "bad/name-{index}",
		MinSize:      "1",
		MaxSize:      "1",
	})
	report := executor.Run(context.Background(), task, "manual")
	if report.Status != "failed" || !strings.Contains(report.Error, "dir_name") {
		t.Fatalf("report = %+v, want dir_name validation failure", report)
	}
}
