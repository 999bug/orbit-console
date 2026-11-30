package agent

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"orbit-console/internal/shared"
)

var (
	ErrMaxFiles = errors.New("task max_files limit exceeded")
	ErrMaxBytes = errors.New("task max_bytes limit exceeded")
)

type Executor struct {
	guard    *PathGuard
	hostname string
}

func NewExecutor(guard *PathGuard) *Executor {
	hostname, err := os.Hostname()
	if err != nil || hostname == "" {
		hostname = "unknown"
	}
	return &Executor{guard: guard, hostname: hostname}
}

// Run executes one task and always returns a complete report, including when
// validation fails. Dry-run statistics describe the changes that would have
// been made; no filesystem mutation is performed in dry-run mode.
func (e *Executor) Run(parent context.Context, task shared.ChangeTask, trigger string) shared.RunReport {
	return e.RunWithID(parent, task, trigger, newRunID(), time.Now().UTC())
}

// RunWithID lets the agent use one id for the running and final lifecycle
// reports while preserving the caller's actual execution start time.
func (e *Executor) RunWithID(parent context.Context, task shared.ChangeTask, trigger string, runID string, startedAt time.Time) shared.RunReport {
	if parent == nil {
		parent = context.Background()
	}
	if runID == "" {
		runID = newRunID()
	}
	if startedAt.IsZero() {
		startedAt = time.Now().UTC()
	}
	report := shared.RunReport{
		RunID:     runID,
		HostID:    task.HostID,
		TaskID:    task.ID,
		TaskName:  task.Name,
		Trigger:   trigger,
		Status:    "running",
		StartedAt: startedAt,
		StepLogs:  make([]shared.StepLog, 0),
	}
	if report.Trigger == "" {
		report.Trigger = "manual"
	}
	finish := func(status string, runError error) {
		finishedAt := time.Now().UTC()
		report.FinishedAt = &finishedAt
		report.Status = status
		if runError != nil {
			report.Error = runError.Error()
		}
	}

	if task.TimeoutSeconds < 0 || task.MaxFiles < 0 || task.MaxBytes < 0 {
		finish("failed", errors.New("task timeout and limits must not be negative"))
		return report
	}
	ctx := parent
	cancel := func() {}
	if task.TimeoutSeconds > 0 {
		ctx, cancel = context.WithTimeout(parent, time.Duration(task.TimeoutSeconds)*time.Second)
	}
	defer cancel()

	rootInput := expandTemplate(task.Root, startedAt, e.hostname)
	if rootInput == "" {
		rootInput = e.guard.FirstRoot()
	}
	root, err := e.guard.Resolve(rootInput, "")
	if err != nil {
		finish("failed", fmt.Errorf("invalid task root: %w", err))
		return report
	}
	rootInfo, err := os.Stat(root)
	if err != nil {
		finish("failed", fmt.Errorf("stat task root: %w", err))
		return report
	}
	if !rootInfo.IsDir() {
		finish("failed", fmt.Errorf("task root %q is not a directory", root))
		return report
	}

	state := executionState{executor: e, task: task, report: &report, root: root}
	var runErrors []string
	for index, originalStep := range task.Steps {
		if err := ctx.Err(); err != nil {
			runErrors = append(runErrors, err.Error())
			break
		}
		step := expandTaskStep(originalStep, startedAt, e.hostname)
		logStart := len(report.StepLogs)
		stepErr := state.executeStep(ctx, step, index+1)
		if stepErr != nil {
			if len(report.StepLogs) == logStart {
				state.log(index+1, step.Type, "validate", step.Path, 0, stepErr)
			}
			runErrors = append(runErrors, fmt.Sprintf("step %d (%s): %v", index+1, step.Type, stepErr))
			if task.StopOnError || ctx.Err() != nil {
				break
			}
		}
	}
	if err := ctx.Err(); err != nil {
		runErrors = append(runErrors, err.Error())
	}
	if len(runErrors) > 0 {
		finish("failed", errors.New(strings.Join(runErrors, "; ")))
	} else {
		finish("success", nil)
	}
	return report
}

