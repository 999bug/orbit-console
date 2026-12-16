# 实施进度

## 2026-11-26
- 已确认 Agent 架构和 MVP 范围。
- 已创建实施计划与需求记录。
- 已初始化 Go module、共享协议和前端静态资源占位。
- 已实现控制服务：SQLite、认证、仪表盘、主机、任务、文件命令代理、Agent 协议、制品传输、SSH 测试/安装、审计。
- 控制服务已通过 go test ./internal/control ./cmd/control。
- 已新增端到端协议测试，覆盖登录、创建主机/任务、Agent 注册、心跳、文件命令往返、上传下载制品和运行记录。
- 控制服务已成功交叉编译 Windows amd64、Linux amd64 和 Linux arm64。
- Agent 与 React 管理端正在并行实现。
- 已完成 Agent、React 管理端及安全修正；go test、go vet、前端构建均通过。
- 已交叉编译 Windows/Linux 控制服务与 Linux amd64/arm64 Agent。
- 已在 Windows 127.0.0.1:18081 启动隔离控制服务，并在 WSL Ubuntu 启动最新 Linux Agent；真实 Agent 注册成功且主机在线。
- 已修复最终复核发现的 Cron 心跳重建、定时任务积压、长任务命令过期、运行记录持久化门禁和命令派发令牌隔离问题。
- 已新增并通过安全回归测试：注册令牌一次性、根目录热同步、JWT 注销撤销、命令租约回收、过期派发结果 409。
- 真实 WSL Agent 已完成手动任务和全部核心文件操作验证；上传下载字节一致，浏览器式重命名载荷兼容。
- 真实定时任务使用 `@every 2s` 执行成功并产生 `trigger=scheduled` 运行记录；dry-run 成功且未写入目标文件。
- 真实安全验证通过：路径穿越 409、符号链接逃逸 409、允许根目录撤销后旧路径 409、新根目录正常读写、根目录恢复后旧路径恢复访问。
- 浏览器连接器已验证登录页渲染且无控制台错误；认证页面级操作受连接器凭据边界限制，认证与业务链路使用真实 HTTP 端到端测试覆盖。
- 最终 `go test -count=1 ./...`、`go vet ./...`、前端生产构建、Bash/PowerShell 构建脚本语法检查均通过。
- 已生成并核验 Windows amd64 控制端/Agent、Linux amd64/arm64 控制端/Agent；Windows PE 头为 x86-64，Linux 产物为对应架构静态链接二进制。
- 最终 Windows 控制端在独立端口完成冒烟测试：登录页 200、未认证 API 401、登录后主机 API 200、嵌入 JS 资源 200。
- 已停止全部隔离测试进程并清理 Windows/WSL 临时数据库、状态文件、测试目录和旧开发二进制。
- 已完成主机保护目录编辑：主机列表和详情页均可修改名称、描述与允许根目录，并提示移除目录对任务的影响。
- 已完成 SSH 凭据管理：管理员可创建、查看元数据和删除凭据；密码与 sudo 密码加密存储，API、审计和浏览器均不返回明文。
- 已完成凭据一键添加：选择凭据并验证 SSH 后创建主机，自动打开安装页；Agent 安装仍需勾选确认主机指纹。
- 已修正仪表盘主机状态统计和今日运行口径，并新增待注册、离线主机数量展示。
- 已新增凭据加密/防篡改、API 保密与管理员权限、模拟 SSH 一键添加、主机状态一致性、日历日统计和根目录更新回归测试。
- 已通过 `go test -count=1 ./...`、`go vet ./...`、前端生产构建、Bash/PowerShell 脚本语法检查。
- 已使用原生 Playwright 完成登录后 UI 验证，覆盖凭据创建、保护目录编辑、一键添加表单、已保存凭据选择和仪表盘计数，无控制台错误。
- 已重新生成 Windows amd64 控制端/Agent、Linux amd64/arm64 控制端/Agent；二进制架构检查通过，Windows 控制端健康检查、登录、主机 API 和前端资源冒烟测试通过。
- 已停止本轮隔离服务并清理临时数据库、Cookie、截图和 UI 测试脚本。

