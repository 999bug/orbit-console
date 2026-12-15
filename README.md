<div align="center">
  <img src="docs/assets/readme/hero.svg" alt="Orbit Console · 面向 Linux / Windows 主机的受控文件变更控制台" width="100%" />
  <br /><br />

  <a href="https://github.com/999bug/orbit-console/releases/tag/v0.3.3"><img alt="release v0.3.3" src="https://img.shields.io/badge/release-v0.3.3-6366f1?style=flat-square"></a>
  <a href="https://go.dev/"><img alt="Go 1.24+" src="https://img.shields.io/badge/Go-1.24%2B-00ADD8?style=flat-square&logo=go&logoColor=white"></a>
  <a href="https://react.dev/"><img alt="React 18" src="https://img.shields.io/badge/React-18-61DAFB?style=flat-square&logo=react&logoColor=black"></a>
  <a href="https://www.sqlite.org/"><img alt="Data-SQLite" src="https://img.shields.io/badge/Data-SQLite-003B57?style=flat-square&logo=sqlite&logoColor=white"></a>
  <a href="docs/deployment.md"><img alt="Windows / Linux" src="https://img.shields.io/badge/Platform-Windows%20%7C%20Linux-0f172a?style=flat-square"></a>
  <a href="docs/deployment.md"><img alt="Self-hosted" src="https://img.shields.io/badge/Deploy-Self--hosted-6366f1?style=flat-square"></a>
  <a href="LICENSE"><img alt="MIT License" src="https://img.shields.io/badge/License-MIT-yellow?style=flat-square"></a>
</div>

<br />

<p align="center">
  <strong>面向 Linux / Windows 主机的受控文件变更与大数据测试控制台</strong><br />
  主机与凭据 · 允许根目录 · 文件操作 · 变更任务 · 执行记录 · 审计日志 · Kudu / HDFS / Hive / HBase 数据源工作台与测试调度
</p>

> 控制服务是引力中心，Agent 像卫星一样沿轨道运行。Orbit Console 把主机、SSH 凭据、文件边界、变更任务、审计以及大数据数据源测试收进一个自托管控制台；Agent 只执行白名单文件命令和预定义任务，不提供任意 Shell。

Orbit Console 由 Go 控制服务、Linux / Windows Agent、React 管理端和内嵌 SQLite 组成。管理端构建产物直接嵌入控制服务，生产环境通常只需一个进程和一份数据目录。当前项目处于 **0.x** 阶段，API 与数据结构仍可能调整。

## ✨ 项目亮点

- 🛰️ **主机入轨**：创建主机即生成 24 小时有效的一次性注册令牌（库中只存哈希）；Agent 注册后持续心跳，仪表盘汇总主机与在线状态。
- 🔐 **凭据不落明文**：SSH 凭据与 Hive 密码使用 AES-GCM 加密，密钥派生自控制服务 JWT secret；SSH 安装、ACL 修复和 Worker 部署前必须核对 SHA256 主机指纹并明确确认目标机变更。
- 📁 **文件操作有边界**：所有路径被限制在主机允许根目录内，PathGuard 解析符号链接与 `..`；变更任务的根目录同样不能越界。
- 🧱 **ACL 自动配置**：安装或修复权限时对允许根目录配置 POSIX ACL 与默认 ACL，Linux Agent 以专用服务账号运行；ACL 是授权机制，不是沙箱。
- ⏱️ **变更任务可控**：支持一次性或 Cron 任务、dry-run、递归批量造数、文件数与字节限额、超时和遇错停止。
- 🧾 **执行与审计留痕**：运行状态、文件统计、步骤日志和错误可查；登录、凭据、安装、权限修复与 Worker 操作写入审计日志。
- 🧩 **多平台数据源 Worker**：同一份源码按 `apache` / `cdh6` / `cdp7` / `fi6.5.1` 构建四份 Worker JAR，支持 Kudu、HDFS、Hive、HBase 的 CRUD、Kerberos keytab、只读查询与定时测试调度；不部署不影响基础文件能力。
- 📦 **单进程自托管**：React 管理端嵌入 Go 控制服务，SQLite 内嵌，无外部数据库依赖；发布包开箱即用。

