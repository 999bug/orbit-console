package control

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"orbit-console/internal/shared"
)

var (
	jobIdentifierPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	jobNamePattern       = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)
)

type genericJob struct {
	Path        string          `json:"path"`
	Destination string          `json:"destination"`
	Confirm     string          `json:"confirm"`
	Recursive   bool            `json:"recursive"`
	Database    string          `json:"database"`
	Table       string          `json:"table"`
	NewName     string          `json:"new_name"`
	NewDatabase string          `json:"new_database"`
	Namespace   string          `json:"namespace"`
	Targets     []string        `json:"targets"`
	Actions     json.RawMessage `json:"actions"`
	Column      struct {
		Name string `json:"name"`
		Type string `json:"type"`
	} `json:"column"`
	Columns []struct {
		Name string `json:"name"`
		Type string `json:"type"`
	} `json:"columns"`
	Partition        map[string]any `json:"partition"`
	PartitionColumns []struct {
		Name string `json:"name"`
		Type string `json:"type"`
	} `json:"partition_columns"`
	Rows []map[string]any `json:"rows"`
}

func validateDatasourceJob(cluster shared.Cluster, operation string, payload json.RawMessage) error {
	switch {
	case strings.HasPrefix(operation, "hdfs."):
		return validateHdfsJob(cluster, operation, payload)
	case strings.HasPrefix(operation, "hive."):
		return validateHiveJob(cluster, operation, payload)
	case strings.HasPrefix(operation, "hbase."):
		return validateHBaseJob(cluster, operation, payload)
	}
	return nil
}

func validateHdfsJob(cluster shared.Cluster, operation string, payload json.RawMessage) error {
	var request genericJob
	if err := json.Unmarshal(payload, &request); err != nil {
		return invalidJob("invalid HDFS job payload")
	}
	checkPath := func(raw string, allowRoot bool) (string, error) {
		value, err := normalizeHdfsPath(raw, allowRoot)
		if err != nil {
			return "", invalidJob(err.Error())
		}
		if err := checkClusterScope(cluster, value); err != nil {
			return "", err
		}
		return value, nil
	}
	switch operation {
	case "hdfs.cluster.test":
		return nil
	case "hdfs.fs.list", "hdfs.fs.stat":
		_, err := checkPath(request.Path, true)
		return err
	case "hdfs.fs.mkdir":
		_, err := checkPath(request.Path, true)
		return err
	case "hdfs.fs.read":
		_, err := checkPath(request.Path, false)
		return err
	case "hdfs.fs.write":
		path, err := checkPath(request.Path, false)
		if err != nil {
			return err
		}
		if request.Confirm != path && request.Confirm != strings.TrimSpace(request.Path) {
			return invalidJob("confirm must match the target path")
		}
		return nil
	case "hdfs.fs.rename":
		path, err := checkPath(request.Path, false)
		if err != nil {
			return err
		}
		if _, err := checkPath(request.Destination, false); err != nil {
			return err
		}
		if request.Confirm != path && request.Confirm != strings.TrimSpace(request.Path) {
			return invalidJob("confirm must match the source path")
		}
		return nil
	case "hdfs.fs.delete":
		path, err := checkPath(request.Path, false)
		if err != nil {
			return err
		}
		if request.Confirm != path && request.Confirm != strings.TrimSpace(request.Path) {
			return invalidJob("confirm must match the target path")
		}
		return nil
	case "hdfs.test.run":
		return validateHdfsTestRun(cluster, payload)
	default:
		return invalidJob("unsupported HDFS operation")
	}
}

