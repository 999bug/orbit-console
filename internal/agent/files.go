package agent

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"orbit-console/internal/shared"
)

type FileService struct {
	guard  *PathGuard
	client *APIClient
}

func NewFileService(guard *PathGuard, client *APIClient) *FileService {
	return &FileService{guard: guard, client: client}
}

type fileCommandPayload struct {
	Path          string   `json:"path"`
	Source        string   `json:"source"`
	Paths         []string `json:"paths"`
	Destination   string   `json:"destination"`
	Root          string   `json:"root"`
	Content       string   `json:"content"`
	ContentBase64 string   `json:"content_base64"`
	Encoding      string   `json:"encoding"`
	ArtifactID    string   `json:"artifact_id"`
	MaxBytes      int64    `json:"max_bytes"`
	ExpectedHash  string   `json:"expected_hash"`
}

type FileOperationResult struct {
	Path       string `json:"path"`
	Size       int64  `json:"size"`
	Hash       string `json:"hash"`
	ArtifactID string `json:"artifact_id,omitempty"`
}

func (s *FileService) Execute(ctx context.Context, commandType string, payload json.RawMessage) (json.RawMessage, error) {
	var input fileCommandPayload
	if err := decodePayload(payload, &input); err != nil {
		return nil, err
	}
	base := input.Root
	if base != "" {
		if _, err := s.guard.Resolve(base, ""); err != nil {
			return nil, fmt.Errorf("invalid command root: %w", err)
		}
	}

	var result any
	switch commandType {
	case "file_list":
		entries, err := s.list(ctx, input.Path, base)
		if err != nil {
			return nil, err
		}
		result = entries
	case "file_read":
		content, err := s.read(ctx, input.Path, base, input.MaxBytes)
		if err != nil {
			return nil, err
		}
		result = content
	case "file_write":
		operation, err := s.write(ctx, input, base)
		if err != nil {
			return nil, err
		}
		result = operation
	case "file_mkdir":
		operation, err := s.mkdir(input.Path, base)
		if err != nil {
			return nil, err
		}
		result = operation
	case "file_rename":
		source := input.Path
		if source == "" {
			source = input.Source
		}
		operation, err := s.rename(source, input.Destination, base)
		if err != nil {
			return nil, err
		}
		result = operation
	case "file_delete":
		operation, err := s.delete(input)
		if err != nil {
			return nil, err
		}
		result = operation
	case "file_download":
		operation, err := s.download(ctx, input.Path, base, commandIDFromContext(ctx))
		if err != nil {
			return nil, err
		}
		result = operation
	case "file_upload":
		operation, err := s.upload(ctx, input, base)
		if err != nil {
			return nil, err
		}
		result = operation
	default:
		return nil, fmt.Errorf("unsupported file command %q", commandType)
	}
	return json.Marshal(result)
}

func (s *FileService) list(ctx context.Context, rawPath string, base string) (shared.FileListResult, error) {
	if err := ctx.Err(); err != nil {
		return shared.FileListResult{}, err
	}
	if rawPath == "" {
		rawPath = "."
	}
	path, err := s.guard.Resolve(rawPath, base)
	if err != nil {
		return shared.FileListResult{}, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return shared.FileListResult{}, err
	}
	if !info.IsDir() {
		return shared.FileListResult{}, fmt.Errorf("%q is not a directory", path)
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return shared.FileListResult{}, err
	}
	result := shared.FileListResult{Path: path, Entries: make([]shared.FileEntry, 0, len(entries))}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return shared.FileListResult{}, err
		}
		entryInfo, err := entry.Info()
		if err != nil {
			return shared.FileListResult{}, fmt.Errorf("stat %q: %w", entry.Name(), err)
		}
		result.Entries = append(result.Entries, shared.FileEntry{
			Name:     entry.Name(),
			Path:     filepath.Join(path, entry.Name()),
			IsDir:    entryInfo.IsDir(),
			Size:     entryInfo.Size(),
			Mode:     entryInfo.Mode().String(),
			Modified: entryInfo.ModTime(),
		})
	}
	return result, nil
}