type executionState struct {
	executor *Executor
	task     shared.ChangeTask
	report   *shared.RunReport
	root     string
}

func (s *executionState) executeStep(ctx context.Context, step shared.TaskStep, stepNumber int) error {
	switch step.Type {
	case "create_file":
		return s.createFile(ctx, step, stepNumber)
	case "append_file":
		return s.applyContent(ctx, step, stepNumber, true)
	case "overwrite_file":
		return s.applyContent(ctx, step, stepNumber, false)
	case "create_dir":
		return s.createDir(step, stepNumber)
	case "rename_file":
		return s.renameFile(step, stepNumber)
	case "delete_files":
		return s.deleteFiles(ctx, step, stepNumber)
	case "generate_tree":
		return s.generateTree(ctx, step, stepNumber)
	default:
		return fmt.Errorf("unsupported task step %q", step.Type)
	}
}

func (s *executionState) createFile(ctx context.Context, step shared.TaskStep, stepNumber int) error {
	count := step.Count
	if count == 0 {
		count = 1
	}
	if count < 0 {
		return errors.New("count must not be negative")
	}
	if s.task.MaxFiles > 0 && int64(count) > s.remainingFiles() {
		return ErrMaxFiles
	}

	exactPath := count == 1 && step.Prefix == "" && step.Suffix == ""
	var directory string
	if !exactPath {
		directoryInput := step.Path
		if directoryInput == "" {
			directoryInput = "."
		}
		var err error
		directory, err = s.executor.guard.Resolve(directoryInput, s.root)
		if err != nil {
			return err
		}
		if !s.task.DryRun {
			if err := os.MkdirAll(directory, 0o755); err != nil {
				return err
			}
			directory, err = s.executor.guard.Resolve(directoryInput, s.root)
			if err != nil {
				return err
			}
		}
	}

	for i := 0; i < count; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		candidate := step.Path
		if !exactPath {
			for attempt := 0; attempt < 5; attempt++ {
				token, tokenErr := randomToken(8)
				if tokenErr != nil {
					return tokenErr
				}
				candidate = filepath.Join(directory, step.Prefix+token+step.Suffix)
				_, statErr := os.Lstat(candidate)
				if errors.Is(statErr, os.ErrNotExist) {
					break
				}
				if statErr != nil {
					return statErr
				}
				if attempt == 4 {
					return fmt.Errorf("could not allocate a unique generated path in %q", directory)
				}
			}
		}
		step.Path = candidate
		if err := s.applyContent(ctx, step, stepNumber, false); err != nil {
			return err
		}
	}
	return nil
}

func (s *executionState) applyContent(ctx context.Context, step shared.TaskStep, stepNumber int, appendToExisting bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if step.Path == "" {
		return errors.New("path is required")
	}
	if err := s.checkFileBudget(); err != nil {
		s.log(stepNumber, step.Type, step.Type, step.Path, 0, err)
		return err
	}
	repeat := step.Repeat
	if repeat == 0 {
		repeat = 1
	}
	if repeat < 0 {
		return errors.New("repeat must not be negative")
	}
	content, err := s.contentSpec(step, repeat)
	if err != nil {
		return err
	}
	path, err := s.executor.guard.Resolve(step.Path, s.root)
	if err != nil {
		return err
	}

	existed := false
	var mode os.FileMode = 0o644
	var existing *os.File
	if info, statErr := os.Stat(path); statErr == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%q is not a regular file", path)
		}
		existed = true
		mode = info.Mode().Perm()
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return statErr
	}

	if s.task.DryRun {
		s.recordContentStats(existed, content.size)
		s.log(stepNumber, step.Type, step.Type, path, content.size, nil)
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	path, err = s.executor.guard.Resolve(step.Path, s.root)
	if err != nil {
		return err
	}
	// Re-check after resolving the newly-created parent directory.
	if info, statErr := os.Stat(path); statErr == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%q is not a regular file", path)
		}
		existed = true
		mode = info.Mode().Perm()
		if appendToExisting {
			existing, err = os.Open(path)
			if err != nil {
				return err
			}
			defer func() {
				if existing != nil {
					_ = existing.Close()
				}
			}()
		}
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return statErr
	}

	err = atomicWriteStream(path, mode, func(destination *os.File) error {
		if existing != nil {
			if _, copyErr := io.Copy(destination, &contextReader{ctx: ctx, reader: existing}); copyErr != nil {
				return copyErr
			}
			// Windows does not allow replacing a file while it is open. Closing
			// here still keeps the read confined to the temporary-file phase.
			closeErr := existing.Close()
			existing = nil
			if closeErr != nil {
				return closeErr
			}
		}
		_, copyErr := io.Copy(&contextWriter{ctx: ctx, writer: destination}, content.reader)
		return copyErr
	})
	if err != nil {
		s.log(stepNumber, step.Type, step.Type, path, content.size, err)
		return err
	}
	s.recordContentStats(existed, content.size)
	s.log(stepNumber, step.Type, step.Type, path, content.size, nil)
	return nil
}

