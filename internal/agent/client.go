package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"orbit-console/internal/shared"
)

type APIError struct {
	Method     string
	Path       string
	StatusCode int
	Body       string
}

func (e *APIError) Error() string {
	body := strings.TrimSpace(e.Body)
	if len(body) > 512 {
		body = body[:512] + "..."
	}
	if body == "" {
		return fmt.Sprintf("agent API %s %s returned HTTP %d", e.Method, e.Path, e.StatusCode)
	}
	return fmt.Sprintf("agent API %s %s returned HTTP %d: %s", e.Method, e.Path, e.StatusCode, body)
}

type APIClient struct {
	server     string
	httpClient *http.Client
	hostID     int64
	agentToken string
}

func NewAPIClient(server string, httpClient *http.Client) (*APIClient, error) {
	server = strings.TrimRight(strings.TrimSpace(server), "/")
	parsed, err := url.Parse(server)
	if err != nil {
		return nil, fmt.Errorf("invalid server URL: %w", err)
	}
	if (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, errors.New("server URL must be an absolute http or https URL")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, errors.New("server URL must not contain user info, a query, or a fragment")
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 35 * time.Second}
	}
	return &APIClient{server: server, httpClient: httpClient}, nil
}

func (c *APIClient) SetCredentials(hostID int64, token string) {
	c.hostID = hostID
	c.agentToken = token
}

func (c *APIClient) Enroll(ctx context.Context, request shared.EnrollRequest) (shared.EnrollResponse, error) {
	var response shared.EnrollResponse
	err := c.doJSON(ctx, http.MethodPost, "/api/agent/enroll", request, &response, false)
	return response, err
}

func (c *APIClient) Heartbeat(ctx context.Context, request shared.HeartbeatRequest) (shared.HeartbeatResponse, error) {
	var response shared.HeartbeatResponse
	err := c.doJSON(ctx, http.MethodPost, "/api/agent/heartbeat", request, &response, true)
	return response, err
}

func (c *APIClient) NextCommand(ctx context.Context, waitSeconds int) (*shared.Command, error) {
	if waitSeconds <= 0 {
		waitSeconds = 20
	}
	path := "/api/agent/commands/next?wait=" + strconv.Itoa(waitSeconds)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.server+path, nil)
	if err != nil {
		return nil, err
	}
	c.setHeaders(request, true)
	response, err := c.httpClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNoContent {
		return nil, nil
	}
	if err := checkResponse(response, http.MethodGet, path); err != nil {
		return nil, err
	}
	var command shared.Command
	if err := decodeJSON(response.Body, &command); err != nil {
		return nil, fmt.Errorf("decode next command: %w", err)
	}
	if command.ID == "" || command.Type == "" {
		return nil, errors.New("control service returned a command without an id or type")
	}
	return &command, nil
}

func (c *APIClient) CommandResult(ctx context.Context, commandID string, result shared.CommandResult) error {
	return c.doJSON(ctx, http.MethodPost, "/api/agent/commands/"+url.PathEscape(commandID)+"/result", result, nil, true)
}

func (c *APIClient) RunReport(ctx context.Context, report shared.RunReport) error {
	return c.doJSON(ctx, http.MethodPost, "/api/agent/runs", report, nil, true)
}

func (c *APIClient) DownloadArtifact(ctx context.Context, artifactID string) (io.ReadCloser, error) {
	if artifactID == "" {
		return nil, errors.New("artifact id is empty")
	}
	path := "/api/agent/artifacts/" + url.PathEscape(artifactID) + "/content"
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.server+path, nil)
	if err != nil {
		return nil, err
	}
	c.setHeaders(request, true)
	response, err := c.httpClient.Do(request)
	if err != nil {
		return nil, err
	}
	if err := checkResponse(response, http.MethodGet, path); err != nil {
		_ = response.Body.Close()
		return nil, err
	}
	return response.Body, nil
}