## 🧭 功能地图

| 模块 | 能力 |
| --- | --- |
| **仪表盘** | 主机总数与在线状态、任务与运行概览等统计信息。 |
| **主机管理** | 主机注册、允许根目录、SSH / Windows 目标机、指纹核对、Agent 安装与 ACL 修复。 |
| **SSH 凭据** | 加密保存用户名、密码和可选的 sudo 密码，可按主机复用。 |
| **文件操作** | 目录浏览、文本查看与编辑、上传、下载、新建目录、重命名、删除。 |
| **变更任务** | 一次性 / Cron、dry-run、批量造数、步骤编排、超时与文件 / 字节限额、错误策略。 |
| **执行记录** | 运行状态、文件统计、步骤日志与错误信息。 |
| **审计日志** | 登录、主机、凭据、安装、权限修复和 Worker 等管理操作留痕。 |
| **Kudu 工作台** | 集群连通性、表与分区、行列读写、维护任务、表比对与作业取消。 |
| **HDFS / Hive / HBase 工作台** | 文件读写与目录操作；库表、分区、结构化写入与只读 SQL；命名空间、表、列族与行级读写扫描。 |
| **统一测试调度** | 对 Kudu / HDFS / Hive / HBase 按间隔执行造数与变更动作，记录运行历史，用于验证全量、增量与定时备份。 |
| **Worker 管理** | 按平台部署与注册 Worker，展示平台与能力，按平台匹配数据源集群。 |
| **Agent 协议** | 一次性注册、长期令牌、心跳、长轮询白名单命令与结果上报。 |
| **Windows 支持** | Win10+ 通过管理员 PowerShell 手动安装，注册 SYSTEM 计划任务；文件路径使用反斜杠展示。 |

## 🏗️ 架构

```mermaid
flowchart LR
    U["管理员浏览器<br/>React 管理端"] -->|"管理 API"| C["Go 控制服务"]
    C --> D[("SQLite")]
    C -->|"SSH 安装 / ACL"| A["Linux / Windows Agent"]
    A -->|"注册 · 心跳 · 命令 · 结果"| C
    C -->|"可选多平台 JAR 分发"| W["Hadoop Worker<br/>Kudu / HDFS / Hive / HBase"]
    W -->|"注册 · 心跳 · 作业"| C
```

管理端构建产物嵌入 Go 控制服务，生产环境通常只运行一个控制服务进程；开发环境可单独运行 Vite。Agent 只支持 `file_list`、`file_read`、`file_write`、`file_mkdir`、`file_rename`、`file_delete`、`file_download`、`file_upload` 和 `run_task`，未定义类型（包括任意 Shell）会被拒绝。HDFS / Hive / HBase 操作由平台匹配的 Java Worker 执行，要求集群与 Worker 的 `platform` 一致。

## 🚀 快速开始

### 方式一：下载发布包（推荐）