func validateHdfsTestRun(cluster shared.Cluster, payload json.RawMessage) error {
	var request shared.HdfsTestRunRequest
	if err := json.Unmarshal(payload, &request); err != nil {
		return invalidJob("invalid HDFS test payload")
	}
	if len(request.Targets) == 0 || len(request.Targets) > 20 {
		return invalidJob("HDFS test targets must contain 1-20 paths")
	}
	for _, raw := range request.Targets {
		value, err := normalizeHdfsPath(raw, false)
		if err != nil {
			return invalidJob(err.Error())
		}
		if err := checkClusterScope(cluster, value); err != nil {
			return err
		}
	}
	actions := request.Actions
	if !actions.CreateFiles && !actions.AppendFiles && !actions.DeleteFiles && !actions.RenameFiles {
		return invalidJob("at least one HDFS test action is required")
	}
	if actions.CreateFiles && (actions.CreateCount < 1 || actions.CreateCount > 100) {
		return invalidJob("create_count must be between 1 and 100")
	}
	if actions.AppendFiles && (actions.AppendCount < 1 || actions.AppendCount > 100) {
		return invalidJob("append_count must be between 1 and 100")
	}
	if actions.DeleteFiles && (actions.DeleteCount < 1 || actions.DeleteCount > 100) {
		return invalidJob("delete_count must be between 1 and 100")
	}
	if actions.RenameFiles && (actions.RenameCount < 1 || actions.RenameCount > 100) {
		return invalidJob("rename_count must be between 1 and 100")
	}
	if actions.MinBytes < 0 || actions.MaxBytes < 0 || actions.MinBytes > actions.MaxBytes || actions.MaxBytes > 16*1024*1024 {
		return invalidJob("invalid byte range")
	}
	return nil
}

func validateHiveJob(cluster shared.Cluster, operation string, payload json.RawMessage) error {
	var request genericJob
	if err := json.Unmarshal(payload, &request); err != nil {
		return invalidJob("invalid Hive job payload")
	}
	requireIdentifier := func(value, field string) (string, error) {
		value = strings.TrimSpace(value)
		if !jobIdentifierPattern.MatchString(value) || len(value) > 128 {
			return "", invalidJob(fmt.Sprintf("invalid %s", field))
		}
		return value, nil
	}
	requireDatabase := func() (string, error) {
		database, err := requireIdentifier(request.Database, "database")
		if err != nil {
			return "", err
		}
		if err := checkClusterScope(cluster, database); err != nil {
			return "", err
		}
		return database, nil
	}
	requireTable := func() (string, string, error) {
		database, err := requireDatabase()
		if err != nil {
			return "", "", err
		}
		table, err := requireIdentifier(request.Table, "table")
		if err != nil {
			return "", "", err
		}
		return database, table, nil
	}
	requireConfirm := func(expected string) error {
		if strings.TrimSpace(request.Confirm) != expected {
			return invalidJob("confirm must match " + expected)
		}
		return nil
	}
	switch operation {
	case "hive.cluster.test":
		return nil
	case "hive.databases.list":
		return nil
	case "hive.sql.readonly":
		var query struct {
			Database string `json:"database"`
			SQL      string `json:"sql"`
			MaxRows  int    `json:"max_rows"`
		}
		if err := json.Unmarshal(payload, &query); err != nil {
			return invalidJob("invalid Hive read query payload")
		}
		if strings.TrimSpace(query.SQL) == "" || len(query.SQL) > 20000 {
			return invalidJob("sql is required and must not exceed 20000 characters")
		}
		if query.Database != "" {
			database, err := requireIdentifier(query.Database, "database")
			if err != nil {
				return err
			}
			if err := checkClusterScope(cluster, database); err != nil {
				return err
			}
		}
		if query.MaxRows < 0 || query.MaxRows > 2000 {
			return invalidJob("max_rows must be between 0 and 2000")
		}
		return nil
	case "hive.database.create":
		_, err := requireDatabase()
		return err
	case "hive.database.drop":
		database, err := requireDatabase()
		if err != nil {
			return err
		}
		return requireConfirm(database)
	case "hive.tables.list":
		_, err := requireDatabase()
		return err
	case "hive.table.describe", "hive.table.query", "hive.partitions.list":
		_, _, err := requireTable()
		return err
	case "hive.table.create":
		if _, err := requireDatabase(); err != nil {
			return err
		}
		if _, err := requireIdentifier(request.Table, "table"); err != nil {
			return err
		}
		if len(request.Columns) == 0 || len(request.Columns) > 500 {
			return invalidJob("columns must contain 1-500 entries")
		}
		for _, column := range request.Columns {
			if _, err := requireIdentifier(column.Name, "column name"); err != nil {
				return err
			}
			if strings.TrimSpace(column.Type) == "" || len(column.Type) > 256 {
				return invalidJob("invalid column type")
			}
		}
		for _, column := range request.PartitionColumns {
			if _, err := requireIdentifier(column.Name, "partition column name"); err != nil {
				return err
			}
			if strings.TrimSpace(column.Type) == "" || len(column.Type) > 256 {
				return invalidJob("invalid partition column type")
			}
		}
		return nil
	case "hive.table.drop", "hive.table.truncate":
		database, table, err := requireTable()
		if err != nil {
			return err
		}
		return requireConfirm(database + "." + table)
	case "hive.table.rename":
		database, table, err := requireTable()
		if err != nil {
			return err
		}
		if _, err := requireIdentifier(request.NewName, "new_name"); err != nil {
			return err
		}
		if request.NewDatabase != "" {
			newDatabase, err := requireIdentifier(request.NewDatabase, "new_database")
			if err != nil {
				return err
			}
			if err := checkClusterScope(cluster, newDatabase); err != nil {
				return err
			}
		}
		return requireConfirm(database + "." + table)
	case "hive.table.columns.add":
		database, table, err := requireTable()
		if err != nil {
			return err
		}
		if _, err := requireIdentifier(request.Column.Name, "column name"); err != nil {
			return err
		}
		if strings.TrimSpace(request.Column.Type) == "" || len(request.Column.Type) > 256 {
			return invalidJob("invalid column type")
		}
		return requireConfirm(database + "." + table)
	case "hive.partition.add", "hive.partition.drop":
		database, table, err := requireTable()
		if err != nil {
			return err
		}
		if len(request.Partition) == 0 || len(request.Partition) > 64 {
			return invalidJob("partition must contain 1-64 key/value pairs")
		}
		for key := range request.Partition {
			if _, err := requireIdentifier(key, "partition key"); err != nil {
				return err
			}
		}
		if operation == "hive.partition.drop" {
			return requireConfirm(database + "." + table)
		}
		return nil
	case "hive.rows.insert":
		database, table, err := requireTable()
		if err != nil {
			return err
		}
		if len(request.Rows) == 0 || len(request.Rows) > 100 {
			return invalidJob("rows must contain 1-100 entries")
		}
		if err := requireConfirm(database + "." + table); err != nil {
			return err
		}
		return nil
	case "hive.test.run":
		return validateHiveTestRun(cluster, payload)
	default:
		return invalidJob("unsupported Hive operation")
	}
}

