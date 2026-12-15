package control

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"orbit-console/internal/shared"
)

const clusterColumns = `id, name, type, config, enabled, created_at, updated_at`

var (
	clusterPlatforms = map[string]bool{
		"apache":  true,
		"cdh6":    true,
		"cdp7":    true,
		"fi6.5.1": true,
	}
	hiveDatabaseIdentifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	hbaseNamespacePattern  = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)
	hiveNamespacePattern   = regexp.MustCompile(`^[A-Za-z0-9_./-]{1,128}$`)
	hostNamePattern        = regexp.MustCompile(`^[A-Za-z0-9_.:\-\[\]]+$`)
)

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

// clusterForBrowser 移除配置中的凭据密文，只暴露是否已配置密码等元数据。
func clusterForBrowser(cluster shared.Cluster) shared.Cluster {
	cluster.Config = clusterConfigForBrowser(cluster.Type, cluster.Config)
	return cluster
}

func clusterConfigForBrowser(clusterType string, config map[string]any) map[string]any {
	if config == nil {
		return nil
	}
	result := make(map[string]any, len(config))
	for key, value := range config {
		result[key] = value
	}
	password, _ := result["password"].(string)
	ciphertext, _ := result["password_ciphertext"].(string)
	delete(result, "password")
	delete(result, "password_ciphertext")
	delete(result, "clear_password")
	delete(result, "password_configured")
	if clusterType == "hive" {
		result["password_configured"] = password != "" || ciphertext != ""
	}
	return result
}

func (s *Server) handleClusters(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAuth(w, r); !ok {
		return
	}
	query := `SELECT ` + clusterColumns + ` FROM clusters`
	args := make([]any, 0)
	if clusterType := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("type"))); clusterType != "" {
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
		clusters = append(clusters, clusterForBrowser(cluster))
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
	if err := s.prepareClusterSecrets(&cluster, nil); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to protect cluster credentials")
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
	writeJSON(w, http.StatusCreated, clusterForBrowser(created))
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
	writeJSON(w, http.StatusOK, clusterForBrowser(cluster))
}

func (s *Server) handleUpdateCluster(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAuth(w, r, "admin")
	if !ok {
		return
	}
	id := pathID(r, "id")
	existing, err := s.clusterByID(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "cluster not found")
		return
	}
	cluster := existing
	if err := readJSON(r, &cluster); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if strings.ToLower(strings.TrimSpace(cluster.Type)) != existing.Type {
		writeError(w, http.StatusBadRequest, "cluster type cannot be changed")
		return
	}
	if err := validateCluster(&cluster); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.prepareClusterSecrets(&cluster, &existing); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to protect cluster credentials")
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
	writeJSON(w, http.StatusOK, clusterForBrowser(updated))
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
	worker, err := s.onlineWorkerForCluster(cluster)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusConflict, "no online worker supports this cluster type and platform")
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
	writeJSON(w, http.StatusAccepted, workerJobForBrowser(job))
}

func (s *Server) prepareClusterSecrets(cluster *shared.Cluster, existing *shared.Cluster) error {
	if cluster.Config == nil {
		cluster.Config = make(map[string]any)
	}
	if cluster.Type != "hive" {
		delete(cluster.Config, "password_configured")
		return nil
	}
	password, _ := cluster.Config["password"].(string)
	delete(cluster.Config, "password")
	clearPassword, _ := cluster.Config["clear_password"].(bool)
	delete(cluster.Config, "clear_password")
	delete(cluster.Config, "password_configured")
	existingCipher, _ := existingConfigValue(existing, "password_ciphertext")
	existingCipherText, _ := existingCipher.(string)
	switch {
	case clearPassword:
		delete(cluster.Config, "password_ciphertext")
	case password != "":
		ciphertext, err := s.encryptCredentialSecret(password)
		if err != nil {
			return err
		}
		cluster.Config["password_ciphertext"] = base64.StdEncoding.EncodeToString(ciphertext)
	case existingCipherText != "":
		cluster.Config["password_ciphertext"] = existingCipherText
	default:
		delete(cluster.Config, "password_ciphertext")
	}
	// 防止请求直接写入伪造密文
	if raw, ok := cluster.Config["password_ciphertext"]; ok {
		if _, isString := raw.(string); !isString {
			delete(cluster.Config, "password_ciphertext")
		}
	}
	return nil
}

