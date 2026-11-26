package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"hash"
	"io"
)

type hashingWriter struct {
	writer io.Writer
	hash   hash.Hash
}

func newHashingWriter(writer io.Writer) *hashingWriter {
	return &hashingWriter{writer: writer, hash: sha256.New()}
}

func (h *hashingWriter) Write(contents []byte) (int, error) {
	n, err := h.writer.Write(contents)
	if n > 0 {
		_, _ = h.hash.Write(contents[:n])
	}
	return n, err
}

func (h *hashingWriter) sum() string {
	return hex.EncodeToString(h.hash.Sum(nil))
}

func sha256Hex(contents []byte) string {
	hash := sha256.Sum256(contents)
	return hex.EncodeToString(hash[:])
}