## 2026-12-15
- ✅ 已完成（Mock/单元层面）：HDFS / Hive / HBase CRUD、Kerberos、四平台 Worker 构建与通用定时测试调度，以及前端多数据源布局重构。
  - 控制面：集群类型扩展与配置校验（HDFS/Hive/HBase、platform、范围限制、可选 Kerberos）、Hive 密码 AES-GCM 加密/脱敏/派发时注入、Worker platform 与平台 JAR 选择、操作白名单与资源锁泛化、`test_schedules` / `test_schedule_runs` 通用调度与旧 Kudu 调度幂等迁移、旧 `/api/kudu/test-schedules` 兼容层。
  - Worker：Maven 四 profile（apache/cdh6/cdp7/fi6.5.1），`JobRouter` 分派到 Kudu/HDFS/Hive/HBase Handler，`PlatformProfile` 平台差异集中处理，`HadoopKerberos`/`KerberosLogin` 泛化，HDFS/Hive/HBase 连接与 CRUD/定时测试动作实现，`@Primary JobRouter` 修复 Spring 多 Handler 注入歧义。
  - 前端：导航按“数据源工作台 / 集群与节点 / 测试与任务 / 主机与变更 / 系统”重组；新增 HDFS 文件、Hive 库表、HBase 表、通用测试调度与任务中心页面；统一目标栏/分节导航/页头/样式与响应式布局；集群表单按类型动态字段，Worker 部署选择平台 JAR；保留旧 Kudu 路由兼容。
  - 验证：`go test ./...` 与 `go vet ./...` 通过；Java 四 profile `mvn test` 全部通过；四 profile `package` 生成 `bin/hadoop-worker-{apache,cdh6,cdp7,fi6.5.1}.jar`（约 196–421 MB）；`bash scripts/build-all.sh` 通过；Playwright 在 1440/768 及 390 宽度完成登录、导航、集群表单、HDFS/Hive/HBase 工作台、测试调度、Worker 与任务中心验证，无控制台错误、无横向溢出（使用 Mock Worker，截图位于临时目录）。
  - 待完成：真实 Apache / CDH6 / CDP7 / FI6.5.1 集群的连接、Kerberos、HA 与 CRUD/定时动作验收（需提供可访问测试集群、Worker 主机、配置文件与 keytab）；按 `docs/hive-platforms.md` 步骤执行 `tests/bigdata-crud-smoke.py` 并回填结果。

## 2026-12-15（自动化与日志）
- 主机管理“一键添加主机”支持直接填写 SSH 凭据，一次提交自动完成 SSH 验证、创建主机、安装 Agent；可勾选同时部署 Worker。手动输入密码会自动保存为可复用 SSH 凭据，Worker 日志/升级/重新部署可继续使用。
- Worker 管理统一为“部署 Worker”入口：从主机部署/重新部署自动同步四项能力，修复重新部署时 capabilities 仅 `kudu` 导致 enrollment 403 的问题；Worker 列表新增“日志”按钮，通过主机已保存 SSH 信息拉取 `journalctl`。
- Worker 安装脚本自动创建 `/etc/orbit-console/keytabs` 目录。
- Kudu 新增自动建表并填充测试数据：工作台“自动建表”手动批量入口（`kudu.tables.autocreate`）与测试调度动作 `create_tables`；所有参数可选，默认关闭且不预填任何设置，留空使用自动参数。
- 验证：`go test ./...`、`go vet ./...`、Java Worker 四平台测试、前端 `npm run build` 与单元测试、本地 9099 端口 Playwright UI 冒烟（1440/768 截图）通过。

## 2026-12-15（Worker JAR 按需下载）
- Docker 镜像不再包含四平台 Worker JAR（体积从约 1.3 GB 降到轻量控制面）；`.dockerignore` 排除 Worker JAR 避免进入构建上下文。
- 控制服务新增 `-worker-jar-base-url` / `ORBITCONSOLE_WORKER_JAR_BASE_URL`；本地/`-worker-jar-dir` 未提供对应平台 JAR 时，按当前版本从 GitHub Release 下载 `hadoop-worker_<版本>_<platform>.jar` 并缓存到 `<data-dir>/worker-jars`，支持 `{platform}`/`{version}`/`{version_no_v}`/`{filename}` 模板，下载失败返回明确错误；新增下载缓存与失败路径测试。
- 发布版本准备：v0.3.1。

## 2026-12-15（安装修复、部署进度与版本统一）
- Agent 安装脚本缺少 `setfacl` 时自动通过 `apt-get` / `dnf` / `yum` / `microdnf` / `zypper` / `apk` 安装 `acl` 包，自动安装失败时给出明确提示；一键添加主机失败时回滚刚创建的主机记录，避免重复记录。
- 简化主机与 Worker 部署界面：SSH 测试与安装合并为“测试连接并安装 Agent/重新部署”，手动 Worker 部署合并为“测试连接并部署 Worker/重新部署”；移除重复勾选确认与冗余提示，手动安装改为点击“生成安装命令与令牌”；测试成功后无需再次确认。
- Worker 版本统一使用控制服务版本（`--worker-version`），不再使用 JAR 修改时间+哈希的 `20200101.0000-...` 格式。
- Worker 部署增加持久化进度：新增 `install_progress` / `install_message` 字段，记录 JAR 准备/下载进度、SSH 安装脚本执行（含已耗时）、等待注册和完成/失败阶段；Worker 列表、主机部署弹窗与手动部署弹窗实时显示进度条与当前阶段。
- 修复慢速网络下 Worker 假失败：安装脚本 SSH 超时从 5 分钟提升到 20 分钟；SSH 超时/断开时如果 Worker 已用本次令牌完成注册则按成功处理；等待注册只认本次轮换令牌后的新注册，避免旧 Worker 心跳误判。
- 发布版本准备：v0.3.2。

