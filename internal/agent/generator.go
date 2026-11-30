package agent

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"orbit-console/internal/shared"
)

const (
	defaultGeneratorDirPattern  = "dir-L{level}-{index}"
	defaultGeneratorFilePattern = "file-{index}.bin"
)

// generateTree creates a recursive directory tree and fills every generated
// directory with random-size files. Counts are checked against the task limits
// before anything is written so a rejected run leaves the filesystem untouched.
func (s *executionState) generateTree(ctx context.Context, step shared.TaskStep, stepNumber int) error {
	if step.Path == "" {
		return errors.New("path is required")
	}
	dirsPerLevel := step.DirsPerLevel
	filesPerDir := step.FilesPerDir
	if dirsPerLevel < 0 || filesPerDir < 0 {
		return errors.New("dirs_per_level and files_per_dir must not be negative")
	}
	if dirsPerLevel == 0 && filesPerDir == 0 {
		return errors.New("dirs_per_level or files_per_dir must be positive")
	}
	levels := step.Levels
	if levels <= 0 || dirsPerLevel == 0 {
		levels = 1
	}
	dirPattern := step.DirName
	if dirPattern == "" {
		dirPattern = defaultGeneratorDirPattern
	}
	filePattern := step.FileName
	if filePattern == "" {
		filePattern = defaultGeneratorFilePattern
	}
	if dirsPerLevel > 0 {
		if err := validateGeneratedName(expandGeneratedName(dirPattern, 1, 1)); err != nil {
			return fmt.Errorf("invalid dir_name: %w", err)
		}
	}
	if filesPerDir > 0 {
		if err := validateGeneratedName(expandGeneratedName(filePattern, 1, 1)); err != nil {
			return fmt.Errorf("invalid file_name: %w", err)
		}
	}

	minimum, maximum, err := generatorSizeRange(step)
	if err != nil {
		return err
	}

	_, filesTotal, err := generatorTotals(levels, dirsPerLevel, filesPerDir)
	if err != nil {
		return err
	}
	if s.task.MaxFiles > 0 && filesTotal > s.remainingFiles() {
		return ErrMaxFiles
	}
	maxTotalBytes, err := multiplySize(filesTotal, maximum)
	if err != nil {
		return err
	}
	if s.task.MaxBytes > 0 && maxTotalBytes > s.task.MaxBytes-s.report.Stats.BytesWritten {
		return fmt.Errorf("%w: the size range can need up to %d bytes", ErrMaxBytes, maxTotalBytes)
	}

	base, err := s.executor.guard.Resolve(step.Path, s.root)
	if err != nil {
		return err
	}
	if !s.task.DryRun {
		if err := os.MkdirAll(base, 0o755); err != nil {
			return err
		}
		base, err = s.executor.guard.Resolve(step.Path, s.root)
		if err != nil {
			return err
		}
	}

	parents := []string{base}
	for level := 1; level <= levels; level++ {
		var levelBytes int64
		createdDirs := 0
		nextParents := make([]string, 0)
		for _, parent := range parents {
			dirs := []string{parent}
			if dirsPerLevel > 0 {
				dirs = dirs[:0]
				for index := 1; index <= dirsPerLevel; index++ {
					name := expandGeneratedName(dirPattern, level, index)
					if err := validateGeneratedName(name); err != nil {
						return fmt.Errorf("invalid dir_name: %w", err)
					}
					dirPath := filepath.Join(parent, name)
					if !s.task.DryRun {
						if err := os.MkdirAll(dirPath, 0o755); err != nil {
							return fmt.Errorf("create directory %q: %w", dirPath, err)
						}
					}
					resolved, err := s.executor.guard.Resolve(dirPath, s.root)
					if err != nil {
						return err
					}
					dirs = append(dirs, resolved)
					createdDirs++
				}
			}
			nextParents = append(nextParents, dirs...)
			for _, dir := range dirs {
				for index := 1; index <= filesPerDir; index++ {
					if err := ctx.Err(); err != nil {
						return err
					}
					name := expandGeneratedName(filePattern, level, index)
					if err := validateGeneratedName(name); err != nil {
						return fmt.Errorf("invalid file_name: %w", err)
					}
					size, err := generatorFileSize(minimum, maximum)
					if err != nil {
						return err
					}
					if s.task.MaxBytes > 0 && size > s.task.MaxBytes-s.report.Stats.BytesWritten {
						return ErrMaxBytes
					}
					if err := s.writeGeneratedFile(ctx, filepath.Join(dir, name), size); err != nil {
						return err
					}
					levelBytes += size
				}
			}
		}
		s.log(stepNumber, "generate_tree", fmt.Sprintf("level %d: %d dirs, %d files", level, createdDirs, createdDirs*filesPerDir), base, levelBytes, nil)
		parents = nextParents
	}
	return nil
}

