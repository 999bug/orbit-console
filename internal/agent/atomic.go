package agent

import (
	"io"
	"os"
	"path/filepath"
)

// atomicWriteFile writes a same-directory temporary file, syncs it, and then
// atomically replaces the destination. The destination is never truncated in
// place, so readers see either the old or the complete new file.
func atomicWriteFile(path string, contents []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".agent-write-*")
	if err != nil {
		return err
	}
	tempPath := file.Name()
	keep := false
	defer func() {
		_ = file.Close()
		if !keep {
			_ = os.Remove(tempPath)
		}
	}()

	if _, err := file.Write(contents); err != nil {
		return err
	}
	if err := file.Chmod(mode); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := atomicReplace(tempPath, path); err != nil {
		return err
	}
	keep = true
	return syncDirectory(filepath.Dir(path))
}

// atomicWriteStream is the streaming variant used for uploads and large task
// files. writeContent must only write to the supplied temporary file.
func atomicWriteStream(path string, mode os.FileMode, writeContent func(*os.File) error) (err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".agent-write-*")
	if err != nil {
		return err
	}
	tempPath := file.Name()
	keep := false
	defer func() {
		_ = file.Close()
		if !keep {
			_ = os.Remove(tempPath)
		}
	}()

	if err := writeContent(file); err != nil {
		return err
	}
	if err := file.Chmod(mode); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := atomicReplace(tempPath, path); err != nil {
		return err
	}
	keep = true
	return syncDirectory(filepath.Dir(path))
}

func copyHashed(destination io.Writer, source io.Reader) (int64, string, error) {
	hash := newHashingWriter(destination)
	size, err := io.Copy(hash, source)
	if err != nil {
		return size, "", err
	}
	return size, hash.sum(), nil
}
