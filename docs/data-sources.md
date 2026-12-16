# 数据源与 CRUD

Orbit Console 通过平台匹配的 Java Worker 访问大数据数据源。管理员在“集群管理”配置连接信息，在“Kudu / HDFS / Hive / HBase”工作台执行 CRUD，在“测试调度”配置定时造数与变更动作，用于验证外部备份系统的全量、增量与定时备份能力。

> 控制台只负责制造、修改和删除数据，不触发或编排备份/恢复本身。

## 集群配置字段

集群配置以 JSON 保存在控制面 SQLite 中；Hive 密码使用 JWT 密钥派生的 AES-GCM 密钥加密存储，接口只返回 `password_configured`。

### 公共字段

| 字段 | 说明 |
| --- | --- |
| `platform` | `apache` / `cdh6` / `cdp7` / `fi6.5.1`，HDFS / Hive / HBase 必填 |
| `kerberos_enabled` | 是否启用 Kerberos 认证 |
| `kerberos_principal` | 客户端 principal，如 `orbit@EXAMPLE.COM` |
| `kerberos_keytab_path` | Worker 主机上的绝对路径，`orbit-worker` 账号必须可读 |
| `kerberos_krb5_conf_path` | 可选，留空使用 Worker 默认 `krb5.conf` |

### HDFS

| 字段 | 说明 |
| --- | --- |
| `default_fs` | 如 `hdfs://nameservice` 或 `hdfs://nn:8020`；与 `config_path` 至少填一项 |
| `config_path` | Worker 主机上的 Hadoop 配置目录或 `core-site.xml` / `hdfs-site.xml` 路径，自动加载 HA 等配置 |
| `ha` | HA 标记（HA 信息来自 XML） |
| `username` | 简单认证用户名，默认 `hdfs` |
| `allowed_paths` | 可选，允许操作的 HDFS 绝对路径数组；配置后 Worker 拒绝范围外路径 |

### Hive

| 字段 | 说明 |
| --- | --- |
| `config_path` | Worker 主机上的 `hive-site.xml` 目录/文件路径；可同时读取 `hiveclient.properties`、`core-site.xml`、`hivemetastore-site.xml` |
| `ha` | 是否通过 ZooKeeper 服务发现 HiveServer2 |
| `address` / `port` | 直连 HiveServer2 地址与端口（默认 10000），非 HA 必填 |
| `zk_quorum` / `zk_port` / `zk_namespace` | HA 的 ZooKeeper 地址、端口（FI 默认 24002，其余默认 2181）、namespace（默认 `hiveserver2`）；XML/`hiveclient.properties` 中存在值时优先 |
| `hive_server_principal` | 可选，覆盖 `hive.server2.authentication.kerberos.principal` |
| `sasl_qop` | 可选，`auth` / `auth-int` / `auth-conf` |
| `zookeeper_server_principal` | 可选，覆盖平台默认的 ZooKeeper SASL principal |
| `username` / `password` / `clear_password` | 非 Kerberos 认证账号；`password` 只写，更新时留空保持原密码，`clear_password=true` 可清除 |
| `allowed_database_prefixes` | 可选，允许的数据库名前缀数组；配置后 Worker 拒绝范围外库/表，并过滤库列表 |

### HBase

| 字段 | 说明 |
| --- | --- |
| `config_dir` | Worker 主机上的 `hbase-site.xml` / `core-site.xml` / `hdfs-site.xml` 目录；与 `zookeeper_quorum` 至少填一项 |
| `zookeeper_quorum` / `zookeeper_port` / `znode_parent` | ZooKeeper 连接覆盖项；XML 缺失时生效，端口默认 2181，znode 默认 `/hbase` |
| `zookeeper_server_principal` | 可选，覆盖平台默认的 ZooKeeper SASL principal |
| `allowed_namespaces` | 可选，允许的 HBase namespace 数组；配置后 Worker 拒绝范围外 namespace，并过滤 namespace 列表 |

## 操作矩阵

所有操作都通过 `POST /api/workers/{id}/jobs` 下发，`operation` 以数据源类型为前缀。写/删/改操作除特殊说明外要求 `confirm` 与目标名/路径/`namespace:table` 一致；控制面与 Worker 双重校验。配置了范围限制时，Worker 再次校验目标是否越界。

### HDFS（`hdfs.*`）

| 操作 | 关键请求字段 | 说明 |
| --- | --- | --- |
| `hdfs.cluster.test` | `{}` | 获取 FileSystem 并读取根目录 |
| `hdfs.fs.list` | `path`, `limit?` | 列出目录，返回名称/大小/权限/修改时间 |
| `hdfs.fs.stat` | `path` | 读取单个路径状态 |
| `hdfs.fs.mkdir` | `path` | 创建目录 |
| `hdfs.fs.write` | `path`, `content_base64?` 或 `generate:{bytes,pattern?}`, `overwrite?`, `append?`, `confirm` | 创建/覆盖/追加文件，单次大小受 Worker 配置限制 |
| `hdfs.fs.read` | `path`, `offset?`, `max_bytes?` | 读取预览（base64），默认上限 256 KiB |
| `hdfs.fs.rename` | `path`, `destination`, `confirm` | 目标已存在时拒绝 |
| `hdfs.fs.delete` | `path`, `recursive`, `confirm` | 拒绝删除 `/` 与配置的允许根自身 |
| `hdfs.test.run` | `targets`, `actions` | 定时造数：创建/追加/重命名/删除文件 |

