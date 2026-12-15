package control

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"orbit-console/internal/shared"

	"github.com/golang-jwt/jwt/v5"
)

type Config struct {
	Listen           string
	DataDir          string
	PublicURL        string
	AdminUsername    string
	AdminPassword    string
	AgentBinDir      string
	WorkerJarPath    string
	WorkerJarDir     string
	WorkerJarBaseURL string
	Version          string
}

type authUser struct {
	ID             int64  `json:"id"`
	Username       string `json:"username"`
	Role           string `json:"role"`
	SessionVersion int64  `json:"-"`
}

type Server struct {
	cfg         Config
	db          *sql.DB
	jwtSecret   string
	httpServer  *http.Server
	commandLock sync.Mutex
	workerJarMu sync.Mutex
	commandWait map[string]chan shared.CommandResult
	done        chan struct{}
	closeOnce   sync.Once
	background  sync.WaitGroup
}

type rowScanner interface {
	Scan(dest ...any) error
}

func NewServer(cfg Config) (*Server, error) {
	if cfg.Listen == "" {
		cfg.Listen = ":8080"
	}
	if cfg.DataDir == "" {
		cfg.DataDir = "./data"
	}
	if cfg.PublicURL == "" {
		cfg.PublicURL = "http://localhost:8080"
	}
	if cfg.AgentBinDir == "" {
		cfg.AgentBinDir = "./bin"
	}
	if cfg.WorkerJarPath == "" {
		cfg.WorkerJarPath = filepath.Join(cfg.AgentBinDir, "hadoop-worker.jar")
	}
	if cfg.WorkerJarDir == "" {
		cfg.WorkerJarDir = filepath.Dir(cfg.WorkerJarPath)
	}
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return nil, err
	}
	for _, dir := range []string{"artifacts", "logs"} {
		if err := os.MkdirAll(filepath.Join(cfg.DataDir, dir), 0o700); err != nil {
			return nil, err
		}
	}
	databasePath := filepath.Join(cfg.DataDir, "orbit-console.db")
	if _, err := os.Stat(databasePath); os.IsNotExist(err) {
		legacyPath := filepath.Join(cfg.DataDir, "file-console.db")
		if _, legacyErr := os.Stat(legacyPath); legacyErr == nil {
			databasePath = legacyPath
		}
	}
	db, err := openDatabase(databasePath)
	if err != nil {
		return nil, err
	}
	generatedPassword, err := ensureAdmin(db, cfg.AdminUsername, cfg.AdminPassword)
	if err != nil {
		db.Close()
		return nil, err
	}
	if generatedPassword != "" {
		log.Printf("initial admin password: %s", generatedPassword)
	}
	secret, err := getOrCreateSecret(db)
	if err != nil {
		db.Close()
		return nil, err
	}
	s := &Server{
		cfg:         cfg,
		db:          db,
		jwtSecret:   secret,
		commandWait: make(map[string]chan shared.CommandResult),
		done:        make(chan struct{}),
	}
	if err := s.recoverWorkerState(); err != nil {
		db.Close()
		return nil, fmt.Errorf("recover worker state: %w", err)
	}
	s.httpServer = &http.Server{
		Addr:              cfg.Listen,
		Handler:           s.routes(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       90 * time.Second,
		MaxHeaderBytes:    2 << 20,
	}
	s.background.Add(2)
	go func() {
		defer s.background.Done()
		s.cleanupLoop()
	}()
	go func() {
		defer s.background.Done()
		s.kuduMaintenanceLoop()
	}()
	return s, nil
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("POST /api/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/auth/logout", s.handleLogout)
	mux.HandleFunc("GET /api/auth/me", s.handleMe)
	mux.HandleFunc("GET /api/dashboard", s.handleDashboard)

	mux.HandleFunc("GET /api/hosts", s.handleHosts)
	mux.HandleFunc("POST /api/hosts", s.handleCreateHost)
	mux.HandleFunc("GET /api/hosts/{id}", s.handleGetHost)
	mux.HandleFunc("PUT /api/hosts/{id}", s.handleUpdateHost)
	mux.HandleFunc("DELETE /api/hosts/{id}", s.handleDeleteHost)
	mux.HandleFunc("POST /api/hosts/{id}/ssh-test", s.handleSSHTest)
	mux.HandleFunc("POST /api/hosts/{id}/provision", s.handleProvision)
	mux.HandleFunc("POST /api/hosts/{id}/upgrade", s.handleUpgrade)
	mux.HandleFunc("POST /api/hosts/{id}/repair-permissions", s.handleRepairPermissions)
	mux.HandleFunc("GET /api/hosts/{id}/install-command", s.handleInstallCommand)
	mux.HandleFunc("POST /api/hosts/quick-add", s.handleQuickAddHost)

	mux.HandleFunc("GET /api/ssh-credentials", s.handleSSHCredentials)
	mux.HandleFunc("POST /api/ssh-credentials", s.handleCreateSSHCredential)
	mux.HandleFunc("DELETE /api/ssh-credentials/{id}", s.handleDeleteSSHCredential)
	mux.HandleFunc("POST /api/ssh-test", s.handleGenericSSHTest)

	mux.HandleFunc("GET /api/hosts/{id}/files", s.handleFileList)
	mux.HandleFunc("POST /api/hosts/{id}/files/mkdir", s.handleFileMkdir)
	mux.HandleFunc("POST /api/hosts/{id}/files/rename", s.handleFileRename)
	mux.HandleFunc("DELETE /api/hosts/{id}/files", s.handleFileDelete)
	mux.HandleFunc("GET /api/hosts/{id}/files/content", s.handleFileContent)
	mux.HandleFunc("PUT /api/hosts/{id}/files/content", s.handleFileWrite)
	mux.HandleFunc("POST /api/hosts/{id}/files/upload", s.handleFileUpload)
	mux.HandleFunc("GET /api/hosts/{id}/files/download", s.handleFileDownload)

	mux.HandleFunc("GET /api/tasks", s.handleTasks)
	mux.HandleFunc("POST /api/tasks", s.handleCreateTask)
	mux.HandleFunc("GET /api/tasks/{id}", s.handleGetTask)
	mux.HandleFunc("PUT /api/tasks/{id}", s.handleUpdateTask)
	mux.HandleFunc("DELETE /api/tasks/{id}", s.handleDeleteTask)
	mux.HandleFunc("POST /api/tasks/{id}/run", s.handleRunTask)

	mux.HandleFunc("GET /api/runs", s.handleRuns)
	mux.HandleFunc("GET /api/runs/{id}", s.handleGetRun)
	mux.HandleFunc("GET /api/audit", s.handleAudit)
	mux.HandleFunc("GET /api/artifacts/{id}/content", s.handleArtifactContent)

	mux.HandleFunc("GET /api/workers", s.handleWorkers)
	mux.HandleFunc("POST /api/workers", s.handleCreateWorker)
	mux.HandleFunc("GET /api/workers/{id}", s.handleGetWorker)
	mux.HandleFunc("GET /api/workers/{id}/logs", s.handleWorkerLogs)
	mux.HandleFunc("DELETE /api/workers/{id}", s.handleDeleteWorker)
	mux.HandleFunc("GET /api/workers/{id}/jobs", s.handleWorkerJobs)
	mux.HandleFunc("POST /api/workers/{id}/jobs", s.handleWorkerJobs)
	mux.HandleFunc("POST /api/workers/{id}/provision", s.handleProvisionWorker)
	mux.HandleFunc("POST /api/hosts/{id}/worker", s.handleProvisionHostWorker)

	mux.HandleFunc("GET /api/clusters", s.handleClusters)
	mux.HandleFunc("POST /api/clusters", s.handleCreateCluster)
	mux.HandleFunc("GET /api/clusters/{id}", s.handleGetCluster)
	mux.HandleFunc("PUT /api/clusters/{id}", s.handleUpdateCluster)
	mux.HandleFunc("DELETE /api/clusters/{id}", s.handleDeleteCluster)
	mux.HandleFunc("POST /api/clusters/{id}/test", s.handleTestCluster)

	mux.HandleFunc("GET /api/jobs", s.handleJobs)
	mux.HandleFunc("GET /api/jobs/{id}", s.handleGetJob)
	mux.HandleFunc("POST /api/jobs/{id}/cancel", s.handleCancelJob)

	mux.HandleFunc("GET /api/test-schedules", s.handleTestSchedules)
	mux.HandleFunc("POST /api/test-schedules", s.handleCreateTestSchedule)
	mux.HandleFunc("PUT /api/test-schedules/{id}", s.handleUpdateTestSchedule)
	mux.HandleFunc("DELETE /api/test-schedules/{id}", s.handleDeleteTestSchedule)
	mux.HandleFunc("POST /api/test-schedules/{id}/run", s.handleRunTestSchedule)
	mux.HandleFunc("POST /api/test-schedules/{id}/toggle", s.handleToggleTestSchedule)
	mux.HandleFunc("GET /api/test-schedules/{id}/runs", s.handleTestScheduleRuns)

	mux.HandleFunc("GET /api/kudu/test-schedules", s.handleKuduTestSchedules)
	mux.HandleFunc("POST /api/kudu/test-schedules", s.handleCreateKuduTestSchedule)
	mux.HandleFunc("PUT /api/kudu/test-schedules/{id}", s.handleUpdateKuduTestSchedule)
	mux.HandleFunc("DELETE /api/kudu/test-schedules/{id}", s.handleDeleteKuduTestSchedule)
	mux.HandleFunc("POST /api/kudu/test-schedules/{id}/run", s.handleRunKuduTestSchedule)
	mux.HandleFunc("POST /api/kudu/test-schedules/{id}/toggle", s.handleToggleKuduTestSchedule)
	mux.HandleFunc("GET /api/kudu/test-schedules/{id}/runs", s.handleKuduTestScheduleRuns)

	mux.HandleFunc("POST /api/worker/enroll", s.handleWorkerEnroll)
	mux.HandleFunc("POST /api/worker/heartbeat", s.handleWorkerHeartbeat)
	mux.HandleFunc("GET /api/worker/jobs/next", s.handleWorkerNextJob)
	mux.HandleFunc("PATCH /api/worker/jobs/{id}/progress", s.handleWorkerJobProgress)
	mux.HandleFunc("POST /api/worker/jobs/{id}/result", s.handleWorkerJobResult)
	mux.HandleFunc("GET /api/worker/download", s.handleWorkerDownload)

	mux.HandleFunc("POST /api/agent/enroll", s.handleAgentEnroll)
	mux.HandleFunc("POST /api/agent/heartbeat", s.handleAgentHeartbeat)
	mux.HandleFunc("GET /api/agent/commands/next", s.handleAgentNextCommand)
	mux.HandleFunc("POST /api/agent/commands/{id}/result", s.handleAgentCommandResult)
	mux.HandleFunc("POST /api/agent/runs", s.handleAgentRunReport)
	mux.HandleFunc("GET /api/agent/artifacts/{id}/content", s.handleAgentArtifactContent)
	mux.HandleFunc("POST /api/agent/artifacts", s.handleAgentArtifactUpload)
	mux.HandleFunc("GET /api/agent/download/{token}", s.handleAgentDownload)
	mux.HandleFunc("GET /install-agent.sh", s.handleInstallScript)
	mux.HandleFunc("GET /install-agent.ps1", s.handleInstallAgentPs1)
	mux.HandleFunc("GET /install-worker.sh", s.handleWorkerInstallScript)
	mux.HandleFunc("/", s.handleSPA)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		defer func() {
			if recovered := recover(); recovered != nil {
				log.Printf("panic: %v", recovered)
				writeError(w, http.StatusInternalServerError, "internal server error")
			}
			if strings.HasPrefix(r.URL.Path, "/api/") {
				log.Printf("%s %s %s", r.Method, r.URL.Path, time.Since(start))
			}
		}()
		mux.ServeHTTP(w, r)
	})
}