func (s *FileService) read(ctx context.Context, rawPath string, base string, maxBytes int64) (shared.FileContentResult, error) {
	if err := ctx.Err(); err != nil {
		return shared.FileContentResult{}, err
	}
	path, err := s.guard.Resolve(rawPath, base)
	if err != nil {
		return shared.FileContentResult{}, err
	}
	file, err := os.Open(path)
	if err != nil {
		return shared.FileContentResult{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return shared.FileContentResult{}, err
	}
	if !info.Mode().IsRegular() {
		return shared.FileContentResult{}, errors.New("file_read requires a regular file")
	}
	if maxBytes < 0 {
		return shared.FileContentResult{}, errors.New("max_bytes must not be negative")
	}
	if maxBytes > 0 && info.Size() > maxBytes {
		return shared.FileContentResult{}, fmt.Errorf("file size %d exceeds max_bytes %d", info.Size(), maxBytes)
	}
	var contents bytes.Buffer
	var reader io.Reader = file
	if maxBytes > 0 && maxBytes < int64(^uint64(0)>>1) {
		reader = io.LimitReader(file, maxBytes+1)
	}
	size, hash, err := copyHashed(&contents, reader)
	if err != nil {
		return shared.FileContentResult{}, err
	}
	if maxBytes > 0 && size > maxBytes {
		return shared.FileContentResult{}, fmt.Errorf("file size %d exceeds max_bytes %d", size, maxBytes)
	}
	return shared.FileContentResult{
		Path:    path,
		Content: base64.StdEncoding.EncodeToString(contents.Bytes()),
		Size:    size,
		Hash:    hash,
	}, nil
}

func (s *FileService) write(ctx context.Context, input fileCommandPayload, base string) (FileOperationResult, error) {
	if err := ctx.Err(); err != nil {
		return FileOperationResult{}, err
	}
	contents, err := commandFileContents(input)
	if err != nil {
		return FileOperationResult{}, err
	}
	path, err := s.prepareWritePath(input.Path, base)
	if err != nil {
		return FileOperationResult{}, err
	}
	mode := os.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		if info.IsDir() {
			return FileOperationResult{}, fmt.Errorf("%q is a directory", path)
		}
		if input.ExpectedHash != "" {
			_, currentHash, hashErr := regularFileSummary(path, info)
			if hashErr != nil {
				return FileOperationResult{}, hashErr
			}
			if currentHash != input.ExpectedHash {
				return FileOperationResult{}, errors.New("expected_hash does not match the current file")
			}
		}
		mode = info.Mode().Perm()
	} else if !errors.Is(err, os.ErrNotExist) {
		return FileOperationResult{}, err
	}
	if err := atomicWriteFile(path, contents, mode); err != nil {
		return FileOperationResult{}, err
	}
	return FileOperationResult{Path: path, Size: int64(len(contents)), Hash: sha256Hex(contents)}, nil
}

func (s *FileService) mkdir(rawPath string, base string) (FileOperationResult, error) {
	path, err := s.guard.Resolve(rawPath, base)
	if err != nil {
		return FileOperationResult{}, err
	}
	if err := os.MkdirAll(path, 0o755); err != nil {
		return FileOperationResult{}, err
	}
	path, err = s.guard.Resolve(rawPath, base)
	if err != nil {
		return FileOperationResult{}, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return FileOperationResult{}, err
	}
	if !info.IsDir() {
		return FileOperationResult{}, fmt.Errorf("%q is not a directory", path)
	}
	return FileOperationResult{Path: path}, nil
}

func (s *FileService) rename(rawSource string, rawDestination string, base string) (FileOperationResult, error) {
	if rawDestination == "" {
		return FileOperationResult{}, errors.New("destination path is required")
	}
	source, err := s.guard.ResolveNoFollowFinal(rawSource, base)
	if err != nil {
		return FileOperationResult{}, err
	}
	destination, err := s.guard.ResolveNoFollowFinal(rawDestination, base)
	if err != nil {
		return FileOperationResult{}, err
	}
	if s.guard.IsRoot(source) || s.guard.IsRoot(destination) {
		return FileOperationResult{}, errors.New("an allowed root cannot be renamed")
	}
	info, err := os.Lstat(source)
	if err != nil {
		return FileOperationResult{}, err
	}
	if destinationInfo, err := os.Lstat(destination); err == nil && destinationInfo.IsDir() {
		return FileOperationResult{}, fmt.Errorf("destination %q is a directory", destination)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return FileOperationResult{}, err
	}
	size, hash, err := regularFileSummary(source, info)
	if err != nil {
		return FileOperationResult{}, err
	}
	if err := atomicReplace(source, destination); err != nil {
		return FileOperationResult{}, err
	}
	if sourceDirectory := filepath.Dir(source); sourceDirectory != filepath.Dir(destination) {
		_ = syncDirectory(sourceDirectory)
	}
	_ = syncDirectory(filepath.Dir(destination))
	return FileOperationResult{Path: destination, Size: size, Hash: hash}, nil
}