HDFS 路径字段接受 `/hbase` 这类绝对路径，也兼容 FileStatus 返回的完整 URI（如 `hdfs://namenode:8020/hbase`）；控制面与 Worker 会统一规范化为路径部分，目录列表返回的 `entries[].path` 与 `path` 均为 `/...` 形式。

### Hive（`hive.*`）

| 操作 | 关键请求字段 | 说明 |
| --- | --- | --- |
| `hive.cluster.test` | `{}` | 连接并查询版本、数据库数量 |
| `hive.databases.list` | `{}` | 列出数据库（受范围前缀过滤） |
| `hive.database.create` | `database`, `comment?`, `location?`, `if_not_exists?` | 创建数据库 |
| `hive.database.drop` | `database`, `cascade?`, `confirm` | 拒绝系统库 |
| `hive.tables.list` | `database` | 列出表 |
| `hive.table.describe` | `database`, `table` | 返回列、分区列与 `SHOW CREATE TABLE`；CDH6 会修复 struct 字段名输出 |
| `hive.table.query` | `database`, `table`, `limit?`, `offset?` | 结构化表预览 |
| `hive.sql.readonly` | `database?`, `sql`, `max_rows?` | 仅允许单条只读 SQL：`SELECT` / `WITH` / `SHOW` / `DESCRIBE` / `DESC` / `EXPLAIN`，禁止注释、多语句与写/会话关键字 |
| `hive.table.create` | `database`, `table`, `columns`, `partition_columns?`, `format?`, `location?`, `external?`, `if_not_exists?` | 列类型经过语法白名单校验后生成 DDL |
| `hive.table.drop` | `database`, `table`, `purge?`, `confirm` | `DROP TABLE IF EXISTS` |
| `hive.table.rename` | `database`, `table`, `new_name`, `new_database?`, `confirm` | 重命名/移动表 |
| `hive.table.columns.add` | `database`, `table`, `column:{name,type,comment?}`, `cascade?`, `confirm` | 添加列 |
| `hive.partitions.list` | `database`, `table`, `limit?` | 列出分区；非分区表返回空数组而不是报错 |
| `hive.partition.add` | `database`, `table`, `partition:{key:value}`, `location?` | 添加分区 |
| `hive.partition.drop` | `database`, `table`, `partition:{key:value}`, `confirm` | 删除分区 |
| `hive.rows.insert` | `database`, `table`, `rows:[{col:value}]`, `partition?`, `confirm` | 按表结构类型安全格式化后 `INSERT INTO ... VALUES` |
| `hive.table.truncate` | `database`, `table`, `confirm` | 清空表 |
| `hive.test.run` | `targets:[db.table]`, `actions` | 定时动作：插入行、加列、加/删分区、清空表 |

### Kudu 自动建表（`kudu.tables.autocreate`）

Kudu 工作台表清单右上角提供“自动建表”入口，Worker 作业 `kudu.tables.autocreate` 会创建新表并写入测试数据。所有设置均为可选，**默认不设置任何参数**，留空由 Worker 使用自动设置：

| 字段 | 说明 |
| --- | --- |
| `database` | 可选，默认 `default`，仅允许字母、数字、下划线和连字符 |
| `prefix` | 可选，默认 `orbit_auto_`；表名自动追加时间戳和随机后缀 |
| `count` | 可选，默认 `1`，范围 1–20 |
| `rows` | 可选，每表写入的测试行数，默认 `5`，范围 1–100 |
| `num_replicas` | 可选，默认 `1`，允许 1/3/5/7 |

自动表结构固定为 `id INT32`（主键）、`name STRING`、`value INT64`、`payload STRING`、`created_at UNIXTIME_MICROS`。结果为 `tables:[{table,rows,failed,message}]` 与 `requested/created/inserted/failed/message` 汇总。

### HBase（`hbase.*`）

| 操作 | 关键请求字段 | 说明 |
| --- | --- | --- |
| `hbase.cluster.test` | `{}` | 获取集群版本与 namespace 数量 |
| `hbase.namespaces.list` | `{}` | 列出命名空间（受范围过滤） |
| `hbase.namespace.create` | `namespace` | 创建命名空间 |
| `hbase.namespace.delete` | `namespace`, `confirm` | 仅空命名空间可删，拒绝 `default` / `hbase` |
| `hbase.tables.list` | `namespace?` | 列出表 |
| `hbase.table.describe` | `namespace?`, `table` | 列族属性 |
| `hbase.table.create` | `namespace?`, `table`, `column_families`, `split_keys?` | 创建表 |
| `hbase.table.drop` | `namespace?`, `table`, `confirm` | disable + delete（`confirm` 为 `namespace:table`） |
| `hbase.table.truncate` | `namespace?`, `table`, `confirm` | disable + delete + 重建表结构 |
| `hbase.rows.get` | `namespace?`, `table`, `row_key`, `encoding?`, `families?` | 读取单行 |
| `hbase.rows.scan` | `namespace?`, `table`, `prefix?` / `start_row?` / `stop_row?`, `limit?`, `families?` | 扫描行，行数与字节数有上限 |
| `hbase.rows.put` | `namespace?`, `table`, `rows:[{row_key,cells:[...]}]`, `confirm` | 批量写入 |
| `hbase.rows.delete` | `namespace?`, `table`, `row_key`, `family?`, `qualifier?`, `timestamp?`, `confirm` | 删除行/列族/列 |
| `hbase.test.run` | `targets:[ns:table]`, `actions` | 定时动作：写行、删行、加列族 |