func (s *Server) ListenAndServe() error {
	errCh := make(chan error, 1)
	go func() { errCh <- s.httpServer.ListenAndServe() }()
	log.Printf("Orbit Console %s listening on %s", s.cfg.Version, s.cfg.Listen)
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-sigCh:
		log.Printf("shutting down; press Ctrl+C again to force exit")
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		go func() {
			select {
			case <-sigCh:
				log.Printf("second interrupt received, forcing exit")
				os.Exit(1)
			case <-ctx.Done():
			}
		}()
		if err := s.httpServer.Shutdown(ctx); err != nil {
			log.Printf("graceful shutdown incomplete: %v", err)
		}
		return nil
	}
}

func (s *Server) Close() error {
	s.closeOnce.Do(func() { close(s.done) })
	s.background.Wait()
	return s.db.Close()
}

func (s *Server) cleanupLoop() {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-ticker.C:
			now := time.Now().UTC()
			type expiredArtifact struct {
				id   string
				path string
			}
			var expired []expiredArtifact
			if rows, err := s.db.Query(`SELECT id, path FROM artifacts WHERE expires_at < ?`, now); err == nil {
				for rows.Next() {
					var item expiredArtifact
					if err := rows.Scan(&item.id, &item.path); err == nil {
						expired = append(expired, item)
					}
				}
				_ = rows.Close()
			}
			for _, item := range expired {
				if err := os.Remove(item.path); err != nil && !errors.Is(err, os.ErrNotExist) {
					log.Printf("remove expired artifact %s: %v", item.id, err)
					continue
				}
				_, _ = s.db.Exec(`DELETE FROM artifacts WHERE id = ?`, item.id)
			}
			_, _ = s.db.Exec(`UPDATE commands SET status = 'expired', updated_at = ? WHERE status IN ('pending', 'dispatched') AND expires_at < ?`, now, now)
			_, _ = s.db.Exec(`DELETE FROM commands WHERE created_at < ?`, time.Now().Add(-7*24*time.Hour).UTC())
			_, _ = s.db.Exec(`DELETE FROM worker_jobs WHERE created_at < ? AND status IN ('success', 'failed', 'canceled')`, time.Now().Add(-7*24*time.Hour).UTC())
		}
	}
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func readJSON(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, 4<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	return nil
}