func validateHiveTestRun(cluster shared.Cluster, payload json.RawMessage) error {
	var request shared.HiveTestRunRequest
	if err := json.Unmarshal(payload, &request); err != nil {
		return invalidJob("invalid Hive test payload")
	}
	if len(request.Targets) == 0 || len(request.Targets) > 20 {
		return invalidJob("Hive test targets must contain 1-20 tables")
	}
	for _, raw := range request.Targets {
		parts := strings.SplitN(strings.TrimSpace(raw), ".", 2)
		if len(parts) != 2 || !jobIdentifierPattern.MatchString(parts[0]) || !jobIdentifierPattern.MatchString(parts[1]) {
			return invalidJob("Hive test target must be db.table: " + raw)
		}
		if err := checkClusterScope(cluster, strings.ToLower(parts[0])); err != nil {
			return err
		}
	}
	actions := request.Actions
	if !actions.InsertRows && !actions.AddColumn && !actions.AddPartition && !actions.DropPartition && !actions.Truncate {
		return invalidJob("at least one Hive test action is required")
	}
	if actions.InsertRows && (actions.InsertCount < 1 || actions.InsertCount > 100) {
		return invalidJob("insert_count must be between 1 and 100")
	}
	if actions.AddColumn {
		switch strings.ToLower(strings.TrimSpace(actions.ColumnType)) {
		case "", "string", "int", "bigint", "double", "boolean":
		default:
			return invalidJob("unsupported column_type")
		}
	}
	return nil
}

