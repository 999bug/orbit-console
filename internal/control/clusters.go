package control

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"orbit-console/internal/shared"
)

const clusterColumns = `id, name, type, config, enabled, created_at, updated_at`

func scanCluster(scanner rowScanner) (shared.Cluster, error) {
	var cluster shared.Cluster
	var config string
	var enabled int
	if err := scanner.Scan(&cluster.ID, &cluster.Name, &cluster.Type, &config, &enabled, &cluster.CreatedAt, &cluster.UpdatedAt); err != nil {
		return cluster, err
	}
	cluster.Enabled = enabled == 1
	if err := decodeJSON(config, &cluster.Config); err != nil {
		return cluster, err
	}
	return cluster, nil
}

func (s *Server) clusterByID(id int64) (shared.Cluster, error) {
	return scanCluster(s.db.QueryRow(`SELECT `+clusterColumns+` FROM clusters WHERE id = ?`, id))
}

func (s *Server) handleClusters(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAuth(w, r); !ok {
		return
	}
	query := `SELECT ` + clusterColumns + ` FROM clusters`
	args := make([]any, 0)
	if clusterType := strings.TrimSpace(r.URL.Query().Get("type")); clusterType != "" {
		query += ` WHERE type = ?`
		args = append(args, clusterType)
	}
	query += ` ORDER BY created_at DESC`
	rows, err := s.db.Query(query, args...)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load clusters")
		return
	}
	defer rows.Close()
	clusters := make([]shared.Cluster, 0)
	for rows.Next() {
		cluster, err := scanCluster(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to decode cluster")
			return
		}
		clusters = append(clusters, cluster)
	}
	writeJSON(w, http.StatusOK, clusters)
}