func (s *executionState) createDir(step shared.TaskStep, stepNumber int) error {
	if step.Path == "" {
		return errors.New("path is required")
	}
	path, err := s.executor.guard.Resolve(step.Path, s.root)
	if err != nil {
		return err
	}
	if info, statErr := os.Stat(path); statErr == nil && !info.IsDir() {
		return fmt.Errorf("%q is not a directory", path)
	} else if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
		return statErr
	}
	if s.task.DryRun {
		s.log(stepNumber, step.Type, "create_dir", path, 0, nil)
		return nil
	}
	if err := os.MkdirAll(path, 0o755); err != nil {
		s.log(stepNumber, step.Type, "create_dir", path, 0, err)
		return err
	}
	path, err = s.executor.guard.Resolve(step.Path, s.root)
	if err != nil {
		return err
	}
	s.log(stepNumber, step.Type, "create_dir", path, 0, nil)
	return nil
}

func (s *executionState) renameFile(step shared.TaskStep, stepNumber int) error {
	if step.Path == "" || step.Destination == "" {
		return errors.New("path and destination are required")
	}
	if err := s.checkFileBudget(); err != nil {
		s.log(stepNumber, step.Type, "rename_file", step.Path, 0, err)
		return err
	}
	source, err := s.executor.guard.ResolveNoFollowFinal(step.Path, s.root)
	if err != nil {
		return err
	}
	destination, err := s.executor.guard.ResolveNoFollowFinal(step.Destination, s.root)
	if err != nil {
		return err
	}
	if s.executor.guard.IsRoot(source) || s.executor.guard.IsRoot(destination) {
		return errors.New("an allowed root cannot be renamed")
	}
	info, err := os.Lstat(source)
	if err != nil {
		return err
	}
	if destinationInfo, statErr := os.Lstat(destination); statErr == nil && destinationInfo.IsDir() {
		return fmt.Errorf("destination %q is a directory", destination)
	} else if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
		return statErr
	}
	action := "rename_file to " + destination
	if s.task.DryRun {
		s.report.Stats.FilesModified++
		s.log(stepNumber, step.Type, action, source, info.Size(), nil)
		return nil
	}
	if err := atomicReplace(source, destination); err != nil {
		s.log(stepNumber, step.Type, action, source, info.Size(), err)
		return err
	}
	if filepath.Dir(source) != filepath.Dir(destination) {
		_ = syncDirectory(filepath.Dir(source))
	}
	_ = syncDirectory(filepath.Dir(destination))
	s.report.Stats.FilesModified++
	s.log(stepNumber, step.Type, action, source, info.Size(), nil)
	return nil
}