func validateHBaseJob(cluster shared.Cluster, operation string, payload json.RawMessage) error {
	var request genericJob
	if err := json.Unmarshal(payload, &request); err != nil {
		return invalidJob("invalid HBase job payload")
	}
	normalizeNamespace := func(raw string) (string, error) {
		value := strings.TrimSpace(raw)
		if value == "" {
			value = "default"
		}
		if !hbaseNamespacePattern.MatchString(value) {
			return "", invalidJob("invalid HBase namespace")
		}
		if cluster.Type == "hbase" {
			allowed := stringListFromConfig(cluster.Config, "allowed_namespaces")
			if len(allowed) > 0 && !containsString(allowed, value) {
				return "", invalidJob("HBase namespace is out of the configured scope: " + value)
			}
		}
		return value, nil
	}
	requireTable := func() (string, string, string, error) {
		namespace, err := normalizeNamespace(request.Namespace)
		if err != nil {
			return "", "", "", err
		}
		table := strings.TrimSpace(request.Table)
		if strings.Contains(table, ":") {
			parts := strings.SplitN(table, ":", 2)
			namespace = parts[0]
			table = parts[1]
			if !hbaseNamespacePattern.MatchString(namespace) {
				return "", "", "", invalidJob("invalid HBase namespace")
			}
		}
		if !jobNamePattern.MatchString(table) {
			return "", "", "", invalidJob("invalid HBase table name")
		}
		if cluster.Type == "hbase" {
			allowed := stringListFromConfig(cluster.Config, "allowed_namespaces")
			if len(allowed) > 0 && !containsString(allowed, namespace) {
				return "", "", "", invalidJob("HBase namespace is out of the configured scope: " + namespace)
			}
		}
		return namespace, table, namespace + ":" + table, nil
	}
	switch operation {
	case "hbase.cluster.test", "hbase.namespaces.list":
		return nil
	case "hbase.namespace.create":
		_, err := normalizeNamespace(request.Namespace)
		return err
	case "hbase.namespace.delete":
		namespace, err := normalizeNamespace(request.Namespace)
		if err != nil {
			return err
		}
		if namespace == "default" || namespace == "hbase" {
			return invalidJob("HBase system namespace cannot be deleted")
		}
		if strings.TrimSpace(request.Confirm) != namespace {
			return invalidJob("confirm must match " + namespace)
		}
		return nil
	case "hbase.tables.list":
		if strings.TrimSpace(request.Namespace) != "" {
			_, err := normalizeNamespace(request.Namespace)
			return err
		}
		return nil
	case "hbase.table.describe", "hbase.rows.get", "hbase.rows.scan":
		_, _, _, err := requireTable()
		return err
	case "hbase.table.create":
		if _, _, _, err := requireTable(); err != nil {
			return err
		}
		var create struct {
			ColumnFamilies []struct {
				Name string `json:"name"`
			} `json:"column_families"`
			ColumnFamiliesCamel []struct {
				Name string `json:"name"`
			} `json:"columnFamilies"`
		}
		if err := json.Unmarshal(payload, &create); err != nil {
			return invalidJob("invalid HBase table create payload")
		}
		families := create.ColumnFamilies
		if len(families) == 0 {
			families = create.ColumnFamiliesCamel
		}
		if len(families) == 0 || len(families) > 32 {
			return invalidJob("column families must contain 1-32 entries")
		}
		for _, family := range families {
			if !jobNamePattern.MatchString(strings.TrimSpace(family.Name)) {
				return invalidJob("invalid column family name")
			}
		}
		return nil
	case "hbase.table.drop", "hbase.table.truncate", "hbase.rows.delete":
		_, _, fullName, err := requireTable()
		if err != nil {
			return err
		}
		if strings.TrimSpace(request.Confirm) != fullName {
			return invalidJob("confirm must match " + fullName)
		}
		return nil
	case "hbase.rows.put":
		_, _, fullName, err := requireTable()
		if err != nil {
			return err
		}
		var put struct {
			Rows []struct {
				RowKey    string `json:"row_key"`
				RowKeyOld string `json:"rowKey"`
				Cells     []struct {
					Family    string `json:"family"`
					Qualifier string `json:"qualifier"`
					Value     string `json:"value"`
				} `json:"cells"`
			} `json:"rows"`
		}
		if err := json.Unmarshal(payload, &put); err != nil {
			return invalidJob("invalid HBase put payload")
		}
		if len(put.Rows) == 0 || len(put.Rows) > 1000 {
			return invalidJob("rows must contain 1-1000 entries")
		}
		for _, row := range put.Rows {
			rowKey := row.RowKey
			if rowKey == "" {
				rowKey = row.RowKeyOld
			}
			if strings.TrimSpace(rowKey) == "" || len(row.Cells) == 0 || len(row.Cells) > 100 {
				return invalidJob("each row requires a row_key and 1-100 cells")
			}
			for _, cell := range row.Cells {
				if strings.TrimSpace(cell.Family) == "" {
					return invalidJob("cell family is required")
				}
			}
		}
		if strings.TrimSpace(request.Confirm) != fullName {
			return invalidJob("confirm must match " + fullName)
		}
		return nil
	case "hbase.test.run":
		return validateHBaseTestRun(cluster, payload)
	default:
		return invalidJob("unsupported HBase operation")
	}
}