func (s *FileService) delete(input fileCommandPayload) (FileOperationResult, error) {
	paths := input.Paths
	if len(paths) == 0 && input.Path != "" {
		paths = []string{input.Path}
	}
	if len(paths) == 0 {
		return FileOperationResult{}, errors.New("path or paths is required")
	}
	var total int64
	var singleHash string
	for _, rawPath := range paths {
		path, err := s.guard.ResolveNoFollowFinal(rawPath, input.Root)
		if err != nil {
			return FileOperationResult{}, err
		}
		if s.guard.IsRoot(path) {
			return FileOperationResult{}, errors.New("an allowed root cannot be deleted")
		}
		info, err := os.Lstat(path)
		if err != nil {
			return FileOperationResult{}, err
		}
		size, hash, err := regularFileSummary(path, info)
		if err != nil {
			return FileOperationResult{}, err
		}
		if info.IsDir() {
			if err := os.RemoveAll(path); err != nil {
				return FileOperationResult{}, err
			}
		} else if err := os.Remove(path); err != nil {
			return FileOperationResult{}, err
		}
		_ = syncDirectory(filepath.Dir(path))
		total += size
		if len(paths) == 1 {
			singleHash = hash
		}
	}
	return FileOperationResult{Path: strings.Join(paths, ","), Size: total, Hash: singleHash}, nil
}

func (s *FileService) download(ctx context.Context, rawPath string, base string, commandID string) (FileOperationResult, error) {
	if commandID == "" {
		return FileOperationResult{}, errors.New("file_download requires a command id")
	}
	path, err := s.guard.Resolve(rawPath, base)
	if err != nil {
		return FileOperationResult{}, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return FileOperationResult{}, err
	}
	if !info.Mode().IsRegular() {
		return FileOperationResult{}, errors.New("file_download requires a regular file")
	}
	size, hash, err := regularFileSummary(path, info)
	if err != nil {
		return FileOperationResult{}, err
	}
	artifactID, err := s.client.UploadArtifact(ctx, commandID, path)
	if err != nil {
		return FileOperationResult{}, err
	}
	return FileOperationResult{ArtifactID: artifactID, Path: path, Size: size, Hash: hash}, nil
}

func (s *FileService) upload(ctx context.Context, input fileCommandPayload, base string) (FileOperationResult, error) {
	if input.ArtifactID == "" {
		return FileOperationResult{}, errors.New("artifact_id is required")
	}
	path, err := s.prepareWritePath(input.Path, base)
	if err != nil {
		return FileOperationResult{}, err
	}
	mode := os.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		if info.IsDir() {
			return FileOperationResult{}, fmt.Errorf("%q is a directory", path)
		}
		mode = info.Mode().Perm()
	} else if !errors.Is(err, os.ErrNotExist) {
		return FileOperationResult{}, err
	}
	body, err := s.client.DownloadArtifact(ctx, input.ArtifactID)
	if err != nil {
		return FileOperationResult{}, err
	}
	defer body.Close()
	var size int64
	var hash string
	err = atomicWriteStream(path, mode, func(file *os.File) error {
		var copyErr error
		size, hash, copyErr = copyHashed(file, body)
		return copyErr
	})
	if err != nil {
		return FileOperationResult{}, err
	}
	return FileOperationResult{Path: path, Size: size, Hash: hash}, nil
}

func (s *FileService) prepareWritePath(rawPath string, base string) (string, error) {
	path, err := s.guard.Resolve(rawPath, base)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	// Resolve again after directory creation so a concurrently introduced
	// symlink cannot redirect the write outside the configured roots.
	return s.guard.Resolve(rawPath, base)
}

func commandFileContents(input fileCommandPayload) ([]byte, error) {
	if input.ContentBase64 != "" {
		contents, err := base64.StdEncoding.DecodeString(input.ContentBase64)
		if err != nil {
			return nil, fmt.Errorf("decode content_base64: %w", err)
		}
		return contents, nil
	}
	switch strings.ToLower(strings.TrimSpace(input.Encoding)) {
	case "", "text":
		return []byte(input.Content), nil
	case "base64":
		contents, err := base64.StdEncoding.DecodeString(input.Content)
		if err != nil {
			return nil, fmt.Errorf("decode base64 content: %w", err)
		}
		return contents, nil
	default:
		return nil, fmt.Errorf("unsupported file content encoding %q", input.Encoding)
	}
}

func regularFileSummary(path string, info os.FileInfo) (int64, string, error) {
	if !info.Mode().IsRegular() {
		return 0, "", nil
	}
	file, err := os.Open(path)
	if err != nil {
		return 0, "", err
	}
	defer file.Close()
	size, hash, err := copyHashed(io.Discard, file)
	if err != nil {
		return 0, "", err
	}
	return size, hash, nil
}

func decodePayload(payload json.RawMessage, target any) error {
	if len(payload) == 0 {
		return errors.New("command payload is empty")
	}
	return decodeJSON(bytes.NewReader(payload), target)
}

type commandContextKey struct{}

func withCommandID(ctx context.Context, commandID string) context.Context {
	return context.WithValue(ctx, commandContextKey{}, commandID)
}

func commandIDFromContext(ctx context.Context) string {
	commandID, _ := ctx.Value(commandContextKey{}).(string)
	return commandID
}