## 定时测试调度

界面入口：侧栏“测试调度”（`/test-schedules`），可切换 Kudu / HDFS / Hive / HBase；API 为 `/api/test-schedules`（旧 `/api/kudu/test-schedules` 保持兼容，旧表在启动时幂等迁移到通用调度表）。

- 参数：`cluster_id`、`targets`、`actions`、`interval_seconds`（60–86400）、可选 `max_runs` / `end_at_ms`、`enabled`。
- 语义：上一轮完成后等待 `interval_seconds` 再执行下一轮，不补跑错过的轮次；同一调度上一轮未结束时不会重叠执行；无可用在线 Worker 时本轮记为 `SKIPPED`；达到最大次数或结束时间自动暂停。
- Kudu 动作：`delete_rows` / `delete_count`、`add_column` / `column_type` / `column_mode`、`add_rows` / `add_count`，以及自动创建表 `create_tables`（默认关闭，开启时可不选择已有表）、`create_table_database`、`create_table_prefix`、`create_table_count`（默认 1，1–20）、`create_table_rows`（默认 5，1–100）；`create_tables` 开启后每轮创建新表并填充测试数据，参数留空按自动设置。默认不启用任何动作、不预填任何参数。
- HDFS 动作：`create_files` / `create_count`、`append_files` / `append_count`、`rename_files` / `rename_count`、`delete_files` / `delete_count`、`min_bytes` / `max_bytes`（默认 16–256 字节，最大 16 MiB）。
- Hive 动作：`insert_rows` / `insert_count`、`add_column` / `column_type`（`string|int|bigint|double|boolean`）、`add_partition`、`drop_partition`、`truncate`；系统库不能作为目标。
- HBase 动作：`put_rows` / `put_count`、`delete_rows` / `delete_count`、`add_column_family` / `column_family`（默认 `bk_test`）。
- 每次运行会记录目标级结果（新增/修改/删除/失败/列名/消息），历史保留最近 20 条。

## 资源锁与取消

- 作业按目标资源加锁：HDFS 路径前缀互斥，Hive 库锁覆盖该库表，HBase namespace 锁覆盖该 namespace 表；重命名同时锁旧/新表。
- 破坏性操作在租约过期后不会自动重放，避免重复删改；取消通过控制面取消标记在 Worker 批次边界协作响应。
- 浏览器“停止等待”只停止前端等待，不取消服务端任务；取消任务请使用“任务中心”。

## 真实集群验收脚本

`tests/bigdata-crud-smoke.py` 通过控制面 API + 已在线且平台匹配的 Worker 执行连接测试与 CRUD 闭环：

```bash
# HDFS
ORBIT_BASE_URL=http://127.0.0.1:8080 ORBIT_ADMIN_PASSWORD='<隔离测试密码>' \
ORBIT_CLUSTER_TYPE=hdfs ORBIT_PLATFORM=apache \
ORBIT_HDFS_DEFAULT_FS='hdfs://<namenode>:8020' ORBIT_HDFS_CONFIG_PATH='/etc/hadoop/conf' \
python tests/bigdata-crud-smoke.py

# Hive（启用 Kerberos 时追加 ORBIT_KERBEROS_* 变量）
ORBIT_BASE_URL=http://127.0.0.1:8080 ORBIT_ADMIN_PASSWORD='<隔离测试密码>' \
ORBIT_CLUSTER_TYPE=hive ORBIT_PLATFORM=cdh6 \
ORBIT_HIVE_HA=true ORBIT_HIVE_CONFIG_PATH='/etc/hive/conf' \
ORBIT_HIVE_ALLOWED_DB_PREFIX='orbit_smoke' \
python tests/bigdata-crud-smoke.py

# HBase
ORBIT_BASE_URL=http://127.0.0.1:8080 ORBIT_ADMIN_PASSWORD='<隔离测试密码>' \
ORBIT_CLUSTER_TYPE=hbase ORBIT_PLATFORM=cdp7 \
ORBIT_HBASE_CONFIG_DIR='/etc/hbase/conf' ORBIT_HBASE_ALLOWED_NS='orbit_smoke' \
python tests/bigdata-crud-smoke.py
```

所有示例地址均为占位符，请勿提交真实地址、密码或 keytab。