func validateHBaseTestRun(cluster shared.Cluster, payload json.RawMessage) error {
	var request shared.HBaseTestRunRequest
	if err := json.Unmarshal(payload, &request); err != nil {
		return invalidJob("invalid HBase test payload")
	}
	if len(request.Targets) == 0 || len(request.Targets) > 20 {
		return invalidJob("HBase test targets must contain 1-20 tables")
	}
	for _, raw := range request.Targets {
		value := strings.TrimSpace(raw)
		namespace := "default"
		table := value
		if strings.Contains(value, ":") {
			parts := strings.SplitN(value, ":", 2)
			namespace, table = parts[0], parts[1]
		}
		if !hbaseNamespacePattern.MatchString(namespace) || !jobNamePattern.MatchString(table) {
			return invalidJob("invalid HBase test target: " + raw)
		}
		if cluster.Type == "hbase" {
			allowed := stringListFromConfig(cluster.Config, "allowed_namespaces")
			if len(allowed) > 0 && !containsString(allowed, namespace) {
				return invalidJob("HBase namespace is out of the configured scope: " + namespace)
			}
		}
	}
	actions := request.Actions
	if !actions.PutRows && !actions.DeleteRows && !actions.AddColumnFamily {
		return invalidJob("at least one HBase test action is required")
	}
	if actions.PutRows && (actions.PutCount < 1 || actions.PutCount > 100) {
		return invalidJob("put_count must be between 1 and 100")
	}
	if actions.DeleteRows && (actions.DeleteCount < 1 || actions.DeleteCount > 100) {
		return invalidJob("delete_count must be between 1 and 100")
	}
	return nil
}

func checkClusterScope(cluster shared.Cluster, target string) error {
	switch cluster.Type {
	case "hdfs":
		allowed := stringListFromConfig(cluster.Config, "allowed_paths")
		if len(allowed) == 0 {
			return nil
		}
		for _, root := range allowed {
			root = strings.TrimRight(root, "/")
			if target == root || strings.HasPrefix(target, root+"/") {
				return nil
			}
		}
		return invalidJob("HDFS path is out of the configured scope: " + target)
	case "hive":
		prefixes := stringListFromConfig(cluster.Config, "allowed_database_prefixes")
		if len(prefixes) == 0 {
			return nil
		}
		database := strings.ToLower(target)
		for _, prefix := range prefixes {
			if strings.HasPrefix(database, strings.ToLower(prefix)) {
				return nil
			}
		}
		return invalidJob("Hive database is out of the configured scope: " + target)
	}
	return nil
}

func stringListFromConfig(config map[string]any, key string) []string {
	if config == nil {
		return nil
	}
	raw, ok := config[key]
	if !ok || raw == nil {
		return nil
	}
	switch values := raw.(type) {
	case []string:
		return values
	case []any:
		result := make([]string, 0, len(values))
		for _, item := range values {
			if text, isString := item.(string); isString {
				result = append(result, text)
			}
		}
		return result
	default:
		return nil
	}
}

func containsString(items []string, value string) bool {
	for _, item := range items {
		if item == value {
			return true
		}
	}
	return false
}