func existingConfigValue(cluster *shared.Cluster, key string) (any, bool) {
	if cluster == nil || cluster.Config == nil {
		return nil, false
	}
	value, ok := cluster.Config[key]
	return value, ok
}

func (s *Server) decryptClusterPassword(cluster shared.Cluster) (string, error) {
	if cluster.Type != "hive" {
		return "", nil
	}
	ciphertext, _ := cluster.Config["password_ciphertext"].(string)
	if ciphertext == "" {
		return "", nil
	}
	raw, err := base64.StdEncoding.DecodeString(ciphertext)
	if err != nil {
		return "", fmt.Errorf("decode hive password ciphertext: %w", err)
	}
	return s.decryptCredentialSecret(raw)
}

func validateCluster(cluster *shared.Cluster) error {
	cluster.Name = strings.TrimSpace(cluster.Name)
	cluster.Type = strings.ToLower(strings.TrimSpace(cluster.Type))
	if cluster.Name == "" || len(cluster.Name) > 100 || containsControlChars(cluster.Name) {
		return fmt.Errorf("invalid cluster name")
	}
	switch cluster.Type {
	case "kudu", "hive", "hdfs", "hbase":
	default:
		return fmt.Errorf("unsupported cluster type: %s", cluster.Type)
	}
	if cluster.Config == nil {
		cluster.Config = make(map[string]any)
	}
	switch cluster.Type {
	case "kudu":
		delete(cluster.Config, "platform")
		masters, _ := cluster.Config["masters"].(string)
		normalized, err := normalizeKuduMasters(masters)
		if err != nil {
			return err
		}
		cluster.Config["masters"] = normalized
		return normalizeKerberosConfig(cluster.Config)
	case "hdfs":
		if err := normalizePlatform(cluster.Config); err != nil {
			return err
		}
		if err := normalizeHdfsClusterConfig(cluster.Config); err != nil {
			return err
		}
		return normalizeKerberosConfig(cluster.Config)
	case "hive":
		if err := normalizePlatform(cluster.Config); err != nil {
			return err
		}
		if err := normalizeHiveClusterConfig(cluster.Config); err != nil {
			return err
		}
		return normalizeKerberosConfig(cluster.Config)
	case "hbase":
		if err := normalizePlatform(cluster.Config); err != nil {
			return err
		}
		if err := normalizeHBaseClusterConfig(cluster.Config); err != nil {
			return err
		}
		return normalizeKerberosConfig(cluster.Config)
	}
	return nil
}

func normalizePlatform(config map[string]any) error {
	value, err := normalizeRequiredString(config, "platform", 32)
	if err != nil {
		return err
	}
	value = strings.ToLower(value)
	if !clusterPlatforms[value] {
		return fmt.Errorf("unsupported platform: %s", value)
	}
	config["platform"] = value
	return nil
}

func normalizeHdfsClusterConfig(config map[string]any) error {
	defaultFS, err := normalizeOptionalString(config, "default_fs", 512)
	if err != nil {
		return err
	}
	if defaultFS != "" && !strings.HasPrefix(defaultFS, "hdfs://") {
		return fmt.Errorf("default_fs must start with hdfs://")
	}
	configPath, err := normalizeOptionalString(config, "config_path", 1024)
	if err != nil {
		return err
	}
	if configPath != "" && !strings.HasPrefix(configPath, "/") {
		return fmt.Errorf("config_path must be an absolute path")
	}
	if defaultFS == "" && configPath == "" {
		return fmt.Errorf("default_fs or config_path is required for HDFS")
	}
	if _, err := normalizeOptionalBool(config, "ha"); err != nil {
		return err
	}
	username, err := normalizeOptionalString(config, "username", 128)
	if err != nil {
		return err
	}
	if username != "" && (strings.ContainsAny(username, " \t") || containsControlChars(username)) {
		return fmt.Errorf("invalid username")
	}
	return normalizeStringList(config, "allowed_paths", 100, func(value string) (string, error) {
		normalized, err := normalizeHdfsPath(value, false)
		if err != nil {
			return "", err
		}
		return normalized, nil
	})
}