func pathID(r *http.Request, name string) int64 {
	var id int64
	_, _ = fmt.Sscan(r.PathValue(name), &id)
	return id
}

func clientIP(r *http.Request) string {
	if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
		return strings.TrimSpace(strings.Split(forwarded, ",")[0])
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}

func (s *Server) requireAuth(w http.ResponseWriter, r *http.Request, roles ...string) (authUser, bool) {
	token := ""
	if cookie, err := r.Cookie("orbit_session"); err == nil {
		token = cookie.Value
	}
	if token == "" {
		authorization := r.Header.Get("Authorization")
		if strings.HasPrefix(authorization, "Bearer ") {
			token = strings.TrimPrefix(authorization, "Bearer ")
		}
	}
	if token == "" {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return authUser{}, false
	}
	claims := jwt.MapClaims{}
	parsed, err := jwt.ParseWithClaims(token, claims, func(token *jwt.Token) (any, error) {
		if token.Method != jwt.SigningMethodHS256 {
			return nil, fmt.Errorf("unexpected signing method")
		}
		return []byte(s.jwtSecret), nil
	}, jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired())
	if err != nil || !parsed.Valid {
		writeError(w, http.StatusUnauthorized, "invalid session")
		return authUser{}, false
	}
	idFloat, ok := claims["sub"].(float64)
	versionFloat, versionOK := claims["sv"].(float64)
	if !ok || !versionOK {
		writeError(w, http.StatusUnauthorized, "invalid session")
		return authUser{}, false
	}
	user := authUser{}
	if err := s.db.QueryRow(`SELECT id, username, role, session_version FROM users WHERE id = ?`, int64(idFloat)).Scan(&user.ID, &user.Username, &user.Role, &user.SessionVersion); err != nil {
		writeError(w, http.StatusUnauthorized, "invalid session")
		return authUser{}, false
	}
	if user.SessionVersion != int64(versionFloat) {
		writeError(w, http.StatusUnauthorized, "session has been revoked")
		return authUser{}, false
	}
	if len(roles) > 0 {
		allowed := false
		for _, role := range roles {
			if subtle.ConstantTimeCompare([]byte(user.Role), []byte(role)) == 1 {
				allowed = true
			}
		}
		if !allowed {
			writeError(w, http.StatusForbidden, "insufficient permissions")
			return authUser{}, false
		}
	}
	return user, true
}

