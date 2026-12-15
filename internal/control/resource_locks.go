package control

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode"

	"orbit-console/internal/shared"
)

type kuduResourceRequirement struct {
	ClusterID int64
	Key       string
}

type workerJobEnvelope struct {
	Cluster       shared.Cluster  `json:"cluster"`
	TargetCluster *shared.Cluster `json:"target_cluster,omitempty"`
	Request       json.RawMessage `json:"request"`
}

type tableJobPayload struct {
	Table   string `json:"table"`
	Name    string `json:"name"`
	NewName string `json:"newName"`
}

type dropTablesJobPayload struct {
	Mode  string `json:"mode"`
	Value string `json:"value"`
}

type testRunJobPayload struct {
	Tables  []string        `json:"tables"`
	Actions json.RawMessage `json:"actions"`
}

type compareRunJobPayload struct {
	Mode            string `json:"mode"`
	LeftTable       string `json:"left_table"`
	RightTable      string `json:"right_table"`
	LeftDB          string `json:"left_db"`
	RightDB         string `json:"right_db"`
	Prefix          string `json:"prefix"`
	CompareData     *bool  `json:"compare_data"`
	MaxRows         *int   `json:"max_rows"`
	SampleLimit     *int   `json:"sample_limit"`
	TargetClusterID int64  `json:"target_cluster_id"`
}

func (s *Server) prepareWorkerJobPayloadTx(tx *sql.Tx, cluster shared.Cluster, operation string, payload json.RawMessage) ([]byte, []kuduResourceRequirement, error) {
	if cluster.Type == "hive" && cluster.Config != nil {
		if password, ok := cluster.Config["password"].(string); ok && password != "" {
			ciphertext, err := s.encryptCredentialSecret(password)
			if err != nil {
				return nil, nil, fmt.Errorf("failed to protect cluster credentials")
			}
			config := make(map[string]any, len(cluster.Config))
			for key, value := range cluster.Config {
				config[key] = value
			}
			delete(config, "password")
			config["password_ciphertext"] = base64.StdEncoding.EncodeToString(ciphertext)
			cluster.Config = config
		}
	}
	envelope := workerJobEnvelope{Cluster: cluster, Request: payload}
	locks, err := workerJobResourceRequirements(cluster, operation, payload)
	if err != nil {
		return nil, nil, err
	}
	if operation == "kudu.compare.run" {
		var request compareRunJobPayload
		if err := json.Unmarshal(payload, &request); err != nil {
			return nil, nil, invalidJob("invalid compare payload")
		}
		target, err := scanCluster(tx.QueryRow(`SELECT `+clusterColumns+` FROM clusters WHERE id = ?`, request.TargetClusterID))
		if err != nil {
			return nil, nil, invalidJob("target cluster not found")
		}
		if target.Type != "kudu" {
			return nil, nil, invalidJob("target cluster must be a Kudu cluster")
		}
		if !target.Enabled {
			return nil, nil, invalidJob("target cluster is disabled")
		}
		envelope.TargetCluster = &target
		locks, err = compareResourceRequirements(cluster.ID, target.ID, request)
		if err != nil {
			return nil, nil, err
		}
	}
	encoded, err := json.Marshal(envelope)
	if err != nil {
		return nil, nil, invalidJob("failed to encode job payload")
	}
	return encoded, locks, nil
}

func canonicalizeWorkerJobOperation(operation string, payload json.RawMessage) (string, json.RawMessage, error) {
	var mode, field string
	switch operation {
	case "kudu.db.drop":
		mode, field = "DB", "db"
	case "kudu.table.drop_prefix":
		mode, field = "PREFIX", "prefix"
	case "kudu.table.drop_suffix":
		mode, field = "SUFFIX", "suffix"
	default:
		return operation, payload, nil
	}
	var request map[string]json.RawMessage
	if err := json.Unmarshal(payload, &request); err != nil || request == nil {
		return "", nil, invalidJob("invalid table drop payload")
	}
	value := request[field]
	delete(request, field)
	request["mode"], _ = json.Marshal(mode)
	request["value"] = value
	canonical, err := json.Marshal(request)
	if err != nil {
		return "", nil, invalidJob("invalid table drop payload")
	}
	return "kudu.tables.drop", canonical, nil
}

