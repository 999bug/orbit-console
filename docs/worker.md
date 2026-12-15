# Hadoop Worker（Kudu / HDFS / Hive / HBase）

Orbit Console 提供可选的 Java Worker，用于执行 Kudu、HDFS、Hive、HBase 的集群连接测试、CRUD 与定时测试动作。一份源码按 Maven profile 构建四份平台 JAR（`apache`、`cdh6`、`cdp7`、`fi6.5.1`），Worker 启动时读取 `profile.properties` 并在注册/心跳中上报 `platform`；控制面只把 `hdfs` / `hive` / `hbase` 作业派发给平台与集群一致的 Worker。

通用数据源配置字段、操作矩阵、范围限制与定时测试调度见 [数据源与 CRUD](data-sources.md)；平台差异与验收说明见 [平台兼容](hive-platforms.md)。

- [构建 Worker](#构建-worker)
- [部署 Worker](#部署-worker)
- [目标机变更](#目标机变更)
- [注册与令牌](#注册与令牌)
- [支持的操作](#支持的操作)
- [Kerberos 认证](#kerberos-认证)
- [服务排查](#服务排查)
- [删除与重新部署](#删除与重新部署)

## 构建 Worker

在控制服务所在主机执行：

```bash
make build-worker
```

默认依次打包四个 profile，生成：

```text
bin/hadoop-worker-apache.jar
bin/hadoop-worker-cdh6.jar
bin/hadoop-worker-cdp7.jar
bin/hadoop-worker-fi6.5.1.jar
bin/hadoop-worker.jar             # apache 构建副本（兼容）
```

运行全部平台单元测试：`make test-worker`；单独测试/打包某个平台：`mvn -f workers/hadoop-worker/pom.xml test -P <profile>` 与 `mvn -f workers/hadoop-worker/pom.xml package -P <profile>`。

> 注意：四份 fat JAR 体积较大（实测约 apache/cdp7 215 MB、cdh6 196 MB、fi6.5.1 421 MB），发布包体积会相应增加；Docker 镜像不再内置这些 JAR，首次部署某平台时按需下载并缓存到 `<data-dir>/worker-jars`，部署前请确认 Worker 主机磁盘空间与控制服务的数据目录空间。

控制服务优先从 `<agent-bin-dir>/hadoop-worker-<platform>.jar` 读取对应平台 JAR（Worker 记录上的 `platform` 由部署时选择，或由 Worker 注册时上报）；如果 JAR 位于其他位置，使用 `-worker-jar-dir` / `ORBITCONSOLE_WORKER_JAR_DIR` 指定目录，`-worker-jar` / `ORBITCONSOLE_WORKER_JAR` 仍可作为旧路径兼容回退。本地不存在时，控制服务会按当前版本从 GitHub Release 按需下载 `hadoop-worker_<版本>_<platform>.jar` 并缓存到 `<data-dir>/worker-jars`（Docker 镜像即采用此方式，不再内置四平台 JAR）；内网镜像可用 `-worker-jar-base-url` / `ORBITCONSOLE_WORKER_JAR_BASE_URL` 指向目录或 URL 模板。

本地、缓存与下载源均不可用，或下载失败时，Worker 部署接口返回 `503`，不会通过 SSH 下发不完整安装任务。

## 部署 Worker

目标主机需要预装：

- Java 17 或 21（推荐 17；Java 24+ 不可用）
- `curl`
- systemd
- 可访问控制服务的 `public-url`

SSH 账号需要具备 root 或 sudo 权限。项目不会自动安装 Java 或其他系统软件包。

主机的 Agent 安装包只包含基础 Agent，不含大数据运行时；Worker 可在“主机管理 → 一键添加主机”中勾选“同时部署 Worker”随 Agent 一起安装，也可在“Worker 管理 → 部署 Worker”中为已有主机追加部署，部署时需选择目标集群对应的平台（`apache` / `cdh6` / `cdp7` / `fi6.5.1`）。重新部署会自动同步 `kudu,hdfs,hive,hbase` 四项能力。

安装脚本会从 `JAVA_HOME`、SSH 环境的 `PATH`、`/usr/lib/jvm`、`/usr/java`、`/opt` 和 `/usr/local/openjdk-*` 中查找可执行的 Java，并按该顺序选择第一个受支持的 Java 17 或 21 写入 Worker 的 systemd 服务。Java 24+ 已永久移除 Security Manager，Kudu 客户端调用 `Subject.getSubject` 会失败，因此会被跳过；如果只检测到不受支持的版本，安装会直接终止。该过程只检测版本，不会修改系统默认 Java 或 `update-alternatives` 配置。

### 统一部署入口（推荐）

1. 在“主机管理”点击“一键添加主机”：可直接填写 SSH 用户名、密码和 sudo 密码，也可选择已保存凭据；一次提交自动完成 SSH 验证、创建主机并安装 Agent。勾选“同时部署 Worker”并选择平台后，会继续在后台部署 Worker。
2. 也可以先通过 SSH 安装 Agent，再到“Worker 管理”点击“部署 Worker”：选择 Linux 主机和平台即可。手动机器添加时保存的 SSH 密码会自动记为可复用凭据，供后续升级、日志和重新部署使用。
3. 控制服务复用已保存的 SSH 凭据和指纹，自动创建或复用与该主机关联的 Worker 记录并同步全部能力，轮换注册令牌后执行安装脚本。

点击“测试连接并部署”/“测试连接并重新部署”会一次完成 SSH 验证与部署提交，无需额外确认点击。手动添加 Worker 的部署请求会同步等待安装完成，并在弹窗内实时显示部署进度；主机部署和 Worker 列表每 1 秒刷新一次进度。进度包含百分比和当前阶段，例如：准备 Worker JAR、按需下载 JAR（显示已下载/总大小）、连接目标主机、目标主机准备 JAR 并执行安装脚本（显示已耗时）、等待 Worker 注册、部署完成。Worker 记录通过 `install_state`、`install_progress`、`install_message`、`install_error` 对外提供这些状态。

安装脚本的 SSH 执行超时为 20 分钟，用于适配大 JAR（约 200 MB）跨慢速网络传输；等待注册最多 60 秒。控制面只会把轮换令牌后的新注册视为本次部署成功，避免已有 Worker 的旧心跳造成误判；如果 SSH 会话异常断开但 Worker 已使用本次令牌完成注册，也会按安装成功处理。失败时保留脱敏后的错误信息和最后的阶段，可重试。Worker 列表每行提供“日志”按钮，通过主机已保存的 SSH 信息读取最近 `journalctl -u orbit-console-worker@<ID>` 输出。

安装成功后 Worker 名称默认取主机名称，并记录 `host_id` 关联。对已安装的主机再次执行会复用同一条 Worker 记录并重新部署；已有手动添加的 Worker 记录仍可在列表中点击“一键部署”/“重新部署”补充 SSH 信息。

点击部署按钮即表示确认使用测试返回的主机指纹并同意目标机变更；后端仍会拒绝缺少指纹或变更确认的 API 请求。

### 目标机预置 JAR（校验后跳过下载）

跨站点传输大 JAR 较慢时，可以先把对应版本、对应平台的 JAR 预置到目标机，再执行正常的部署/重新部署：

```bash
# 在目标机创建目录并放入与控制面同版本、同平台的 JAR
# 控制面 Docker 宿主机缓存示例：/opt/orbit-console/data/worker-jars/hadoop-worker_<版本>_<平台>.jar
ssh root@<目标机> 'mkdir -p /opt/orbit-console/lib'
scp /path/to/hadoop-worker_<版本>_<平台>.jar root@<目标机>:/opt/orbit-console/lib/hadoop-worker.jar.new
ssh root@<目标机> 'chmod 0644 /opt/orbit-console/lib/hadoop-worker.jar.new && mv -f /opt/orbit-console/lib/hadoop-worker.jar.new /opt/orbit-console/lib/hadoop-worker.jar'
```

部署时控制服务会计算所选平台 JAR 的 SHA-256 并通过 `--jar-sha256` 传给 `install-worker.sh`。安装脚本会按以下顺序处理：

1. 若指定了 `--prebuilt-jar PATH`（手动执行脚本时可用），先校验该文件；否则检查目标机最终路径 `<安装根目录>/lib/hadoop-worker.jar`（默认 `/opt/orbit-console/lib/hadoop-worker.jar`）。
2. 文件存在、非空且 SHA-256 与控制面一致时，直接使用预置文件（校验为 `0644` 权限），打印 `Pre-staged Worker JAR verified ... skipping download`，**跳过从控制服务下载 JAR**，继续配置账号、systemd 服务并重启、注册 Worker。
3. 文件不存在或校验不一致时，打印提示并回退为正常下载；下载到 `/tmp/tmp.XXXXXXXXXX` 的临时文件同样会校验 SHA-256，不一致会中止安装并清理临时文件。
4. 自定义 `--install-root` 时预置路径相应为 `<安装根目录>/lib/hadoop-worker.jar`。JAR 的版本或平台不匹配会因校验不一致而回退下载。

控制面仍需能获取同一平台 JAR（本地 `-worker-jar-dir` / 缓存 / `-worker-jar-base-url`），用于计算期望校验值和作为未预置时的下载源。

## 目标机变更

自动部署会：

- 创建独立的 `orbit-worker` 系统账号。
- 安装 JAR 到 `<安装根目录>/lib/hadoop-worker.jar`，默认 `/opt/orbit-console/lib/hadoop-worker.jar`。
- 创建 `/etc/orbit-console/worker-<Worker ID>.env`，权限为 `0600`，包含 `ORBIT_WORKER_PLATFORM` 与 `ORBIT_WORKER_CAPABILITIES="kudu,hdfs,hive,hbase"`。
- 创建状态目录 `/var/lib/orbit-console-worker/<Worker ID>/`，Worker 会在其中写入 `worker-state.json`。
- 创建 `orbit-console-worker@.service` 模板。
- 启动并启用 `orbit-console-worker@<Worker ID>.service`。
- 以 `orbit-worker` 用户运行 Worker，不直接使用 root。

服务通过 `ReadWritePaths` 明确允许写入对应 Worker 状态目录，并通过 `PrivateTmp=true` 提供独立临时目录；同时启用 `NoNewPrivileges`、`ProtectSystem=strict`、`ProtectHome=true` 等限制。这些设置用于减少文件系统权限，但不是完整沙箱。

## 注册与令牌

创建 Worker 记录时会生成注册令牌，24 小时后过期。部署接口在确认指纹和目标机变更后轮换令牌，并通过 SSH 安装脚本配置服务。

令牌流程：

1. 安装脚本使用注册令牌下载 JAR；下载本身不消费令牌。
2. Worker 首次启动时使用注册令牌调用 `/api/worker/enroll`。
3. 注册成功后，一次性注册令牌被标记为已使用。
4. 控制服务返回长期 Worker 令牌，Worker 将其持久化到状态文件。
5. 后续心跳和作业请求使用长期 Worker 令牌。

普通重启会加载已保存的 Worker 令牌，不再次消耗注册令牌。

安装脚本会把控制服务版本写入 `/etc/orbit-console/worker-<ID>.env` 的 `ORBIT_WORKER_VERSION`，使 Worker 版本与控制台版本保持一致（例如 `v0.3.3`）。Worker 注册和心跳上报该版本，Kudu Worker 列表与 Kudu 工作台据此显示正在运行的 Worker 版本。旧版本安装的 Worker 需要重新部署一次才能更新版本显示。

## 支持的操作

HDFS / Hive / HBase 的完整操作矩阵、请求字段、范围限制与定时测试动作见 [数据源与 CRUD](data-sources.md)。

Kudu 支持：

- 集群连通性测试与状态查询
- 表列表、表描述与表查询
- 创建、删除和重命名表，配置 Hash/Range 分区
- 添加和删除列，查询分区边界与测试列
- 行数据变更、条件查询与分页
- 模拟 TRUNCATE、按逻辑库/前缀/后缀批量删表
- 可取消的维护任务、进度上报与资源冲突保护
- 单表、按逻辑库、按恢复前缀的表结构与数据比对
- 随机删行、测试列添加/替换、生成行写入及定时测试调度
- 自动创建测试表并填充测试数据（工作台手动触发或测试调度每轮执行，默认关闭且参数留空自动设置）
- 修改副本数入口；当前 Kudu Client 1.17.1 不支持，返回 UNSUPPORTED

## Kerberos 认证

大数据平台为 Kudu 开启 Kerberos 时，可在“Kudu 集群”的添加或编辑表单中开启 Kerberos 认证，并填写以下配置：

| 界面字段 | 配置键 | 说明 |
| --- | --- | --- |
| Kerberos 认证 | `kerberos_enabled` | 开启后 Worker 使用 keytab 登录，Kudu 客户端强制双向认证（`requireAuthentication(true)`） |
| Kerberos Principal | `kerberos_principal` | 具备 Kudu 访问权限的客户端 principal，例如 `orbit@EXAMPLE.COM` |
| Keytab 文件路径 | `kerberos_keytab_path` | Worker 主机上的绝对路径，`orbit-worker` 账号必须可读 |
| krb5.conf 路径（可选） | `kerberos_krb5_conf_path` | 留空时使用 Worker 主机的默认 Kerberos 配置（通常为 `/etc/krb5.conf`） |

部署与配置注意事项：

- Keytab 由管理员在 Worker 主机本地准备，控制面不保存 keytab 内容，也不会通过 SSH 下发 keytab。HDFS / Hive / HBase 的 keytab 与 krb5.conf 同样在 Worker 主机本地准备，需保证 `orbit-worker` 账号可读。
- Worker 以 `orbit-worker` 账号运行，systemd 单元启用 `ProtectSystem=strict` 与 `ProtectHome=true`，不能读取 `/home`、`/root` 下的文件。安装脚本会自动创建标准目录 `/etc/orbit-console/keytabs`（`root:orbit-worker`，`0750`）；将 keytab 复制进去并授予只读权限即可：

```bash
sudo install -o root -g orbit-worker -m 0640 /path/to/orbit.keytab /etc/orbit-console/keytabs/orbit.keytab
```

- 若 keytab 放在平台既有目录（例如 `/etc/security/keytabs`），需要确认父目录对 `orbit-worker` 有进入权限，且文件可读；SELinux 主机还需处理文件上下文。
- Master RPC 地址建议使用与 Kudu 服务端 principal（通常为 `kudu/<master-host>@REALM`）匹配的主机名或 FQDN。使用 IP 时需要 Worker 主机具备可用的正向/反向 DNS 或 `/etc/hosts`，并在 `krb5.conf` 中启用相应的 canonicalize 配置，否则 GSSAPI 协商可能失败。
- Worker 每次作业通过 JAAS `Krb5LoginModule` 从 keytab 登录得到 `Subject`，在 `Subject.doAs` 中创建 `KuduClient`。长作业在 TGT 到期前会自动重新登录，并替换同一 `Subject` 内的 Kerberos 凭据，以支持长耗时维护与比对任务。
- 配置自定义 `kerberos_krb5_conf_path` 时，Worker 在登录前设置 `java.security.krb5.conf` 并刷新 Kerberos 配置；多个不同 realm 的集群共用同一 Worker 时，建议使用统一的 `krb5.conf` 或在 Worker 主机层面固定配置。
- Master Web UI 仍按匿名 HTTP 探测。部分 Kerberos 平台会为 Web UI 启用 SPNEGO 并返回 HTTP 401；此时集群状态中的 Web UI 补充信息与表统计会降级，不影响表/行/DDL 等 Kudu RPC 操作。
- Java 版本仍限 17 或 21。Java 24+ 已移除 Security Manager，Kudu 客户端依赖的 `Subject.getSubject` 会直接失败。
- 保存配置后可在“Kudu 集群”页点击“测试连接”验证：测试会执行 Kerberos 登录、连接 Master 并列出表；失败原因会显示在作业错误信息中。

## 任务、进度与调度

维护任务和测试动作通过统一的 Worker 作业协议执行。管理员可在任务中心查看进度、失败数和删除数，并对运行中的任务发起取消；Worker 在扫描、批量删除和写入循环中协作式响应取消。

测试调度持久化在控制服务 SQLite 中，采用固定间隔延迟语义：上一轮完成后等待 `interval_seconds` 再执行下一轮，不补跑错过的轮次。调度支持启停、立即执行、最大执行次数、结束时间和最近运行记录。

主要接口：

- `POST /api/jobs/{id}/cancel`：请求取消运行中的任务。
- `PATCH /api/worker/jobs/{id}/progress`：Worker 上报进度并读取取消标志。
- `GET/POST /api/kudu/test-schedules`：列出或创建测试调度。
- `PUT/DELETE /api/kudu/test-schedules/{id}`：更新或删除调度。
- `POST /api/kudu/test-schedules/{id}/run|toggle`：立即执行或切换启停。
- `GET /api/kudu/test-schedules/{id}/runs`：读取最近运行记录。

## 验证

```bash
# 控制面单元测试
go test ./...

# Worker 四平台单元测试
for profile in apache cdh6 cdp7 fi6.5.1; do
  mvn -q -f workers/hadoop-worker/pom.xml test -P "$profile" || exit 1
done

# 前端类型检查
cd web && npx tsc --noEmit
```

Worker 通过 Kudu Master RPC 访问集群。控制面与 Worker 可以跨地域部署，但应让 Worker 尽量靠近 Kudu；北京控制机到上海 Master RPC 的网络抖动或重置会直接影响作业执行。

真实 Kudu 冒烟脚本仅创建、修改和删除名称带唯一 `orbit_smoke_` 前缀的临时表，不操作现有业务表：

```bash
ORBIT_ADMIN_PASSWORD='<隔离测试实例密码>' \
ORBIT_KUDU_MASTERS='<master1:7051,master2:7051>' \
ORBIT_UI_BASE_URL='http://127.0.0.1:5173' \
python tests/kudu-migration-smoke.py
```

如果测试机无法直连 Master RPC，但能访问参考控制台，可启用仅供测试的参考站 Worker。它仍通过 Orbit 的注册、拉取、进度、取消和结果协议执行，再由参考站同机 API 操作 Kudu；不用于生产：

```bash
ORBIT_REFERENCE_WORKER=1 \
ORBIT_ADMIN_PASSWORD='<隔离测试实例密码>' \
ORBIT_KUDU_MASTERS='<master1:7051,master2:7051>' \
ORBIT_UI_BASE_URL='http://127.0.0.1:5173' \
KUDU_REFERENCE_URL='http://172.20.78.176:8088' \
python tests/kudu-migration-smoke.py
```

与参考控制台进行只读目录、结构、分区和查询比对：

```bash
ORBIT_ADMIN_PASSWORD='<隔离测试实例密码>' \
ORBIT_CLUSTER_ID='<cluster-id>' \
ORBIT_WORKER_ID='<online-worker-id>' \
python tests/kudu-reference-parity.py
```

## 服务排查

将 `<ID>` 替换为控制台显示的 Worker ID：

```bash
systemctl status orbit-console-worker@<ID>
journalctl -u orbit-console-worker@<ID> -n 100 --no-pager
```

检查：

- 控制服务是否能读取有效 JAR。
- 目标主机 Java 版本是否为 17 或 21；Java 24+ 不可用。
- 目标主机能否访问 `public-url`。
- SSH 指纹与目标机变更确认是否完成。
- 注册令牌是否过期或已经使用。
- `/etc/orbit-console/worker-<ID>.env` 和状态文件权限是否正确。

### Java 24+ 导致 getSubject 错误

现象：Worker 已注册，但 Kudu 页面加载表列表失败，错误包含：

```text
java.lang.UnsupportedOperationException: getSubject is not supported
```

原因：Java 24 起 Security Manager 被永久禁用，Kudu 客户端依赖的 `Subject.getSubject` 不再可用。

解决：在目标机安装 Java 17 或 21（例如 `sudo dnf install java-17-openjdk-headless`），然后重新部署 Worker。安装器会选择受支持的版本；如果目标机只有 Java 24+，安装器会直接报错并停止，不会写出不可用的 systemd 服务。

## 删除与重新部署

- “重新部署”会轮换注册令牌、清除旧状态并重新注册。
- 删除控制平面中的 Worker 记录不会自动停止远程主机上的 systemd 服务。
- 需要彻底移除 Worker 时，还应停止并删除对应远程服务、环境文件和状态目录。