// ---------- 资源锁需求 ----------

func datasourceResourceRequirements(cluster shared.Cluster, operation string, payload json.RawMessage) ([]kuduResourceRequirement, error) {
	var request genericJob
	if err := json.Unmarshal(payload, &request); err != nil {
		return nil, invalidJob("invalid job payload")
	}
	require := func(key string) []kuduResourceRequirement {
		return []kuduResourceRequirement{{ClusterID: cluster.ID, Key: key}}
	}
	switch {
	case strings.HasPrefix(operation, "hdfs."):
		switch operation {
		case "hdfs.fs.write", "hdfs.fs.read", "hdfs.fs.stat":
			path, err := normalizeHdfsPath(request.Path, false)
			if err != nil {
				return nil, invalidJob(err.Error())
			}
			if operation == "hdfs.fs.read" || operation == "hdfs.fs.stat" {
				return nil, nil
			}
			return require("hdfs:p:" + path), nil
		case "hdfs.fs.rename":
			source, err := normalizeHdfsPath(request.Path, false)
			if err != nil {
				return nil, invalidJob(err.Error())
			}
			destination, err := normalizeHdfsPath(request.Destination, false)
			if err != nil {
				return nil, invalidJob(err.Error())
			}
			return []kuduResourceRequirement{
				{ClusterID: cluster.ID, Key: "hdfs:p:" + source},
				{ClusterID: cluster.ID, Key: "hdfs:p:" + destination},
			}, nil
		case "hdfs.fs.delete":
			path, err := normalizeHdfsPath(request.Path, false)
			if err != nil {
				return nil, invalidJob(err.Error())
			}
			return require("hdfs:p:" + path), nil
		case "hdfs.test.run":
			var run shared.HdfsTestRunRequest
			if err := json.Unmarshal(payload, &run); err != nil {
				return nil, invalidJob("invalid HDFS test payload")
			}
			requirements := make([]kuduResourceRequirement, 0, len(run.Targets))
			for _, raw := range run.Targets {
				path, err := normalizeHdfsPath(raw, false)
				if err != nil {
					return nil, invalidJob(err.Error())
				}
				requirements = append(requirements, kuduResourceRequirement{ClusterID: cluster.ID, Key: "hdfs:p:" + path})
			}
			return requirements, nil
		default:
			return nil, nil
		}
	case strings.HasPrefix(operation, "hive."):
		switch operation {
		case "hive.database.create", "hive.database.drop":
			if strings.TrimSpace(request.Database) == "" {
				return nil, nil
			}
			return require("hive:d:" + strings.ToLower(strings.TrimSpace(request.Database))), nil
		case "hive.table.create", "hive.table.drop", "hive.table.truncate", "hive.table.columns.add",
			"hive.partition.add", "hive.partition.drop", "hive.rows.insert":
			database := strings.ToLower(strings.TrimSpace(request.Database))
			table := strings.ToLower(strings.TrimSpace(request.Table))
			if database == "" || table == "" {
				return nil, nil
			}
			return require("hive:t:" + database + "." + table), nil
		case "hive.table.rename":
			database := strings.ToLower(strings.TrimSpace(request.Database))
			table := strings.ToLower(strings.TrimSpace(request.Table))
			requirements := make([]kuduResourceRequirement, 0, 2)
			if database != "" && table != "" {
				requirements = append(requirements, kuduResourceRequirement{ClusterID: cluster.ID, Key: "hive:t:" + database + "." + table})
			}
			newDatabase := strings.ToLower(strings.TrimSpace(request.NewDatabase))
			if newDatabase == "" {
				newDatabase = database
			}
			newName := strings.ToLower(strings.TrimSpace(request.NewName))
			if newDatabase != "" && newName != "" {
				requirements = append(requirements, kuduResourceRequirement{ClusterID: cluster.ID, Key: "hive:t:" + newDatabase + "." + newName})
			}
			return requirements, nil
		case "hive.test.run":
			var run shared.HiveTestRunRequest
			if err := json.Unmarshal(payload, &run); err != nil {
				return nil, invalidJob("invalid Hive test payload")
			}
			requirements := make([]kuduResourceRequirement, 0, len(run.Targets))
			for _, raw := range run.Targets {
				value := strings.ToLower(strings.TrimSpace(raw))
				requirements = append(requirements, kuduResourceRequirement{ClusterID: cluster.ID, Key: "hive:t:" + value})
			}
			return requirements, nil
		default:
			return nil, nil
		}
	case strings.HasPrefix(operation, "hbase."):
		namespace := strings.TrimSpace(request.Namespace)
		if namespace == "" {
			namespace = "default"
		}
		switch operation {
		case "hbase.namespace.create", "hbase.namespace.delete":
			return require("hbase:d:" + namespace), nil
		case "hbase.table.create", "hbase.table.drop", "hbase.table.truncate", "hbase.rows.put", "hbase.rows.delete":
			table := strings.TrimSpace(request.Table)
			if table == "" {
				return nil, nil
			}
			return require("hbase:t:" + namespace + ":" + table), nil
		case "hbase.test.run":
			var run shared.HBaseTestRunRequest
			if err := json.Unmarshal(payload, &run); err != nil {
				return nil, invalidJob("invalid HBase test payload")
			}
			requirements := make([]kuduResourceRequirement, 0, len(run.Targets))
			for _, raw := range run.Targets {
				value := strings.TrimSpace(raw)
				ns := "default"
				table := value
				if strings.Contains(value, ":") {
					parts := strings.SplitN(value, ":", 2)
					ns, table = parts[0], parts[1]
				}
				requirements = append(requirements, kuduResourceRequirement{ClusterID: cluster.ID, Key: "hbase:t:" + ns + ":" + table})
			}
			return requirements, nil
		default:
			return nil, nil
		}
	}
	return nil, nil
}