func (s *Server) handleCreateCluster(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAuth(w, r, "admin")
	if !ok {
		return
	}
	var cluster shared.Cluster
	if err := readJSON(r, &cluster); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if err := validateCluster(&cluster); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	config, _ := json.Marshal(cluster.Config)
	now := time.Now().UTC()
	result, err := s.db.Exec(`INSERT INTO clusters(name, type, config, enabled, created_at, updated_at) VALUES(?, ?, ?, ?, ?, ?)`, cluster.Name, cluster.Type, string(config), boolInt(cluster.Enabled), now, now)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			writeError(w, http.StatusConflict, "cluster name already exists")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to create cluster")
		return
	}
	id, _ := result.LastInsertId()
	created, err := s.clusterByID(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load cluster")
		return
	}
	s.audit(user, r, "cluster.create", "cluster", fmt.Sprint(id), map[string]any{"name": created.Name, "type": created.Type})
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleGetCluster(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAuth(w, r); !ok {
		return
	}
	cluster, err := s.clusterByID(pathID(r, "id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "cluster not found")
		return
	}
	writeJSON(w, http.StatusOK, cluster)
}

func (s *Server) handleUpdateCluster(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAuth(w, r, "admin")
	if !ok {
		return
	}
	id := pathID(r, "id")
	cluster, err := s.clusterByID(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "cluster not found")
		return
	}
	expectedType := cluster.Type
	if err := readJSON(r, &cluster); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if strings.ToLower(strings.TrimSpace(cluster.Type)) != expectedType {
		writeError(w, http.StatusBadRequest, "cluster type cannot be changed")
		return
	}
	if err := validateCluster(&cluster); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	config, _ := json.Marshal(cluster.Config)
	now := time.Now().UTC()
	_, err = s.db.Exec(`UPDATE clusters SET name = ?, type = ?, config = ?, enabled = ?, updated_at = ? WHERE id = ?`, cluster.Name, cluster.Type, string(config), boolInt(cluster.Enabled), now, id)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			writeError(w, http.StatusConflict, "cluster name already exists")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to update cluster")
		return
	}
	s.audit(user, r, "cluster.update", "cluster", fmt.Sprint(id), map[string]any{"name": cluster.Name, "type": cluster.Type})
	updated, err := s.clusterByID(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load updated cluster")
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteCluster(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAuth(w, r, "admin")
	if !ok {
		return
	}
	id := pathID(r, "id")
	result, err := s.db.Exec(`DELETE FROM clusters WHERE id = ?`, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to delete cluster")
		return
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		writeError(w, http.StatusNotFound, "cluster not found")
		return
	}
	s.audit(user, r, "cluster.delete", "cluster", fmt.Sprint(id), nil)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleTestCluster(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAuth(w, r, "admin")
	if !ok {
		return
	}
	cluster, err := s.clusterByID(pathID(r, "id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "cluster not found")
		return
	}
	worker, err := s.onlineWorkerForCapability(cluster.Type)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusConflict, "no online worker supports this cluster type")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to select worker")
		return
	}
	job, err := s.createWorkerJob(user, r, worker.ID, cluster, cluster.Type+".cluster.test", json.RawMessage(`{}`))
	if err != nil {
		writeWorkerJobError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, job)
}

func validateCluster(cluster *shared.Cluster) error {
	cluster.Name = strings.TrimSpace(cluster.Name)
	cluster.Type = strings.ToLower(strings.TrimSpace(cluster.Type))
	if cluster.Name == "" || len(cluster.Name) > 100 {
		return fmt.Errorf("invalid cluster name")
	}
	switch cluster.Type {
	case "kudu", "hive", "hdfs":
	default:
		return fmt.Errorf("unsupported cluster type: %s", cluster.Type)
	}
	if cluster.Config == nil {
		cluster.Config = make(map[string]any)
	}
	if cluster.Type == "kudu" {
		masters, _ := cluster.Config["masters"].(string)
		normalized, err := normalizeKuduMasters(masters)
		if err != nil {
			return err
		}
		cluster.Config["masters"] = normalized
		if err := normalizeKuduKerberosConfig(cluster.Config); err != nil {
			return err
		}
	}
	return nil
}

func normalizeKuduKerberosConfig(config map[string]any) error {
	enabled := false
	if raw, ok := config["kerberos_enabled"]; ok {
		if raw == nil {
			delete(config, "kerberos_enabled")
		} else {
			value, isBool := raw.(bool)
			if !isBool {
				return fmt.Errorf("kerberos_enabled must be a boolean")
			}
			enabled = value
			config["kerberos_enabled"] = value
		}
	}
	principal, err := normalizeKerberosString(config, "kerberos_principal", 512)
	if err != nil {
		return err
	}
	if strings.ContainsAny(principal, " \t") {
		return fmt.Errorf("kerberos_principal must not contain whitespace")
	}
	keytabPath, err := normalizeKerberosString(config, "kerberos_keytab_path", 1024)
	if err != nil {
		return err
	}
	krb5ConfPath, err := normalizeKerberosString(config, "kerberos_krb5_conf_path", 1024)
	if err != nil {
		return err
	}
	for name, value := range map[string]string{
		"kerberos_keytab_path":     keytabPath,
		"kerberos_krb5_conf_path": krb5ConfPath,
	} {
		if value == "" {
			continue
		}
		if !strings.HasPrefix(value, "/") {
			return fmt.Errorf("%s must be an absolute path", name)
		}
	}
	if enabled {
		if principal == "" {
			return fmt.Errorf("kerberos_principal is required when Kerberos is enabled")
		}
		if keytabPath == "" {
			return fmt.Errorf("kerberos_keytab_path is required when Kerberos is enabled")
		}
	}
	return nil
}

func normalizeKerberosString(config map[string]any, key string, maxLen int) (string, error) {
	raw, ok := config[key]
	if !ok || raw == nil {
		delete(config, key)
		return "", nil
	}
	value, isString := raw.(string)
	if !isString {
		return "", fmt.Errorf("%s must be a string", key)
	}
	value = strings.TrimSpace(value)
	if len(value) > maxLen || containsControlChars(value) {
		return "", fmt.Errorf("invalid %s", key)
	}
	if value == "" {
		delete(config, key)
		return "", nil
	}
	config[key] = value
	return value, nil
}

func containsControlChars(value string) bool {
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func normalizeKuduMasters(raw string) (string, error) {
	parts := strings.Split(raw, ",")
	normalized := make([]string, 0, len(parts))
	for _, part := range parts {
		address := strings.TrimSpace(part)
		if address == "" {
			return "", fmt.Errorf("kudu masters must not contain empty addresses")
		}
		host, portText, err := net.SplitHostPort(address)
		if err != nil || strings.TrimSpace(host) == "" {
			return "", fmt.Errorf("invalid kudu master address: %s", address)
		}
		port, err := strconv.Atoi(portText)
		if err != nil || port < 1 || port > 65535 {
			return "", fmt.Errorf("invalid kudu master port: %s", address)
		}
		normalized = append(normalized, net.JoinHostPort(host, portText))
	}
	return strings.Join(normalized, ","), nil
}