func (c *APIClient) UploadArtifact(ctx context.Context, commandID string, path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("artifact source is not a regular file")
	}

	reader, writer := io.Pipe()
	defer reader.Close()
	multipartWriter := multipart.NewWriter(writer)
	go func() {
		var writeErr error
		defer writer.Close()
		if writeErr = multipartWriter.WriteField("command_id", commandID); writeErr != nil {
			_ = writer.CloseWithError(writeErr)
			return
		}
		part, createErr := multipartWriter.CreateFormFile("file", filepathBase(path))
		if createErr != nil {
			_ = writer.CloseWithError(createErr)
			return
		}
		if _, writeErr = io.Copy(part, file); writeErr != nil {
			_ = writer.CloseWithError(writeErr)
			return
		}
		if writeErr = multipartWriter.Close(); writeErr != nil {
			_ = writer.CloseWithError(writeErr)
		}
	}()

	apiPath := "/api/agent/artifacts"
	// The multipart field is the Agent contract. The query copy also keeps
	// compatibility with control servers that validate command ownership before
	// parsing multipart data.
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.server+apiPath+"?command_id="+url.QueryEscape(commandID), reader)
	if err != nil {
		_ = reader.CloseWithError(err)
		return "", err
	}
	request.Header.Set("Content-Type", multipartWriter.FormDataContentType())
	c.setHeaders(request, true)
	response, err := c.httpClient.Do(request)
	if err != nil {
		_ = reader.CloseWithError(err)
		return "", err
	}
	defer response.Body.Close()
	if err := checkResponse(response, http.MethodPost, apiPath); err != nil {
		return "", err
	}
	var uploaded struct {
		ArtifactID string `json:"artifact_id"`
	}
	if err := decodeJSON(response.Body, &uploaded); err != nil {
		return "", fmt.Errorf("decode artifact upload response: %w", err)
	}
	if uploaded.ArtifactID == "" {
		return "", errors.New("artifact upload response did not contain artifact_id")
	}
	return uploaded.ArtifactID, nil
}

func (c *APIClient) doJSON(ctx context.Context, method string, path string, body any, result any, authenticated bool) error {
	var contents []byte
	var err error
	if body != nil {
		contents, err = json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encode agent API request: %w", err)
		}
	}
	request, err := http.NewRequestWithContext(ctx, method, c.server+path, bytes.NewReader(contents))
	if err != nil {
		return err
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	c.setHeaders(request, authenticated)
	response, err := c.httpClient.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNoContent {
		return nil
	}
	if err := checkResponse(response, method, path); err != nil {
		return err
	}
	if result == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 1<<20))
		return nil
	}
	return decodeJSON(response.Body, result)
}

func (c *APIClient) setHeaders(request *http.Request, authenticated bool) {
	request.Header.Set("Accept", "application/json")
	if authenticated {
		request.Header.Set("X-Agent-Token", c.agentToken)
		request.Header.Set("X-Host-ID", strconv.FormatInt(c.hostID, 10))
	}
}

func checkResponse(response *http.Response, method string, path string) error {
	if response.StatusCode >= http.StatusOK && response.StatusCode < http.StatusMultipleChoices {
		return nil
	}
	contents, _ := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	return &APIError{Method: method, Path: path, StatusCode: response.StatusCode, Body: string(contents)}
}

func decodeJSON(reader io.Reader, target any) error {
	decoder := json.NewDecoder(io.LimitReader(reader, 32<<20))
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return errors.New("response contains more than one JSON value")
		}
		return err
	}
	return nil
}

func filepathBase(path string) string {
	// Kept here to make the multipart filename independent of the caller's
	// path representation without exposing any directory components.
	normalized := strings.ReplaceAll(path, "\\", "/")
	if index := strings.LastIndexByte(normalized, '/'); index >= 0 {
		return normalized[index+1:]
	}
	return path
}