func (s *executionState) deleteFiles(ctx context.Context, step shared.TaskStep, stepNumber int) error {
	if step.Path == "" {
		return errors.New("path is required")
	}
	pattern := step.Pattern
	if pattern == "" {
		pattern = "*"
	}
	if _, err := filepath.Match(pattern, ""); err != nil {
		return fmt.Errorf("invalid delete pattern: %w", err)
	}
	cutoff, err := parseOlderThan(step.OlderThan, time.Now())
	if err != nil {
		return err
	}
	directory, err := s.executor.guard.Resolve(step.Path, s.root)
	if err != nil {
		return err
	}
	info, err := os.Stat(directory)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%q is not a directory", directory)
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		return err
	}
	var deleteErrors []string
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		matched, matchErr := filepath.Match(pattern, entry.Name())
		if matchErr != nil {
			return matchErr
		}
		if !matched {
			continue
		}
		entryInfo, infoErr := entry.Info()
		if infoErr != nil {
			return infoErr
		}
		if entryInfo.IsDir() || (!cutoff.IsZero() && !entryInfo.ModTime().Before(cutoff)) {
			continue
		}
		path := filepath.Join(directory, entry.Name())
		if err := s.checkFileBudget(); err != nil {
			s.log(stepNumber, step.Type, "delete_files", path, entryInfo.Size(), err)
			deleteErrors = append(deleteErrors, err.Error())
			if s.task.StopOnError || errors.Is(err, ErrMaxFiles) {
				break
			}
			continue
		}
		if !s.task.DryRun {
			if err := os.Remove(path); err != nil {
				s.log(stepNumber, step.Type, "delete_files", path, entryInfo.Size(), err)
				deleteErrors = append(deleteErrors, err.Error())
				if s.task.StopOnError {
					break
				}
				continue
			}
			_ = syncDirectory(directory)
		}
		s.report.Stats.FilesDeleted++
		s.log(stepNumber, step.Type, "delete_files", path, entryInfo.Size(), nil)
	}
	if len(deleteErrors) > 0 {
		return errors.New(strings.Join(deleteErrors, "; "))
	}
	return nil
}

type taskContent struct {
	reader io.Reader
	size   int64
}

func (s *executionState) contentSpec(step shared.TaskStep, repeat int) (taskContent, error) {
	minimum, err := ParseSize(step.MinSize)
	if err != nil {
		return taskContent{}, err
	}
	maximum, err := ParseSize(step.MaxSize)
	if err != nil {
		return taskContent{}, err
	}
	if step.MaxSize != "" && maximum < minimum {
		return taskContent{}, errors.New("max_size must not be smaller than min_size")
	}

	var baseSize int64
	var text []byte
	encoding := strings.ToLower(strings.TrimSpace(step.Encoding))
	switch encoding {
	case "", "text":
		text = []byte(step.Content)
		baseSize = int64(len(text))
		if baseSize < minimum || (step.MaxSize != "" && baseSize > maximum) {
			return taskContent{}, fmt.Errorf("content size %d is outside the configured size range", baseSize)
		}
	case "random":
		if maximum == 0 {
			maximum = minimum
		}
		baseSize, err = randomSize(minimum, maximum)
		if err != nil {
			return taskContent{}, err
		}
	default:
		return taskContent{}, fmt.Errorf("unsupported content encoding %q", step.Encoding)
	}
	total, err := multiplySize(baseSize, int64(repeat))
	if err != nil {
		return taskContent{}, err
	}
	if s.task.MaxBytes > 0 && total > s.task.MaxBytes-s.report.Stats.BytesWritten {
		return taskContent{}, ErrMaxBytes
	}
	if encoding == "random" {
		return taskContent{reader: io.LimitReader(rand.Reader, total), size: total}, nil
	}
	if repeat == 1 {
		return taskContent{reader: bytes.NewReader(text), size: total}, nil
	}
	return taskContent{reader: &repeatingReader{data: text, remaining: total}, size: total}, nil
}

func (s *executionState) checkFileBudget() error {
	if s.task.MaxFiles > 0 && s.remainingFiles() <= 0 {
		return ErrMaxFiles
	}
	return nil
}

func (s *executionState) remainingFiles() int64 {
	if s.task.MaxFiles <= 0 {
		return int64(^uint64(0) >> 1)
	}
	used := s.report.Stats.FilesCreated + s.report.Stats.FilesModified + s.report.Stats.FilesDeleted
	return int64(s.task.MaxFiles) - used
}

func (s *executionState) recordContentStats(existed bool, size int64) {
	if existed {
		s.report.Stats.FilesModified++
	} else {
		s.report.Stats.FilesCreated++
	}
	s.report.Stats.BytesWritten += size
}