func workerJobResourceRequirements(cluster shared.Cluster, operation string, payload json.RawMessage) ([]kuduResourceRequirement, error) {
	if strings.HasPrefix(operation, "hdfs.") || strings.HasPrefix(operation, "hive.") || strings.HasPrefix(operation, "hbase.") {
		return datasourceResourceRequirements(cluster, operation, payload)
	}
	clusterID := cluster.ID
	switch operation {
	case "kudu.table.create":
		var request tableJobPayload
		if err := json.Unmarshal(payload, &request); err != nil {
			return nil, invalidJob("invalid table job payload")
		}
		name, err := kuduResourceName("t", request.Name)
		if err != nil {
			return nil, err
		}
		return []kuduResourceRequirement{{ClusterID: clusterID, Key: name}}, nil
	case "kudu.table.drop", "kudu.table.rename", "kudu.table.columns.add", "kudu.table.columns.drop", "kudu.rows.mutate", "kudu.table.truncate", "kudu.table.replicas":
		var request tableJobPayload
		if err := json.Unmarshal(payload, &request); err != nil {
			return nil, invalidJob("invalid table job payload")
		}
		table, err := kuduResourceName("t", request.Table)
		if err != nil {
			if operation == "kudu.table.replicas" && strings.TrimSpace(request.Table) == "" {
				return nil, nil
			}
			return nil, err
		}
		locks := []kuduResourceRequirement{{ClusterID: clusterID, Key: table}}
		if operation == "kudu.table.rename" {
			name, err := kuduResourceName("t", request.NewName)
			if err != nil {
				return nil, err
			}
			locks = append(locks, kuduResourceRequirement{ClusterID: clusterID, Key: name})
		}
		return locks, nil
	case "kudu.tables.drop":
		var request dropTablesJobPayload
		if err := json.Unmarshal(payload, &request); err != nil {
			return nil, invalidJob("invalid table drop payload")
		}
		request.Mode = strings.ToUpper(strings.TrimSpace(request.Mode))
		var kind string
		switch request.Mode {
		case "DB":
			kind = "d"
		case "PREFIX":
			kind = "p"
		case "SUFFIX":
			kind = "s"
		default:
			return nil, invalidJob("table drop mode must be DB, PREFIX or SUFFIX")
		}
		key, err := kuduResourceName(kind, request.Value)
		if err != nil {
			return nil, err
		}
		return []kuduResourceRequirement{{ClusterID: clusterID, Key: key}}, nil
	case "kudu.test.run":
		var request testRunJobPayload
		if err := json.Unmarshal(payload, &request); err != nil {
			return nil, invalidJob("invalid test payload")
		}
		if len(request.Tables) == 0 {
			var actions shared.KuduTestActions
			_ = json.Unmarshal(request.Actions, &actions)
			if !actions.CreateTables {
				return nil, invalidJob("at least one table is required")
			}
			return nil, nil
		}
		if len(request.Tables) > kuduTestMaxTables {
			return nil, invalidJob(fmt.Sprintf("at most %d tables can be tested", kuduTestMaxTables))
		}
		locks := make([]kuduResourceRequirement, 0, len(request.Tables))
		for _, value := range request.Tables {
			key, err := kuduResourceName("t", value)
			if err != nil {
				return nil, err
			}
			locks = append(locks, kuduResourceRequirement{ClusterID: clusterID, Key: key})
		}
		return locks, nil
	case "kudu.tables.autocreate":
		var request shared.KuduAutoCreateRequest
		if err := json.Unmarshal(payload, &request); err != nil {
			return nil, invalidJob("invalid auto create payload")
		}
		if _, err := normalizeKuduAutoCreateRequest(request); err != nil {
			return nil, invalidJob(err.Error())
		}
		return nil, nil
	default:
		return nil, nil
	}
}

func compareResourceRequirements(leftClusterID, rightClusterID int64, request compareRunJobPayload) ([]kuduResourceRequirement, error) {
	request.Mode = strings.ToUpper(strings.TrimSpace(request.Mode))
	if request.Mode == "" {
		request.Mode = "TABLE"
	}
	if request.MaxRows != nil && *request.MaxRows < 0 || request.SampleLimit != nil && *request.SampleLimit < 0 {
		return nil, invalidJob("compare limits must not be negative")
	}
	switch request.Mode {
	case "TABLE":
		left, err := kuduResourceName("t", request.LeftTable)
		if err != nil {
			return nil, err
		}
		right, err := kuduResourceName("t", request.RightTable)
		if err != nil {
			return nil, err
		}
		return []kuduResourceRequirement{{ClusterID: leftClusterID, Key: left}, {ClusterID: rightClusterID, Key: right}}, nil
	case "DATABASE":
		left, err := kuduResourceName("d", request.LeftDB)
		if err != nil {
			return nil, err
		}
		right, err := kuduResourceName("d", request.RightDB)
		if err != nil {
			return nil, err
		}
		return []kuduResourceRequirement{{ClusterID: leftClusterID, Key: left}, {ClusterID: rightClusterID, Key: right}}, nil
	case "PREFIX":
		left, err := kuduResourceName("d", request.LeftDB)
		if err != nil {
			return nil, err
		}
		right, err := kuduResourceName("p", request.Prefix)
		if err != nil {
			return nil, err
		}
		return []kuduResourceRequirement{{ClusterID: leftClusterID, Key: left}, {ClusterID: rightClusterID, Key: right}}, nil
	default:
		return nil, invalidJob("compare mode must be TABLE, DATABASE or PREFIX")
	}
}

