# 平台兼容（CDH6 / CDP7 / FusionInsight 6.5.1 / Apache）

Orbit Console 的 Hadoop Worker 参考 i2bb（`src/app/pom.xml`）的平台 profile 方式，用同一份源码按 Maven profile 构建四份平台 JAR；控制面按 Worker 注册的 `platform` 分发对应 JAR，并只允许平台一致的 Worker 执行 HDFS / Hive / HBase 作业。Kudu 能力保留在所有平台 JAR 中（Kudu 客户端固定 1.17.1，与现有 Worker 行为一致）。

## 平台与依赖版本

| profile | Hadoop | Hive JDBC | HBase Client | ZooKeeper | 额外依赖/仓库 |
| --- | --- | --- | --- | --- | --- |
| `apache` | 3.4.1 | 3.1.3 | 2.6.2-hadoop3 | 3.5.10 | Maven Central |
| `cdh6` | 3.0.0-cdh6.3.3 | 2.1.1-cdh6.3.2 | 2.1.0-cdh6.3.4 | 3.5.5.7.2.8.5-5 | Cloudera 仓库 |
| `cdp7` | 3.4.0 | 3.1.3000.7.2.17.0-334 | 2.4.17.7.1.9.0-387 | 3.5.5.7.2.17.0-334 | Cloudera 仓库 |
| `fi6.5.1` | 3.3.1-h0.cbu.mrs.331.r10 | 3.1.0-h0.cbu.mrs.331.r10 | 2.4.14-h0.cbu.mrs.331.r10 | 3.8.1-h0.cbu.mrs.331.r10 | 华为云仓库、`com.huawei.mrs:hadoop-plugins:8.3.1-331.r10`、`xml-apis:1.4.01` |

构建产物：`bin/hadoop-worker-<profile>.jar`（以及 apache 副本 `bin/hadoop-worker.jar`）。Worker 资源 `profile.properties` 中写入 `profile.type`，运行时由 `ProfileConfig` 读取；测试可通过环境变量 `ORBIT_WORKER_PLATFORM` 覆盖。

## 平台差异处理

差异集中在 `com.orbit.hadoop.platform.PlatformProfile` 及各数据源配置/服务中，不散落在业务代码里：

| 差异点 | 处理方式 |
| --- | --- |
| Hive HA 默认 ZooKeeper 端口 | FusionInsight 默认 `24002`，其余平台默认 `2181`；`hive-site.xml` 或 `hiveclient.properties` 中显式值优先 |
| `hiveclient.properties` 映射 | `zk.quorum` → `hive.zookeeper.quorum`、`zk.port` → `hive.zookeeper.client.port`、`zooKeeperNamespace` → `hive.server2.zookeeper.namespace` |
| ZooKeeper SASL principal | 仅 `fi6.5.1` 默认注入 `zookeeper.server.principal=zookeeper/hadoop.hadoop.com@HADOOP.COM`；其他平台不硬编码，可由集群表单 `zookeeper_server_principal` 覆盖 |
| Hive Kerberos JDBC URL | 直连/HA URL 上追加 `auth=KERBEROS`、`principal=`（来自 `hive_server_principal` 或 `hive.site` 的 `hive.server2.authentication.kerberos.principal`，直连时替换 `_HOST`）、可选 `sasl.qop` |
| Hive 2.1（CDH6）结构输出 | `SHOW CREATE TABLE` 中 `struct<...>` 字段名缺少反引号时做规范化修复（`HiveSqlUtil.normalizeCdh6Structs`） |
| HBase 版本 API | 只使用 HBase 2.1 / 2.4 / 2.6 共有的 Admin / Table / TableDescriptorBuilder / ColumnFamilyDescriptorBuilder 子集；表存在性通过列举表判断，清空表采用 disable + delete + 重建结构 |
| HDFS HA/平台 | 从 `config_path` 加载 `core-site.xml`、`hdfs-site.xml`（HA nameservice 由 XML 生效）；FI profile 引入 `hadoop-plugins` |
| 作业平台匹配 | `hdfs` / `hive` / `hbase` 作业要求 Worker `platform` 与集群 `config.platform` 一致；控制面选择 Worker 和创建作业时双重校验 |