## 2026-12-15（预置 JAR 与 HDFS 路径兼容）
- Worker 部署支持目标机预置 JAR：控制面计算所选 JAR 的 SHA-256 并通过 `--jar-sha256` 传给安装脚本；目标机优先校验 `--prebuilt-jar` 或 `<install-root>/lib/hadoop-worker.jar`，校验匹配后跳过 `/api/worker/download` 下载，不匹配则告警回退下载；下载到 `/tmp` 的临时文件也会校验 SHA-256，不匹配中止安装并清理。
- HDFS 路径修复：Worker `HdfsService` 输出目录条目与测试文件列表时改用 URI 路径部分（`/hbase`），不再返回 `hdfs://authority/hbase`；控制面 `normalizeHdfsPath` 与 Worker `HdfsPathGuard` 同时兼容完整 `hdfs://` URI 并规范化；前端 HDFS 文件页统一规范化后端返回的目录条目路径，修复点击目录名/“进入”报 `HDFS path must be absolute: hdfs://...`。
- 真实环境探测（Worker 主机直连已配置的 CDH6 集群）：HDFS 可列出 `/` 与 `/hbase`；Hive `default.test`、`t1500_db`、`yanty_*` 等正常表可 DESCRIBE/SELECT，`biz_demo` 表因 HiveServer 端缺存储处理器类（`KuduStorageHandler` / `ClassNotFoundException`）失败；HBase 连接与 Kerberos 认证成功但 `devuser` 无权限，服务端 ACL 过滤导致命名空间/表列表为空且直接读取被拒。需管理员授予 HBase 权限或提供控制台登录后进行 API/UI 端到端复测。
- 发布版本准备：v0.3.3。

## 2026-12-16（生产环境集成测试与 Hive 非分区表修复）
- 使用生产控制台 admin 会话对已配置的 HDFS / Hive / HBase / Kudu 环境执行真实 API 与 UI 集成测试（测试临时数据均已清理，未记录任何凭据）。
- HDFS：连接测试通过；列目录（含完整 URI 规范化）、mkdir、write、read、stat、list、rename、delete 通过；append 持续失败于单 DataNode pipeline 替换错误（`Failed to replace a bad datanode ... no more good datanodes available`），属于集群环境问题；生产页面点击 `hbase` 目录名与返回上级均正常且无错误提示。
- Hive：连接测试、数据库清单（7 个库）、表清单、表结构/数据预览、只读 SQL 在 `default`、`t1500_db`、`yanty_*` 等正常表通过；`biz_demo` 表在 HiveServer 端缺 `KuduStorageHandler` 导致 `ClassNotFoundException`；临时库建库、建表、DESCRIBE、删表删库通过，`INSERT` 因 Hive on Spark 无法创建 Spark client（`SparkTask` / `spark-submit` exit 1）失败，属集群环境问题。
- 修复 Hive 非分区表点击报错：Worker `hive.partitions.list` 先通过 DESCRIBE 判断是否存在分区列，非分区表直接返回空分区列表，不再执行 `SHOW PARTITIONS` 报错；前端 Hive 页面仅在有分区列时请求分区接口，并在切换表时清理旧结构/预览/分区状态。新增 Java 单测覆盖非分区表与分区表分支，Playwright 本地 mock 验证非分区表不再请求分区接口且无错误提示、分区表正常展示。
- HBase：连接与 Kerberos 测试通过（版本 `2.1.0-cdh6.3.2`），但 `devuser` 仍无访问权限，服务端 ACL 过滤导致命名空间/表列表为空，describe/scan 返回 `AccessDeniedException`；需 HBase 超级管理员授权后复测。
- Kudu：三个已配置集群的 `cluster.test`、`cluster.status`、`tables.list`、`table.describe`、`table.query` 均通过（超大数据表首次查询超过 180 秒超时，小表查询正常）；Kudu 工作台与“自动建表”弹窗默认留空参数显示验证通过；自动建表/删表的真实生产写入测试被自动模式拦截，待用户明确授权。
- 发布版本准备：v0.3.4。