从 [Releases](https://github.com/999bug/orbit-console/releases) 下载对应系统的包，解压后直接启动，无需安装 Go、Node.js 或 Maven：

| 平台 | 发布包 |
| --- | --- |
| Windows 10+ | `orbit-console_<版本>_windows_amd64.zip` |
| Linux amd64 | `orbit-console_<版本>_linux_amd64.tar.gz` |
| Linux arm64 | `orbit-console_<版本>_linux_arm64.tar.gz` |

**Windows**：解压后双击 `start.bat`。**Linux**：

```bash
chmod +x start.sh
./start.sh
```

发布包已包含控制服务、各平台 Agent 和四平台 Hadoop Worker JAR。需要让远程主机接入时，用**控制机可达地址**启动：

```bash
./start.sh --lan 192.168.1.10        # Windows: start.bat --lan 192.168.1.10
```

地址必须是**控制机的 IP 或域名**，不是被管理主机自己的地址；Windows 防火墙需放行目标主机访问 TCP 8080。

> Windows 二进制未签名，首次运行如出现 SmartScreen 提示，选择“更多信息 → 仍要运行”。

### 方式二：Docker

数据目录必须挂载到容器外。默认使用宿主机目录 `/opt/orbit-console/data`，便于备份和迁移：

```bash
sudo mkdir -p /opt/orbit-console/data
sudo chown -R 10001:10001 /opt/orbit-console/data

docker run -d --name orbit-console --restart unless-stopped \
  -p 8080:8080 \
  -v /opt/orbit-console/data:/data \
  -e ORBITCONSOLE_PUBLIC_URL=http://<控制机IP>:8080 \
  -e ORBITCONSOLE_ADMIN_PASSWORD='change-me' \
  ghcr.io/999bug/orbit-console:v0.3.3
```

<details>
<summary>Docker 部署细节、升级与回滚</summary>

- 镜像以 UID/GID `10001`（`orbit`）运行，宿主机目录必须对该用户可写；`/data` 保存 SQLite 数据库与加密材料，删除容器或更新镜像不会丢失数据。
- 镜像支持 linux/amd64 与 linux/arm64，包含控制服务与各平台 Agent；四平台 Hadoop Worker JAR 不再内置，首次部署某平台 Worker 时会按需从对应 GitHub Release 下载并缓存到数据目录 `/data/worker-jars`。内网环境可通过 `ORBITCONSOLE_WORKER_JAR_BASE_URL` 指向镜像站点，或把 JAR 挂载到数据目录并配置 `ORBITCONSOLE_WORKER_JAR_DIR`。
- 生产环境请把 `latest` 换成固定版本标签（例如 `v0.3.3`）；SELinux 主机给挂载加 `:Z`；Windows/macOS 的 Docker Desktop 请把宿主机路径换成实际目录。
- `ORBITCONSOLE_PUBLIC_URL` 必须是目标主机能访问到的控制服务地址；未设置 `ORBITCONSOLE_ADMIN_PASSWORD` 时，首次启动的随机密码见 `docker logs orbit-console`。
- 升级时保留数据目录，按 [Docker 更新镜像](docs/deployment.md#更新镜像) 替换版本标签；标准单容器部署也可以使用 [一键更新脚本](docs/deployment.md#一键更新脚本)。数据库表结构迁移在启动时自动执行。
- 备份直接针对宿主机目录，例如 `rsync -a /opt/orbit-console/data/ /backup/orbit-console/`；恢复时先停止容器，回填目录后再启动。

</details>

### 方式三：源码构建

环境要求：Go 1.24+、Node.js 22 LTS+ 与 npm；可选 Hadoop Worker 需要 JDK 17 或 21 与 Maven。

**Windows**：

```bat
git clone https://github.com/999bug/orbit-console.git
cd orbit-console
start.bat
```

**Linux**：

```bash
git clone https://github.com/999bug/orbit-console.git
cd orbit-console
make build
chmod +x start.sh
./start.sh
```

<details>
<summary>增量构建、停止与强制重建</summary>

`start.bat` 会先对源码做哈希检查：未变化且产物齐全时跳过构建；变化时才安装前端依赖、构建管理端、Windows 控制服务和 Linux / Windows Agent。构建成功后才停止并替换从同一项目目录启动的旧版控制服务；构建失败时不会停止正在运行的旧版本。

```bat
:: 停止控制端（等价于 stop.bat）
start.bat --stop

:: 强制重建（先停止控制端，否则 exe 被占用）
powershell -ExecutionPolicy Bypass -File scripts\build-all.ps1 -Force
```

`start.sh` 在 Go 与 npm 可用时执行同样的哈希检查，源码变化才重新构建，否则直接使用现有二进制；它不会重启已在运行的进程。完整构建可执行 `bash scripts/build-all.sh`（Windows PowerShell 为 `scripts/build-all.ps1`）。Ctrl+C 可优雅停止控制端；等待超过 10 秒时再按一次 Ctrl+C 会立即退出。

</details>

### 生产部署：systemd

<details>
<summary>systemd 部署步骤</summary>

以下示例使用 `/opt/orbit-console` 存放二进制，使用 `/var/lib/orbit-console` 保存数据：

```bash
sudo groupadd --system orbit-console
sudo useradd --system --gid orbit-console \
  --home-dir /var/lib/orbit-console \
  --shell /usr/sbin/nologin orbit-console
sudo install -d -o orbit-console -g orbit-console \
  /var/lib/orbit-console /opt/orbit-console/bin

sudo install -m 0755 bin/orbit-console-control-linux-amd64 \
  /opt/orbit-console/orbit-console-control
sudo install -m 0755 bin/orbit-console-agent-linux-amd64 \
  /opt/orbit-console/bin/orbit-console-agent-linux-amd64
sudo install -m 0755 bin/orbit-console-agent-linux-arm64 \
  /opt/orbit-console/bin/orbit-console-agent-linux-arm64
sudo cp configs/orbit-console.service /etc/systemd/system/
```

写入 `/etc/orbit-console.env`（权限 `0600`）：

```bash
ORBITCONSOLE_PUBLIC_URL=https://console.example.com
ORBITCONSOLE_ADMIN_USERNAME=admin
ORBITCONSOLE_ADMIN_PASSWORD=replace-with-a-strong-password
```

启动并查看日志：

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now orbit-console
sudo systemctl status orbit-console
journalctl -u orbit-console -n 100 --no-pager
```

ARM64 控制机应将控制服务二进制替换为 `orbit-console-control-linux-arm64`。`configs/orbit-console.service` 的 `ExecStart` 已显式包含 `-listen`、`-data-dir` 和 `-agent-bin-dir`；修改这三项应直接编辑 service 文件，仅设置同名环境变量不会覆盖命令行参数。修改 `/etc/orbit-console.env` 后执行 `sudo systemctl restart orbit-console`；修改 unit 文件则先执行 `sudo systemctl daemon-reload` 再重启。完整步骤见 [部署文档](docs/deployment.md#systemd-部署)。

</details>

### 首次登录

打开 `http://127.0.0.1:8080`，默认用户名为 `admin`。

- 如果启动时设置了 `ORBITCONSOLE_ADMIN_PASSWORD` 或 `-admin-password`，使用该密码登录。
- 如果没有设置，首次启动会生成随机管理员密码；Windows 查看运行 `start.bat` 的控制台输出，Linux / systemd 部署查看控制服务日志（`journalctl -u orbit-console -n 100 --no-pager`）。
- 初始管理员只在数据库没有任何用户时创建，后续修改启动参数不会重置已有账号。

生产环境请配置 HTTPS、强密码和 systemd 服务，见 [部署文档](docs/deployment.md#https-与生产检查)。

### 接入第一台主机

1. 登录控制台；Linux 主机先在「主机管理 → SSH 凭据」保存 SSH 用户名、密码和可选的 sudo 密码。
2. 添加主机，填写已存在的允许根目录（Linux 如 `/srv/data`，Windows 10+ 如 `D:\data`）。可使用「一键添加主机」直接完成 SSH 验证、Agent 安装，并可选同时部署 Worker。
3. Linux 主机在「注册 / 安装 → SSH 一键安装」点击「测试连接并安装 Agent」即可一步完成 SSH 测试与安装；Windows 主机改用管理员 PowerShell 手动安装（见下方）。
4. 在主机详情中管理文件、创建变更任务，并在「执行记录」「审计」中查看结果。

<details>
<summary>Linux Agent：前置条件与一键安装</summary>

目标 Linux 主机需要 SSH 账号（root 或 sudo）、systemd、`curl` 和已存在的允许根目录。配置 ACL 需要 `setfacl`，安装脚本检测到缺失时会尝试通过系统包管理器自动安装 `acl`；自动安装失败时再手动执行：

```bash
# Debian / Ubuntu
sudo apt-get install -y acl
# RHEL / Rocky Linux / AlmaLinux / Fedora
sudo dnf install -y acl
```

一键安装使用 SSH 执行预定义脚本：创建 `orbit-console` 系统用户、安装 Agent、写入并启用 `orbit-console-agent.service`，并对允许根目录递归配置 ACL 与默认 ACL：

```bash
setfacl -R -P -m u:orbit-console:rwX -- /path/to/allowed-root
find -P /path/to/allowed-root -type d \
  -exec setfacl -m d:u:orbit-console:rwx -- {} +
```

Agent 以 `orbit-console` 服务账号运行，不跟随目录树中的符号链接，不修改 SSH / 防火墙配置，也不会自动安装 `acl` 以外的系统软件包。点击安装按钮即确认使用测试返回的主机指纹并同意目标机变更，后端仍会拒绝缺少指纹或变更确认的请求。

安装后：

```bash
systemctl status orbit-console-agent
journalctl -u orbit-console-agent -n 100 --no-pager
```

状态文件默认位于 `/var/lib/orbit-console-agent/state.json`，普通重启会使用已保存的长期令牌恢复心跳。

</details>

<details>
<summary>手动安装 Agent（Linux，含注册令牌）</summary>

在控制台「注册 / 安装 → 手动安装」中点击「生成安装命令与令牌」，也可以下载脚本检查后执行：

```bash
curl -fsSL https://console.example.com/install-agent.sh \
  -o /tmp/orbit-console-install-agent.sh
less /tmp/orbit-console-install-agent.sh
sudo bash /tmp/orbit-console-install-agent.sh \
  --confirm-changes \
  --server https://console.example.com \
  --token 'ENROLLMENT_TOKEN' \
  --install-root /opt/orbit-console \
  --allowed-root /srv/orbit-data
rm -f /tmp/orbit-console-install-agent.sh
```

多个允许根目录重复传入 `--allowed-root`；自定义服务账号使用 `--service-user USER`。脚本必须显式传入 `--confirm-changes`。SSH 一键安装默认安装根目录为 `/opt/orbit-console`，手动脚本默认 `/usr/local`，可用 `--install-root` 覆盖。

只修复 ACL、不安装或重装 Agent：

```bash
sudo bash /tmp/orbit-console-install-agent.sh \
  --confirm-changes \
  --permissions-only \
  --allowed-root /srv/orbit-data
```

</details>

<details>
<summary>Windows 10+ Agent：管理员 PowerShell 手动安装</summary>

Windows 目标主机不使用 SSH、systemd 和 ACL：

1. 添加主机时填写已存在的绝对路径（如 `D:\data`，不能是盘符根目录 `D:\`）。
2. 在主机详情的「注册 / 安装 → 手动安装」点击“生成安装命令与令牌”，切换到「Windows 10+ / 管理员 PowerShell」并复制命令。
3. 在目标机以管理员身份打开 PowerShell 执行。命令包含一次性注册令牌，请勿转发。

安装脚本会下载 `orbit-console-agent-windows-amd64.exe` 到 `%ProgramData%\orbit-console-agent\bin`，写入 `start-agent.cmd`，注册 `OrbitConsoleAgent` 计划任务并以 SYSTEM 身份开机启动，日志写入 `%ProgramData%\orbit-console-agent\agent.log`。通常 1～2 分钟后主机显示 `online` 与 `os=windows`。

运维与卸载：

```powershell
schtasks /Query /TN OrbitConsoleAgent /V /FO LIST
schtasks /Run /TN OrbitConsoleAgent
Get-Content "$env:ProgramData\orbit-console-agent\agent.log" -Tail 50

# 卸载
schtasks /End /TN OrbitConsoleAgent
schtasks /Delete /TN OrbitConsoleAgent /F
Remove-Item -Recurse -Force "$env:ProgramData\orbit-console-agent"
```

Windows Agent 以 SYSTEM 运行，不修改目录 ACL，只依靠允许根目录与路径解析做边界控制；请尽量最小化根目录。计划任务只在开机时启动，未配置崩溃自动重启；当前仅提供 Windows amd64 二进制。

升级 Agent 时，在控制台重新生成并执行安装命令即可，脚本会重建计划任务并原地覆盖二进制。

</details>

需要大数据数据源能力时，执行 `make build-worker` 构建四平台 Worker JAR（或 `mvn -f workers/hadoop-worker/pom.xml package -P <profile>` 单独构建），在「集群管理」添加 Kudu / HDFS / Hive / HBase 集群，在「Worker 管理」按平台部署对应 JAR；目标机需要 Java 17 或 21（Java 24+ 不可用）。控制服务优先读取 `<agent-bin-dir>/hadoop-worker-<platform>.jar`（旧 `hadoop-worker.jar` 作为兼容回退）；本地不存在时会按版本从 GitHub Release 按需下载对应平台 JAR 并缓存到 `<data-dir>/worker-jars`，离线环境可用 `-worker-jar-base-url` / `ORBITCONSOLE_WORKER_JAR_BASE_URL` 指定镜像地址；目标机也可预置同版本同平台 JAR 到 `/opt/orbit-console/lib/hadoop-worker.jar`，部署时校验 SHA-256 匹配后跳过下载。详见 [Hadoop Worker](docs/worker.md)、[数据源与 CRUD](docs/data-sources.md)、[平台兼容](docs/hive-platforms.md)。

## 🔐 安全边界

- **应用层边界是允许根目录**：Agent 使用 PathGuard 检查路径，并解析符号链接与 `..` 防止越界；变更任务的根目录也必须是允许根目录本身或其子目录。
- **ACL 不是沙箱**：ACL 只授予服务账号对指定目录的读写权限，服务账号仍具备操作系统用户权限。只配置确实需要管理的目录，删除允许根目录时应同步回收 ACL。
- **凭据加密、令牌只存哈希**：SSH 凭据与 Hive 密码使用 AES-GCM 加密，密钥派生自 JWT secret；一次性注册令牌有效期 24 小时，注册令牌与长期 Agent / Worker 令牌在库中只保存哈希。Worker 作业在派发时才注入解密后的 Hive 密码，库中只保存密文。
- **数据源范围限制**：HDFS / Hive / HBase 集群可配置允许的路径、库前缀或 namespace；配置后控制面与 Worker 双重拒绝越界操作，删除等破坏性操作必须显式确认。
- **指纹与变更确认**：SSH 安装、ACL 修复和 Worker 部署必须核对 SHA256 主机指纹并明确确认目标机变更；缺少确认时后端会拒绝请求。
- **Shell 边界要说清**：Agent 不支持任意 Shell，但控制服务仍会通过 SSH 执行预定义 Bash 安装脚本；“Agent 无任意 Shell”不等于整个系统完全不使用 Shell。
- **生产环境加固**：使用 HTTPS 反向代理，限制 8080 端口来源，保护数据目录（数据库与加密材料），设置强管理员密码，定期备份并验证恢复。
- **敏感信息不进公开渠道**：不要在 Issue 或 Pull Request 中提交真实凭据、令牌、数据库或主机敏感信息。
- **审计有边界**：审计日志记录登录、主机、凭据、安装、权限修复与 Worker 等管理操作，但不代表所有文件读取内容都会进入审计；更细粒度追踪应结合操作系统审计或文件系统日志。

<details>
<summary>已知限制</summary>

- 不提供任意 Shell 命令通道；Hive 工作台只允许受限只读 SQL，写操作只能通过结构化表单生成白名单 DDL/DML。
- 当前为单一控制服务 + 内嵌 SQLite，不包含多副本高可用机制。
- ACL 依赖目标文件系统支持 POSIX ACL；删除允许根目录不会自动撤销已授予的 ACL。
- 删除 SSH 凭据不会停止已注册 Agent；删除控制平面 Worker 记录不会自动停止远程 systemd 服务。
- Windows Agent 以 SYSTEM 运行，拥有本机完整文件权限，边界主要依赖允许根目录与路径解析。
- 四份平台 Worker JAR 体积较大（约 196–421 MB），发布包体积相应增加；Docker 镜像改为按需下载单平台 JAR，不再内置四份大文件。
- HDFS / Hive / HBase 的真实集群（Apache / CDH6 / CDP7 / FusionInsight 6.5.1）验收需要现场环境，当前仓库提供验收脚本与清单；未在真实集群跑通的平台请在验收记录中标注未验证。
- 仓库尚未配置常规 CI；发布工作流（手动触发）会运行 Go 与四平台 Worker 测试。

</details>

## 📚 文档

| 文档 | 内容 |
| --- | --- |
| [部署](docs/deployment.md) | 构建、启动、配置、LAN 模式、systemd、Docker 与 HTTPS |
| [Agent 使用](docs/agent.md) | 主机注册、安装、ACL、文件操作与变更任务 |
| [Windows 使用](docs/windows.md) | 控制端启动、增量构建、Windows Agent 安装与计划任务运维 |
| [Hadoop Worker](docs/worker.md) | 多平台 Worker 构建、部署、注册、支持操作与服务排查 |
| [数据源与 CRUD](docs/data-sources.md) | HDFS / Hive / HBase / Kudu 配置字段、操作矩阵、范围限制与定时测试调度 |
| [平台兼容](docs/hive-platforms.md) | CDH6 / CDP7 / FusionInsight 6.5.1 / Apache 的平台差异与验收步骤 |
| [架构说明](docs/architecture.md) | 组件职责、协议流程、数据存储与安全模型 |
| [故障排查](docs/troubleshooting.md) | 安装、权限、离线、Worker 等常见问题 |
| [发布流程](docs/release.md) | 版本号、手动触发发布、产物与镜像验证 |

## 🧪 开发与测试

```bash
# Go 测试与静态检查
make test
go vet ./...

# 前端类型检查与构建
cd web
npm install
npm run build

# 四平台 Hadoop Worker 测试（需要 JDK 17/21 与 Maven）
make test-worker
```

<details>
<summary>本地开发服务器</summary>

分别启动控制服务与 Vite：

```bash
go run ./cmd/control \
  -listen :8080 \
  -public-url http://127.0.0.1:8080 \
  -data-dir ./data \
  -agent-bin-dir ./bin \
  -admin-username admin \
  -admin-password 'change-me'
```

```bash
cd web
npm install
npm run dev
```

前端开发服务器默认位于 `http://127.0.0.1:5173`，会将 `/api`、`/install-agent.sh` 和 `/install-agent.ps1` 代理到 `http://localhost:8080`。

</details>

欢迎通过 Issue 和 Pull Request 反馈问题或提交改进。提交前请运行相关测试，并尽量保持变更聚焦；仓库尚未配置常规 CI，发布工作流（手动触发）会运行 Go 与四平台 Worker 测试。

## 📁 项目结构

```text
orbit-console/
├─ cmd/
│  ├─ control/             # 控制服务入口
│  └─ agent/               # Agent 入口
├─ internal/
│  ├─ control/             # API、认证、SSH 安装、调度、审计、Worker 与通用测试调度
│  ├─ agent/               # 注册、心跳、文件命令、任务调度与执行
│  └─ shared/              # 协议与共享类型
├─ web/                    # React 18 · TypeScript · Vite · Ant Design
├─ workers/hadoop-worker/  # 可选 Hadoop Worker（Kudu / HDFS / Hive / HBase，Java）
├─ scripts/                # 构建、打包、Docker 更新
├─ configs/                # systemd unit 与环境变量示例
├─ docs/                   # 部署、Agent、Windows、Worker、数据源、平台兼容与排障
└─ tests/                  # 大数据 CRUD 冒烟与 Kudu 比对脚本
```

## 📦 版本与发布

当前版本 **v0.3.3** — [Release Notes](https://github.com/999bug/orbit-console/releases/tag/v0.3.3)。项目仍处于 **0.x** 阶段，API 路径与数据结构可能调整。

- 发布通过 GitHub Actions 手动触发：测试 → 构建 → 打包 / 镜像 → 发布，产物包括 Windows amd64、Linux amd64 / arm64 发布包、四平台 `hadoop-worker_<版本>_<platform>.jar`、`SHA256SUMS` 与多架构容器镜像。
- 容器镜像：`ghcr.io/999bug/orbit-console:v0.3.3`，支持 linux/amd64 与 linux/arm64；非预发布版本会同步更新 `latest`。
- Windows 二进制未签名，首次运行会出现 SmartScreen 提示；首次推送镜像后，需在仓库 Packages 页面把包可见性设为 Public，匿名 `docker pull` 才能成功。
- 发布包不包含真实配置或凭据，只包含 `configs/orbit-console.env.example`；下载后可用 `sha256sum -c SHA256SUMS` 校验。
- 发布细节、产物校验与回滚见 [发布流程](docs/release.md)。

## 📄 License

[MIT](LICENSE) © 2026 Orbit Console contributors

---

<p align="center">
  如果 Orbit Console 对你有帮助，欢迎点一个 ⭐ Star。
</p>