func (s *executionState) writeGeneratedFile(ctx context.Context, rawPath string, size int64) error {
	if rawPath == "" {
		return errors.New("path is required")
	}
	target, err := s.executor.guard.Resolve(rawPath, s.root)
	if err != nil {
		return err
	}
	if s.task.DryRun {
		s.recordContentStats(false, size)
		return nil
	}
	existed := false
	if info, statErr := os.Stat(target); statErr == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%q is not a regular file", target)
		}
		existed = true
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return statErr
	}
	err = atomicWriteStream(target, 0o644, func(destination *os.File) error {
		_, copyErr := io.Copy(&contextWriter{ctx: ctx, writer: destination}, io.LimitReader(rand.Reader, size))
		return copyErr
	})
	if err != nil {
		return err
	}
	s.recordContentStats(existed, size)
	return nil
}

func generatorSizeRange(step shared.TaskStep) (int64, int64, error) {
	minimum, err := ParseSize(step.MinSize)
	if err != nil {
		return 0, 0, err
	}
	maximum, err := ParseSize(step.MaxSize)
	if err != nil {
		return 0, 0, err
	}
	if step.MinSize == "" && step.MaxSize == "" {
		minimum, maximum = 1024, 1024
	} else if step.MaxSize == "" {
		maximum = minimum
	} else if step.MinSize == "" {
		minimum = 0
	}
	if maximum < minimum {
		return 0, 0, errors.New("max_size must not be smaller than min_size")
	}
	return minimum, maximum, nil
}

func generatorTotals(levels, dirsPerLevel, filesPerDir int) (int64, int64, error) {
	if dirsPerLevel == 0 {
		return 0, int64(filesPerDir), nil
	}
	const maxInt64Value = int64(^uint64(0) >> 1)
	var dirsTotal int64
	power := int64(1)
	for level := 1; level <= levels; level++ {
		if power > maxInt64Value/int64(dirsPerLevel) {
			return 0, 0, errors.New("directory count overflows")
		}
		power *= int64(dirsPerLevel)
		if dirsTotal > maxInt64Value-power {
			return 0, 0, errors.New("directory count overflows")
		}
		dirsTotal += power
	}
	filesTotal, err := multiplySize(dirsTotal, int64(filesPerDir))
	if err != nil {
		return 0, 0, err
	}
	return dirsTotal, filesTotal, nil
}

func generatorFileSize(minimum, maximum int64) (int64, error) {
	if maximum <= minimum {
		return minimum, nil
	}
	return randomSize(minimum, maximum)
}

func expandGeneratedName(pattern string, level, index int) string {
	name := strings.ReplaceAll(pattern, "{level}", strconv.Itoa(level))
	return strings.ReplaceAll(name, "{index}", strconv.Itoa(index))
}

func validateGeneratedName(name string) error {
	if name == "" || name == "." || name == ".." {
		return fmt.Errorf("name %q is not a valid file or directory name", name)
	}
	if strings.ContainsAny(name, `/\`) {
		return fmt.Errorf("name %q must not contain path separators", name)
	}
	if strings.ContainsFunc(name, func(r rune) bool { return r < 0x20 }) {
		return fmt.Errorf("name %q must not contain control characters", name)
	}
	return nil
}