## Kerberos 处理要点

- HDFS：`HadoopKerberos.login` 使用 keytab 建立作业独立 UGI，`fs.hdfs.impl.disable.cache=true` 避免跨作业缓存；开启 `hadoop.kerberos.keytab.login.autorenewal.enabled`。
- Hive：设置 krb5.conf、`zookeeper.server.principal`、UGI 登录与名为 `Client` 的 JAAS Krb5LoginModule；连接操作在 `ugi.doAs` 中执行；每作业结束恢复 krb5.conf 与 ZooKeeper principal 系统属性。
- HBase：设置 `hbase.security.authentication=kerberos`，同样按作业登录 UGI 并在 `doAs` 中创建/使用连接。
- 进程级状态（krb5.conf、JAAS Configuration、UGI 全局配置、zookeeper.server.principal）由 Worker 串行作业 + 进程级锁保护；切换不同平台/不同 realm 的连续作业是验收重点。
- keytab 文件、krb5.conf、hive-site.xml / hbase-site.xml 均放在 Worker 主机本地，控制面只保存路径与 principal，不保存 keytab 内容；Worker systemd 启用 `ProtectSystem=strict` 与 `ProtectHome=true`，请把 keytab 放到 `/etc/orbit-console/keytabs/` 等可读目录。

## 验收状态

截至当前交付：

- 已完成：控制面 Go 测试（集群校验、Hive 密码加密/脱敏/派发注入、平台匹配、资源锁、通用调度、平台 JAR 下载、安装脚本）；Worker 四平台 Maven 单元测试与编译打包（`apache` / `cdh6` / `cdp7` / `fi6.5.1`）；前端构建与本地 UI 验证。
- **未完成（需要真实集群环境）**：CDH6 / CDP7 / FIS6.5.1 / Apache 真实集群的连接、Kerberos、HA、HDFS/Hive/HBase CRUD 与定时动作闭环验收。请为每个平台准备一台可放置对应平台 Worker JAR 的 Linux 主机及测试集群访问信息（配置文件、principal、keytab），按下面步骤执行并把结果记录到本节。

## 真实集群验收步骤（每个平台重复）

1. 在控制面“集群管理”添加对应类型集群：填写 `platform`、连接信息或配置文件路径、Kerberos 信息与可选范围限制；点击“测试连接”，确认返回版本/节点信息。
2. 在“Worker 管理”确认存在同一平台且在线（具备 `kudu,hdfs,hive,hbase` 能力）的 Worker；若没有，部署 `bin/hadoop-worker-<profile>.jar` 并注册。
3. 在工作台分别验证：HDFS 列目录/创建目录/创建文件/读取/编辑/追加/重命名/删除；Hive 建库/建表/describe/插入/查询/只读 SQL/分区添加删除/清空/删表删库；HBase namespace 建表/describe/扫描/put/get/delete/truncate/删表。
4. 在“测试调度”创建一个短间隔调度（例如 60 秒），启用后确认作业进入“任务中心”、Worker 实际修改数据、运行历史记录目标级结果；暂停/删除调度。
5. 运行标准脚本（替换占位符）：

```bash
ORBIT_BASE_URL='http://<控制面>:8080' ORBIT_ADMIN_PASSWORD='<密码>' \
ORBIT_CLUSTER_TYPE='hdfs|hive|hbase' ORBIT_PLATFORM='apache|cdh6|cdp7|fi6.5.1' \
ORBIT_HDFS_DEFAULT_FS='...' ORBIT_HDFS_CONFIG_PATH='...' \
python tests/bigdata-crud-smoke.py
```

6. 在本文记录每个平台的结果、Worker 版本、JAR 文件名、Kerberos 是否启用、遇到的问题与修复 commit。未实际跑通的平台必须标注“未验证”，不要填写为通过。