func kuduResourceName(kind, value string) (string, error) {
	value = strings.TrimSpace(value)
	if len(value) >= len("impala::") && strings.EqualFold(value[:len("impala::")], "impala::") {
		value = strings.TrimSpace(value[len("impala::"):])
	}
	if value == "" || len(value) > 255 || strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return "", invalidJob(fmt.Sprintf("invalid Kudu resource %s:%s", kind, value))
	}
	return kind + ":" + value, nil
}

func acquireResourceLocksTx(tx *sql.Tx, jobID string, requirements []kuduResourceRequirement, now time.Time) error {
	if len(requirements) == 0 {
		return nil
	}
	rows, err := tx.Query(`SELECT cluster_id, resource_key, job_id FROM kudu_resource_locks`)
	if err != nil {
		return err
	}
	type heldLock struct {
		clusterID int64
		key       string
		jobID     string
	}
	held := make([]heldLock, 0)
	for rows.Next() {
		var lock heldLock
		if err := rows.Scan(&lock.clusterID, &lock.key, &lock.jobID); err != nil {
			rows.Close()
			return err
		}
		held = append(held, lock)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	seen := make(map[string]bool)
	for _, requirement := range requirements {
		dedupKey := fmt.Sprintf("%d\x00%s", requirement.ClusterID, requirement.Key)
		if seen[dedupKey] {
			continue
		}
		seen[dedupKey] = true
		for _, lock := range held {
			if lock.clusterID == requirement.ClusterID && lock.jobID != jobID && resourceKeysOverlap(lock.key, requirement.Key) {
				return jobConflict(fmt.Sprintf("resources are locked by another job: %s", requirement.Key))
			}
		}
	}
	for _, requirement := range requirements {
		dedupKey := fmt.Sprintf("%d\x00%s", requirement.ClusterID, requirement.Key)
		if !seen[dedupKey] {
			continue
		}
		seen[dedupKey] = false
		if _, err := tx.Exec(`INSERT INTO kudu_resource_locks(cluster_id, resource_key, job_id, acquired_at) VALUES(?, ?, ?, ?)`, requirement.ClusterID, requirement.Key, jobID, now); err != nil {
			return err
		}
	}
	return nil
}

func releaseResourceLocksTx(tx *sql.Tx, jobID string) error {
	_, err := tx.Exec(`DELETE FROM kudu_resource_locks WHERE job_id = ?`, jobID)
	return err
}

func kuduResourceKeysOverlap(left, right string) bool {
	if left == right {
		return true
	}
	leftKind, leftValue, leftOK := strings.Cut(left, ":")
	rightKind, rightValue, rightOK := strings.Cut(right, ":")
	if !leftOK || !rightOK || leftValue == "" || rightValue == "" {
		return false
	}
	if leftKind > rightKind {
		leftKind, rightKind = rightKind, leftKind
		leftValue, rightValue = rightValue, leftValue
	}
	switch leftKind + rightKind {
	case "tt":
		return false
	case "dt":
		return leftValue == rightValue || strings.HasPrefix(rightValue, leftValue+".")
	case "pt":
		return strings.HasPrefix(rightValue, leftValue)
	case "st":
		return strings.HasSuffix(rightValue, leftValue)
	case "dd":
		return strings.HasPrefix(leftValue, rightValue+".") || strings.HasPrefix(rightValue, leftValue+".")
	case "dp":
		return strings.HasPrefix(leftValue, rightValue) || strings.HasPrefix(rightValue, leftValue+".")
	case "ds":
		return true
	case "pp":
		return strings.HasPrefix(leftValue, rightValue) || strings.HasPrefix(rightValue, leftValue)
	case "ps":
		return true
	case "ss":
		return strings.HasSuffix(leftValue, rightValue) || strings.HasSuffix(rightValue, leftValue)
	default:
		return false
	}
}