func (s *Server) audit(user authUser, r *http.Request, action, targetType, targetID string, detail any) {
	payload, _ := json.Marshal(detail)
	_, _ = s.db.Exec(`INSERT INTO audit_logs(user_id, username, action, target_type, target_id, detail, ip) VALUES(?, ?, ?, ?, ?, ?, ?)`,
		user.ID, user.Username, action, targetType, targetID, string(payload), clientIP(r))
}

func (s *Server) registerCommandWaiter(id string) chan shared.CommandResult {
	ch := make(chan shared.CommandResult, 1)
	s.commandLock.Lock()
	s.commandWait[id] = ch
	s.commandLock.Unlock()
	return ch
}

func (s *Server) unregisterCommandWaiter(id string) {
	s.commandLock.Lock()
	delete(s.commandWait, id)
	s.commandLock.Unlock()
}

func (s *Server) completeCommand(id string, result shared.CommandResult) {
	s.commandLock.Lock()
	ch := s.commandWait[id]
	s.commandLock.Unlock()
	if ch != nil {
		select {
		case ch <- result:
		default:
		}
	}
}

func (s *Server) executeCommand(hostID int64, commandType string, payload any, timeout time.Duration) (json.RawMessage, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	id, err := randomToken("cmd_", 16)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	_, err = s.db.Exec(`INSERT INTO commands(id, host_id, type, payload, expires_at) VALUES(?, ?, ?, ?, ?)`, id, hostID, commandType, string(raw), now.Add(timeout+time.Minute))
	if err != nil {
		return nil, err
	}
	waiter := s.registerCommandWaiter(id)
	defer s.unregisterCommandWaiter(id)
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case result := <-waiter:
		if result.Status != "success" {
			return nil, errors.New(result.Error)
		}
		return result.Result, nil
	case <-timer.C:
		_, _ = s.db.Exec(`UPDATE commands SET status = 'expired', updated_at = ? WHERE id = ?`, time.Now().UTC(), id)
		return nil, fmt.Errorf("agent did not respond within %s", timeout)
	}
}

func (s *Server) hostOnline(hostID int64) bool {
	var lastSeen time.Time
	var enrolled string
	err := s.db.QueryRow(`SELECT last_seen_at, agent_token_hash FROM hosts WHERE id = ?`, hostID).Scan(&lastSeen, &enrolled)
	return err == nil && enrolled != "" && time.Since(lastSeen) < 45*time.Second
}

func (s *Server) version() string {
	if s.cfg.Version == "" {
		return runtime.Version()
	}
	return s.cfg.Version
}
