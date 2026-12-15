package control

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	workerJarDownloadMaxBytes = 1024 * 1024 * 1024
	workerJarDownloadTimeout  = 20 * time.Minute
	workerJarDefaultRelease   = "https://github.com/999bug/orbit-console/releases/download/"
)

var workerJarReleaseVersionPattern = regexp.MustCompile(`^v?[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$`)

func (s *Server) workerJarCacheDir() string {
	return filepath.Join(s.cfg.DataDir, "worker-jars")
}

func workerJarVersionSlug(version string) string {
	value := strings.TrimPrefix(strings.TrimSpace(version), "v")
	if value == "" {
		value = "dev"
	}
	var builder strings.Builder
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			builder.WriteRune(r)
		} else {
			builder.WriteByte('_')
		}
	}
	return builder.String()
}

func (s *Server) workerJarAssetName(platform string) string {
	return fmt.Sprintf("hadoop-worker_%s_%s.jar", workerJarVersionSlug(s.cfg.Version), platform)
}

func (s *Server) cachedWorkerJarPath(platform string) string {
	return filepath.Join(s.workerJarCacheDir(), s.workerJarAssetName(platform))
}

func fileSHA256Hex(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func (s *Server) workerJarDownloadURL(platform string) (string, error) {
	base := strings.TrimSpace(s.cfg.WorkerJarBaseURL)
	version := strings.TrimSpace(s.cfg.Version)
	if base == "" {
		if !workerJarReleaseVersionPattern.MatchString(version) {
			return "", fmt.Errorf("no local worker JAR and no download source (version %q is not a release version; configure -worker-jar-dir or -worker-jar-base-url)", version)
		}
		base = workerJarDefaultRelease + version
	}
	filename := s.workerJarAssetName(platform)
	if strings.Contains(base, "{") {
		return strings.NewReplacer(
			"{platform}", platform,
			"{version}", version,
			"{version_no_v}", strings.TrimPrefix(version, "v"),
			"{filename}", filename,
		).Replace(base), nil
	}
	return strings.TrimRight(base, "/") + "/" + filename, nil
}

// workerJarSourceAvailable 判断当前配置是否能在本地或按需下载提供 Worker JAR。
func (s *Server) workerJarSourceAvailable(platform string) bool {
	platform, err := normalizeWorkerPlatform(platform)
	if err != nil {
		return false
	}
	if workerJarAvailable(s.workerJarForPlatform(platform)) || workerJarAvailable(s.cachedWorkerJarPath(platform)) {
		return true
	}
	_, err = s.workerJarDownloadURL(platform)
	return err == nil
}

// ensureWorkerJar 优先使用本地 JAR；否则按平台从发布地址下载并缓存到数据目录。
// 可选的 progress 回调用于在按需下载时上报已下载字节数和总大小。
func (s *Server) ensureWorkerJar(ctx context.Context, platform string, progress ...func(downloaded, total int64)) (string, error) {
	platform, err := normalizeWorkerPlatform(platform)
	if err != nil {
		return "", err
	}
	var onProgress func(downloaded, total int64)
	if len(progress) > 0 {
		onProgress = progress[0]
	}
	if local := s.workerJarForPlatform(platform); workerJarAvailable(local) {
		return local, nil
	}
	cachePath := s.cachedWorkerJarPath(platform)
	if workerJarAvailable(cachePath) {
		return cachePath, nil
	}
	s.workerJarMu.Lock()
	defer s.workerJarMu.Unlock()
	if local := s.workerJarForPlatform(platform); workerJarAvailable(local) {
		return local, nil
	}
	if workerJarAvailable(cachePath) {
		return cachePath, nil
	}
	downloadURL, err := s.workerJarDownloadURL(platform)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(s.workerJarCacheDir(), 0o700); err != nil {
		return "", fmt.Errorf("create worker JAR cache directory: %w", err)
	}
	log.Printf("downloading worker JAR for platform %s from %s", platform, downloadURL)
	started := time.Now()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return "", fmt.Errorf("invalid worker JAR download URL: %w", err)
	}
	request.Header.Set("Accept", "application/java-archive, application/octet-stream, */*")
	client := &http.Client{Timeout: workerJarDownloadTimeout}
	response, err := client.Do(request)
	if err != nil {
		return "", fmt.Errorf("download worker JAR: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		snippet, _ := io.ReadAll(io.LimitReader(response.Body, 256))
		detail := strings.TrimSpace(string(snippet))
		if detail != "" {
			return "", fmt.Errorf("download worker JAR: HTTP %d: %s", response.StatusCode, detail)
		}
		return "", fmt.Errorf("download worker JAR: HTTP %d", response.StatusCode)
	}
	if response.ContentLength > workerJarDownloadMaxBytes {
		return "", fmt.Errorf("download worker JAR: file is too large (%d bytes)", response.ContentLength)
	}
	temp, err := os.CreateTemp(s.workerJarCacheDir(), ".hadoop-worker-*.part")
	if err != nil {
		return "", fmt.Errorf("create temporary worker JAR: %w", err)
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if onProgress != nil {
		onProgress(0, response.ContentLength)
	}
	reader := io.LimitReader(response.Body, workerJarDownloadMaxBytes+1)
	buffer := make([]byte, 256*1024)
	var written int64
	var copyErr error
	var lastReport time.Time
	for {
		n, readErr := reader.Read(buffer)
		if n > 0 {
			if _, writeErr := temp.Write(buffer[:n]); writeErr != nil {
				copyErr = writeErr
				break
			}
			written += int64(n)
			if onProgress != nil && (time.Since(lastReport) >= time.Second) {
				lastReport = time.Now()
				onProgress(written, response.ContentLength)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			copyErr = readErr
			break
		}
	}
	closeErr := temp.Close()
	if copyErr != nil {
		return "", fmt.Errorf("download worker JAR: %w", copyErr)
	}
	if closeErr != nil {
		return "", fmt.Errorf("save worker JAR: %w", closeErr)
	}
	if written == 0 {
		return "", fmt.Errorf("download worker JAR: empty response")
	}
	if written > workerJarDownloadMaxBytes {
		return "", fmt.Errorf("download worker JAR: file is too large")
	}
	if onProgress != nil {
		onProgress(written, response.ContentLength)
	}
	if err := os.Chmod(tempPath, 0o600); err != nil {
		return "", fmt.Errorf("secure worker JAR cache file: %w", err)
	}
	if err := os.Rename(tempPath, cachePath); err != nil {
		return "", fmt.Errorf("store worker JAR cache file: %w", err)
	}
	matches, _ := filepath.Glob(filepath.Join(s.workerJarCacheDir(), "hadoop-worker_*_"+platform+".jar"))
	for _, oldPath := range matches {
		if oldPath != cachePath {
			_ = os.Remove(oldPath)
		}
	}
	log.Printf("worker JAR cached for platform %s: %s (%d bytes, %s)", platform, cachePath, written, time.Since(started).Round(time.Millisecond))
	return cachePath, nil
}