func (s *executionState) log(step int, stepType string, action string, path string, size int64, err error) {
	entry := shared.StepLog{Step: step, Type: stepType, Action: action, Path: path, Size: size, DryRun: s.task.DryRun}
	if err != nil {
		entry.Error = err.Error()
	}
	s.report.StepLogs = append(s.report.StepLogs, entry)
}

type repeatingReader struct {
	data      []byte
	remaining int64
	offset    int
}

func (r *repeatingReader) Read(buffer []byte) (int, error) {
	if r.remaining <= 0 || len(buffer) == 0 {
		if r.remaining <= 0 {
			return 0, io.EOF
		}
		return 0, nil
	}
	if len(r.data) == 0 {
		return 0, io.EOF
	}
	count := len(buffer)
	if int64(count) > r.remaining {
		count = int(r.remaining)
	}
	written := 0
	for written < count {
		available := len(r.data) - r.offset
		if available == 0 {
			r.offset = 0
			available = len(r.data)
		}
		chunk := count - written
		if chunk > available {
			chunk = available
		}
		copy(buffer[written:written+chunk], r.data[r.offset:r.offset+chunk])
		r.offset += chunk
		written += chunk
	}
	r.remaining -= int64(written)
	return written, nil
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r *contextReader) Read(buffer []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(buffer)
}

type contextWriter struct {
	ctx    context.Context
	writer io.Writer
}

func (w *contextWriter) Write(buffer []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	return w.writer.Write(buffer)
}

func randomSize(minimum int64, maximum int64) (int64, error) {
	if minimum < 0 || maximum < minimum {
		return 0, errors.New("invalid random size range")
	}
	span := new(big.Int).Sub(big.NewInt(maximum), big.NewInt(minimum))
	span.Add(span, big.NewInt(1))
	selected, err := rand.Int(rand.Reader, span)
	if err != nil {
		return 0, err
	}
	return selected.Int64() + minimum, nil
}

func multiplySize(left int64, right int64) (int64, error) {
	if left < 0 || right < 0 {
		return 0, errors.New("size must not be negative")
	}
	if left != 0 && right > int64(^uint64(0)>>1)/left {
		return 0, errors.New("size overflow")
	}
	return left * right, nil
}

func expandTaskStep(step shared.TaskStep, now time.Time, hostname string) shared.TaskStep {
	replacer := templateReplacer(now, hostname)
	step.Path = replacer.Replace(step.Path)
	step.Destination = replacer.Replace(step.Destination)
	step.Prefix = replacer.Replace(step.Prefix)
	step.Suffix = replacer.Replace(step.Suffix)
	step.Content = replacer.Replace(step.Content)
	step.Pattern = replacer.Replace(step.Pattern)
	step.DirName = replacer.Replace(step.DirName)
	step.FileName = replacer.Replace(step.FileName)
	return step
}

func expandTemplate(value string, now time.Time, hostname string) string {
	return templateReplacer(now, hostname).Replace(value)
}

func templateReplacer(now time.Time, hostname string) *strings.Replacer {
	token, err := randomToken(16)
	if err != nil {
		token = hex.EncodeToString([]byte(fmt.Sprintf("%d", now.UnixNano())))
	}
	return strings.NewReplacer(
		"{{timestamp}}", now.UTC().Format(time.RFC3339),
		"{{random}}", token,
		"{{hostname}}", hostname,
	)
}

func randomToken(size int) (string, error) {
	if size <= 0 {
		return "", errors.New("random token size must be positive")
	}
	contents := make([]byte, size)
	if _, err := rand.Read(contents); err != nil {
		return "", err
	}
	return hex.EncodeToString(contents), nil
}

var fallbackRunCounter atomic.Uint64

func newRunID() string {
	contents := make([]byte, 16)
	if _, err := rand.Read(contents); err == nil {
		encoded := hex.EncodeToString(contents)
		return encoded[0:8] + "-" + encoded[8:12] + "-" + encoded[12:16] + "-" + encoded[16:20] + "-" + encoded[20:32]
	}
	return fmt.Sprintf("%d-%d", time.Now().UnixNano(), fallbackRunCounter.Add(1))
}