func normalizeHiveClusterConfig(config map[string]any) error {
	delete(config, "password_configured")
	configPath, err := normalizeOptionalString(config, "config_path", 1024)
	if err != nil {
		return err
	}
	if configPath != "" && !strings.HasPrefix(configPath, "/") {
		return fmt.Errorf("config_path must be an absolute path")
	}
	ha, err := normalizeOptionalBool(config, "ha")
	if err != nil {
		return err
	}
	if ha {
		quorum, err := normalizeOptionalString(config, "zk_quorum", 1024)
		if err != nil {
			return err
		}
		if quorum == "" && configPath == "" {
			return fmt.Errorf("zk_quorum or config_path is required when Hive HA is enabled")
		}
		if quorum != "" {
			normalized, err := normalizeHostList(quorum)
			if err != nil {
				return fmt.Errorf("invalid zk_quorum: %w", err)
			}
			config["zk_quorum"] = normalized
		}
		platform, _ := config["platform"].(string)
		defaultZkPort := 2181
		if platform == "fi6.5.1" {
			defaultZkPort = 24002
		}
		if _, err := normalizeOptionalPort(config, "zk_port", defaultZkPort, 1, 65535); err != nil {
			return err
		}
		namespace, err := normalizeOptionalString(config, "zk_namespace", 128)
		if err != nil {
			return err
		}
		if namespace == "" {
			config["zk_namespace"] = "hiveserver2"
		} else if !hiveNamespacePattern.MatchString(namespace) {
			return fmt.Errorf("invalid zk_namespace")
		}
	} else {
		address, err := normalizeRequiredString(config, "address", 255)
		if err != nil {
			return fmt.Errorf("address is required for Hive direct connection")
		}
		if !hostNamePattern.MatchString(address) {
			return fmt.Errorf("invalid hive address")
		}
		config["address"] = address
		if _, err := normalizeOptionalPort(config, "port", 10000, 1, 65535); err != nil {
			return err
		}
		delete(config, "zk_quorum")
		delete(config, "zk_port")
		delete(config, "zk_namespace")
	}
	principal, err := normalizeOptionalString(config, "hive_server_principal", 512)
	if err != nil {
		return err
	}
	if principal != "" && strings.ContainsAny(principal, " \t") {
		return fmt.Errorf("hive_server_principal must not contain whitespace")
	}
	qop, err := normalizeOptionalString(config, "sasl_qop", 32)
	if err != nil {
		return err
	}
	if qop != "" {
		qop = strings.ToLower(qop)
		switch qop {
		case "auth", "auth-int", "auth-conf":
			config["sasl_qop"] = qop
		default:
			return fmt.Errorf("invalid sasl_qop")
		}
	}
	username, err := normalizeOptionalString(config, "username", 200)
	if err != nil {
		return err
	}
	if username != "" && containsControlChars(username) {
		return fmt.Errorf("invalid username")
	}
	if raw, ok := config["password"]; ok && raw != nil {
		password, isString := raw.(string)
		if !isString {
			return fmt.Errorf("password must be a string")
		}
		if len(password) > 4096 || containsControlChars(password) {
			return fmt.Errorf("invalid password")
		}
	}
	if raw, ok := config["password_ciphertext"]; ok && raw != nil {
		if _, isString := raw.(string); !isString {
			return fmt.Errorf("invalid password_ciphertext")
		}
	}
	if raw, ok := config["clear_password"]; ok && raw != nil {
		if _, isBool := raw.(bool); !isBool {
			return fmt.Errorf("clear_password must be a boolean")
		}
	}
	zookeeperPrincipal, err := normalizeOptionalString(config, "zookeeper_server_principal", 512)
	if err != nil {
		return err
	}
	if zookeeperPrincipal != "" && strings.ContainsAny(zookeeperPrincipal, " \t") {
		return fmt.Errorf("zookeeper_server_principal must not contain whitespace")
	}
	if err := normalizeStringList(config, "allowed_database_prefixes", 100, func(value string) (string, error) {
		value = strings.TrimSpace(value)
		if !hiveDatabaseIdentifier.MatchString(value) {
			return "", fmt.Errorf("invalid Hive database prefix: %s", value)
		}
		return strings.ToLower(value), nil
	}); err != nil {
		return err
	}
	return nil
}