func resourceKeysOverlap(left, right string) bool {
	leftDatasource := strings.HasPrefix(left, "hdfs:") || strings.HasPrefix(left, "hive:") || strings.HasPrefix(left, "hbase:")
	rightDatasource := strings.HasPrefix(right, "hdfs:") || strings.HasPrefix(right, "hive:") || strings.HasPrefix(right, "hbase:")
	if !leftDatasource && !rightDatasource {
		return kuduResourceKeysOverlap(left, right)
	}
	if !leftDatasource || !rightDatasource {
		return false
	}
	leftType, leftRest, _ := strings.Cut(left, ":")
	rightType, rightRest, _ := strings.Cut(right, ":")
	if leftType != rightType {
		return false
	}
	switch leftType {
	case "hdfs":
		_, leftPath, _ := strings.Cut(leftRest, ":")
		_, rightPath, _ := strings.Cut(rightRest, ":")
		if leftPath == rightPath {
			return true
		}
		return pathContains(leftPath, rightPath) || pathContains(rightPath, leftPath)
	case "hive":
		leftKind, leftValue, _ := strings.Cut(leftRest, ":")
		rightKind, rightValue, _ := strings.Cut(rightRest, ":")
		if leftKind == "d" && rightKind == "d" {
			return leftValue == rightValue || pathContains(leftValue, rightValue)
		}
		if leftKind == "d" && rightKind == "t" {
			database, _, _ := strings.Cut(rightValue, ".")
			return leftValue == database
		}
		if leftKind == "t" && rightKind == "d" {
			database, _, _ := strings.Cut(leftValue, ".")
			return rightValue == database
		}
		return leftValue == rightValue
	case "hbase":
		leftKind, leftValue, _ := strings.Cut(leftRest, ":")
		rightKind, rightValue, _ := strings.Cut(rightRest, ":")
		if leftKind == "d" && rightKind == "d" {
			return leftValue == rightValue
		}
		if leftKind == "d" && rightKind == "t" {
			namespace, _, _ := strings.Cut(rightValue, ":")
			return leftValue == namespace
		}
		if leftKind == "t" && rightKind == "d" {
			namespace, _, _ := strings.Cut(leftValue, ":")
			return rightValue == namespace
		}
		return leftValue == rightValue
	default:
		return false
	}
}

func pathContains(parent, child string) bool {
	if parent == "" || child == "" {
		return false
	}
	return strings.HasPrefix(child, parent+"/")
}