func normalizeHBaseClusterConfig(config map[string]any) error {
	configDir, err := normalizeOptionalString(config, "config_dir", 1024)
	if err != nil {
		return err
	}
	if configDir != "" && !strings.HasPrefix(configDir, "/") {
		return fmt.Errorf("config_dir must be an absolute path")
	}
	quorum, err := normalizeOptionalString(config, "zookeeper_quorum", 1024)
	if err != nil {
		return err
	}
	if quorum != "" {
		normalized, err := normalizeHostList(quorum)
		if err != nil {
			return fmt.Errorf("invalid zookeeper_quorum: %w", err)
		}
		config["zookeeper_quorum"] = normalized
	}
	if configDir == "" && quorum == "" {
		return fmt.Errorf("config_dir or zookeeper_quorum is required for HBase")
	}
	if _, err := normalizeOptionalPort(config, "zookeeper_port", 2181, 1, 65535); err != nil {
		return err
	}
	znode, err := normalizeOptionalString(config, "znode_parent", 512)
	if err != nil {
		return err
	}
	if znode != "" {
		if !strings.HasPrefix(znode, "/") || containsControlChars(znode) {
			return fmt.Errorf("znode_parent must be an absolute path")
		}
	} else {
		config["znode_parent"] = "/hbase"
	}
	principal, err := normalizeOptionalString(config, "zookeeper_server_principal", 512)
	if err != nil {
		return err
	}
	if principal != "" && strings.ContainsAny(principal, " \t") {
		return fmt.Errorf("zookeeper_server_principal must not contain whitespace")
	}
	if err := normalizeStringList(config, "allowed_namespaces", 100, func(value string) (string, error) {
		value = strings.TrimSpace(value)
		if !hbaseNamespacePattern.MatchString(value) {
			return "", fmt.Errorf("invalid HBase namespace: %s", value)
		}
		return value, nil
	}); err != nil {
		return err
	}
	return nil
}

func normalizeKerberosConfig(config map[string]any) error {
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
		"kerberos_keytab_path":    keytabPath,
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

func normalizeOptionalString(config map[string]any, key string, maxLen int) (string, error) {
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

func normalizeRequiredString(config map[string]any, key string, maxLen int) (string, error) {
	value, err := normalizeOptionalString(config, key, maxLen)
	if err != nil {
		return "", err
	}
	if value == "" {
		return "", fmt.Errorf("%s is required", key)
	}
	return value, nil
}

func normalizeOptionalBool(config map[string]any, key string) (bool, error) {
	raw, ok := config[key]
	if !ok || raw == nil {
		delete(config, key)
		return false, nil
	}
	value, isBool := raw.(bool)
	if !isBool {
		return false, fmt.Errorf("%s must be a boolean", key)
	}
	config[key] = value
	return value, nil
}

func normalizeOptionalPort(config map[string]any, key string, defaultValue, minValue, maxValue int) (int, error) {
	raw, ok := config[key]
	if !ok || raw == nil {
		if defaultValue > 0 {
			config[key] = defaultValue
		} else {
			delete(config, key)
		}
		return defaultValue, nil
	}
	var value int
	switch typed := raw.(type) {
	case float64:
		if typed != float64(int(typed)) {
			return 0, fmt.Errorf("%s must be an integer", key)
		}
		value = int(typed)
	case int:
		value = typed
	case int64:
		value = int(typed)
	case json.Number:
		parsed, err := strconv.Atoi(typed.String())
		if err != nil {
			return 0, fmt.Errorf("%s must be an integer", key)
		}
		value = parsed
	default:
		return 0, fmt.Errorf("%s must be an integer", key)
	}
	if value < minValue || value > maxValue {
		return 0, fmt.Errorf("%s must be between %d and %d", key, minValue, maxValue)
	}
	config[key] = value
	return value, nil
}

func normalizeStringList(config map[string]any, key string, maxItems int, normalize func(string) (string, error)) error {
	raw, ok := config[key]
	if !ok || raw == nil {
		delete(config, key)
		return nil
	}
	items, ok := raw.([]any)
	if !ok {
		if stringsList, isStrings := raw.([]string); isStrings {
			items = make([]any, len(stringsList))
			for index, value := range stringsList {
				items[index] = value
			}
		} else {
			return fmt.Errorf("%s must be an array of strings", key)
		}
	}
	if len(items) > maxItems {
		return fmt.Errorf("%s must not contain more than %d entries", key, maxItems)
	}
	seen := make(map[string]bool)
	normalized := make([]any, 0, len(items))
	for _, item := range items {
		text, isString := item.(string)
		if !isString {
			return fmt.Errorf("%s must be an array of strings", key)
		}
		value, err := normalize(text)
		if err != nil {
			return err
		}
		if seen[value] {
			continue
		}
		seen[value] = true
		normalized = append(normalized, value)
	}
	if len(normalized) == 0 {
		delete(config, key)
		return nil
	}
	config[key] = normalized
	return nil
}

func normalizeHostList(raw string) (string, error) {
	parts := strings.Split(raw, ",")
	normalized := make([]string, 0, len(parts))
	for _, part := range parts {
		value := strings.TrimSpace(part)
		if value == "" {
			return "", fmt.Errorf("empty host")
		}
		if !hostNamePattern.MatchString(value) {
			return "", fmt.Errorf("invalid host: %s", value)
		}
		normalized = append(normalized, value)
	}
	return strings.Join(normalized, ","), nil
}

// normalizeHdfsPath 规范 HDFS 绝对路径并拒绝路径穿越；allowRoot 决定是否接受 "/"。
// 兼容 FileStatus 返回的带 scheme/authority 的 URI 形式（如 hdfs://host:8020/path），统一转为路径部分。
func normalizeHdfsPath(raw string, allowRoot bool) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" || len(value) > 1024 || containsControlChars(value) {
		return "", fmt.Errorf("invalid HDFS path")
	}
	if separator := strings.Index(value, "://"); separator > 0 {
		scheme := strings.ToLower(value[:separator])
		switch scheme {
		case "hdfs", "webhdfs", "swebhdfs", "viewfs":
		default:
			return "", fmt.Errorf("HDFS path must be absolute: %s", value)
		}
		rest := value[separator+3:]
		slash := strings.Index(rest, "/")
		if slash <= 0 || strings.TrimSpace(rest[:slash]) == "" {
			return "", fmt.Errorf("invalid HDFS path: %s", value)
		}
		value = rest[slash:]
	}
	if !strings.HasPrefix(value, "/") {
		return "", fmt.Errorf("HDFS path must be absolute: %s", value)
	}
	for _, segment := range strings.Split(value, "/") {
		if segment == ".." || segment == "." {
			return "", fmt.Errorf("HDFS path must not contain . or .. segments: %s", value)
		}
	}
	cleaned := path.Clean(value)
	if !strings.HasPrefix(cleaned, "/") {
		return "", fmt.Errorf("invalid HDFS path")
	}
	if cleaned == "/" && !allowRoot {
		return "", fmt.Errorf("HDFS root path is not allowed")
	}
	return cleaned, nil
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
