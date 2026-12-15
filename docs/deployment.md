# 部署

本文介绍 Orbit Console 的构建、启动、配置和生产部署方式。

- [环境要求](#环境要求)
- [发布包部署](#发布包部署)
- [Docker 部署](#docker-部署)
  - [一键更新脚本](#一键更新脚本)
  - [更新镜像](#更新镜像)
- [获取源码](#获取源码)
- [构建](#构建)
- [启动](#启动)
- [配置](#配置)
- [远程 Agent 与网络可达性](#远程-agent-与网络可达性)
- [systemd 部署](#systemd-部署)
- [HTTPS 与生产检查](#https-与生产检查)

## 环境要求

| 组件 | 要求 |
| --- | --- |
| 发布包（Windows / Linux） | 对应操作系统与可用端口；无需 Go、Node.js、Maven |
| Docker | Docker 20.10+，可访问 `ghcr.io` |
| 源码构建 | Go 1.24+、Node.js 22 LTS+、npm |
| Windows 一键启动 | Windows PowerShell；源码构建还需要 Go、Node.js、npm |
| Linux Agent 目标主机 | Linux、Bash、systemd、`curl` |
| Windows Agent 目标主机 | Windows 10 及以上、管理员 PowerShell |
| 目录 ACL | `setfacl`，通常由 `acl` 软件包提供；安装脚本缺少时会尝试自动安装 `acl` |
| Kudu Worker 构建机 | JDK 17+、Maven |
| Kudu Worker 目标主机 | Java 17 或 21、`curl`、systemd |

控制服务可运行在 Windows 和 Linux 上。当前构建脚本生成 Windows amd64、Linux amd64 和 Linux arm64 的控制服务与 Agent，不生成 macOS 二进制。

## 发布包部署

从 [Releases](https://github.com/999bug/orbit-console/releases) 下载对应系统的发布包。发布包包含控制服务、各平台 Agent、可选的 Kudu Worker JAR 和文档，无需安装构建工具链。

Windows：

```bat
:: 解压后进入目录
start.bat
```

Linux：

```bash
tar -xzf orbit-console_<版本>_linux_amd64.tar.gz
cd orbit-console_<版本>_linux_amd64
chmod +x start.sh
./start.sh
```

启动脚本会在解压目录创建 `data/` 保存 SQLite 数据和 `bin/` 存放 Agent 二进制。远程主机接入使用 `start.bat --lan <控制机IP>` 或 `./start.sh --lan <控制机IP>`。未设置 `ORBITCONSOLE_ADMIN_PASSWORD` 时，首次启动生成的随机管理员密码打印在控制台或服务日志中。

`start.sh` 在没有 Go/npm 或没有构建脚本时直接使用 `bin/` 中的预编译二进制；`start.bat` 在缺少 Go/Node.js 或构建脚本时同样回退到预编译二进制。

## Docker 部署

数据目录（SQLite 数据库与加密材料）必须放在容器外。默认使用宿主机目录绑定，便于直接备份：

```bash
sudo mkdir -p /opt/orbit-console/data
sudo chown -R 10001:10001 /opt/orbit-console/data

docker run -d --name orbit-console --restart unless-stopped \
  -p 8080:8080 \
  -v /opt/orbit-console/data:/data \
  -e ORBITCONSOLE_PUBLIC_URL=http://<控制机IP>:8080 \
  -e ORBITCONSOLE_ADMIN_PASSWORD='change-me' \
  ghcr.io/999bug/orbit-console:v0.1.2
```

- 镜像以 UID/GID `10001`（`orbit`）运行；绑定宿主机目录时必须保证该目录可写，否则 SQLite 无法创建数据库。
- 使用独立磁盘时，先把磁盘挂载到宿主机（例如 `/opt/orbit-console`），再在其下创建 `data` 目录并授权。
- SELinux 主机（如 RHEL/CentOS）挂载时追加 `:Z`：`-v /opt/orbit-console/data:/data:Z`。
- 备份直接针对宿主机目录，例如 `rsync -a /opt/orbit-console/data/ /backup/orbit-console/`；恢复时先停止容器，回填目录后再启动。
- 也可以改用 Docker 命名卷 `-v orbit-console-data:/data`：无需手动建目录和授权，Linux 下数据位于 `/var/lib/docker/volumes/orbit-console-data/_data`，但路径较深，手动备份不如绑定目录直观。
- 镜像支持 linux/amd64 与 linux/arm64，包含控制服务与各平台 Agent；Worker JAR 按需下载并缓存在数据目录 `worker-jars/`。
- `ORBITCONSOLE_PUBLIC_URL` 必须是目标主机能访问到的控制服务地址；只在本机管理时可以使用 `http://127.0.0.1:8080`。
- 生产环境固定版本标签（例如 `ghcr.io/999bug/orbit-console:v0.1.2`），不要长期使用 `latest`。
- 未设置 `ORBITCONSOLE_ADMIN_PASSWORD` 时，随机管理员密码见 `docker logs orbit-console`。
- 容器内默认监听 `0.0.0.0:8080`；需要 HTTPS 时在容器前放置反向代理。

### 一键更新脚本

标准单容器部署（宿主机目录绑定、8080 端口）可以使用仓库中的 `scripts/update-docker.sh` 一键更新。脚本会拉取新镜像、停止容器、备份数据目录、把旧容器保留为 `<容器名>-previous`、启动新容器并等待健康检查；健康检查失败时会自动恢复旧容器。

下载并执行：

```bash
curl -fsSLO https://raw.githubusercontent.com/999bug/orbit-console/main/scripts/update-docker.sh
chmod +x update-docker.sh
sudo ./update-docker.sh v0.1.2
```

首次使用建议先预览命令：

```bash
sudo ./update-docker.sh v0.1.2 --dry-run
```

脚本默认值：

| 项目 | 默认值 | 环境变量 |
| --- | --- | --- |
| 容器名 | `orbit-console` | `CONTAINER` |
| 镜像仓库 | `ghcr.io/999bug/orbit-console` | `IMAGE_REPO` |
| 数据目录 | `/opt/orbit-console/data` | `DATA_DIR` |
| 宿主机端口 | `8080` | `PORT` |
| 备份目录 | `/var/backups/orbit-console` | `BACKUP_DIR` |
| 控制服务地址 | 从现有容器读取 | `PUBLIC_URL` |
| 健康检查超时 | `90` 秒 | `HEALTH_TIMEOUT` |

非交互环境加 `--yes`。例如自定义数据目录和端口：

```bash
sudo DATA_DIR=/data/orbit PUBLIC_URL=http://192.168.1.10:8080 PORT=8080 \
  ./update-docker.sh v0.1.2 --yes
```

脚本完成后会打印备份文件路径。确认新版本正常后可删除旧容器：

```bash
docker rm -f orbit-console-previous
```

如果旧版本无法使用新版本迁移过的数据，按脚本输出的提示恢复备份，确认备份路径后再执行。

该脚本只覆盖文档中的标准 `docker run` 部署。使用命名卷、自定义网络、额外 `docker run` 参数或自定义 `ORBITCONSOLE_LISTEN` 时，请按下一节手动更新，或把脚本复制出来按实际参数调整。

### 更新镜像

数据目录在容器外，更新时只替换容器，不要删除 `/opt/orbit-console/data`。以下命令中的 `v0.1.2` 替换为要升级到的版本标签。`docker pull` 只下载本机缺失的镜像层；镜像只包含控制服务与 Agent，Worker JAR 按需下载并复用在数据目录 `worker-jars/` 缓存中。

1. 记录当前版本并拉取新镜像：

   ```bash
   curl -fsS http://127.0.0.1:8080/api/health
   docker pull ghcr.io/999bug/orbit-console:v0.1.2
   ```

2. 停止容器后备份数据目录，保证 SQLite 的 WAL 已落盘：

   ```bash
   docker stop orbit-console
   sudo mkdir -p /backup
   sudo tar -C /opt/orbit-console -czf /backup/orbit-console-$(date +%F-%H%M).tar.gz data
   ```

3. 删除旧容器：

   ```bash
   docker rm orbit-console
   ```

   删除容器不会删除宿主机上的 `/opt/orbit-console/data`；如果使用命名卷 `orbit-console-data`，删除容器时不要加 `-v`。

4. 用原来的挂载和 `ORBITCONSOLE_PUBLIC_URL` 启动新容器，只替换镜像标签：

   ```bash
   docker run -d --name orbit-console --restart unless-stopped \
     -p 8080:8080 \
     -v /opt/orbit-console/data:/data \
     -e ORBITCONSOLE_PUBLIC_URL=http://<控制机IP>:8080 \
     ghcr.io/999bug/orbit-console:v0.1.2
   ```

   `ORBITCONSOLE_ADMIN_PASSWORD` 只在数据库没有用户时创建初始管理员，更新时无需重复设置。SELinux 主机仍需给挂载加 `:Z`；Windows/macOS 的 Docker Desktop 需把宿主机路径换成实际目录。

5. 验证版本和数据：

   ```bash
   curl -fsS http://127.0.0.1:8080/api/health
   docker logs --tail 50 orbit-console
   ```

   `/api/health` 返回的 `version` 应变为新版本。登录后检查主机、任务和 Worker 是否正常。

回滚时停止并删除新容器，用旧版本标签和同一数据目录启动。新版本可能已经迁移数据库结构，最稳妥的回滚方式是先恢复第 2 步的备份，再启动旧版本。

## 获取源码

```bash
git clone https://github.com/999bug/orbit-console.git
cd orbit-console
```

## 构建

### 完整构建

Linux、Git Bash 或其他可运行 Bash 的环境：

```bash
make build
```

等价于：

```bash
bash scripts/build-all.sh
```

脚本会安装前端依赖、构建管理端，并生成以下二进制：

```text
bin/orbit-console-control-windows-amd64.exe
bin/orbit-console-agent-windows-amd64.exe
bin/orbit-console-control-linux-amd64
bin/orbit-console-control-linux-arm64
bin/orbit-console-agent-linux-amd64
bin/orbit-console-agent-linux-arm64
```

Windows PowerShell：

```powershell
powershell -ExecutionPolicy Bypass -File scripts/build-all.ps1
```

### 当前平台构建

```bash
make build-control
make build-agent
```

### Hadoop Worker（多平台 JAR）

Worker 不属于默认构建产物，需要单独构建。默认 `make build-worker` 会依次使用 `apache` / `cdh6` / `cdp7` / `fi6.5.1` 四个 Maven profile 打包：

```bash
make build-worker
```

生成：

```text
bin/hadoop-worker-apache.jar
bin/hadoop-worker-cdh6.jar
bin/hadoop-worker-cdp7.jar
bin/hadoop-worker-fi6.5.1.jar
bin/hadoop-worker.jar             # apache 构建副本，兼容旧部署与旧 Worker
```

只构建单个平台：

```bash
mvn -f workers/hadoop-worker/pom.xml package -P cdh6
cp workers/hadoop-worker/target/hadoop-worker.jar bin/hadoop-worker-cdh6.jar
```

控制服务优先从 `<agent-bin-dir>/hadoop-worker-<platform>.jar` 读取对应平台 JAR，旧路径 `<agent-bin-dir>/hadoop-worker.jar` 作为兼容回退；也可通过 `-worker-jar` / `ORBITCONSOLE_WORKER_JAR` 指定兼容 JAR，或通过 `-worker-jar-dir` / `ORBITCONSOLE_WORKER_JAR_DIR` 指定平台 JAR 目录。本地不存在时，控制服务会按当前版本从 GitHub Release 按需下载 `hadoop-worker_<版本>_<platform>.jar` 并缓存到 `<data-dir>/worker-jars`；离线或内网环境可用 `-worker-jar-base-url` / `ORBITCONSOLE_WORKER_JAR_BASE_URL` 指定目录地址（或包含 `{platform}` / `{version}` / `{version_no_v}` / `{filename}` 占位符的 URL 模板）。本地、缓存与下载源均不可用时，Worker 部署接口返回 `503`。Docker 镜像不再内置四平台 Worker JAR，首次部署某平台时自动按需下载。部署 Worker 时需选择与目标集群一致平台，安装脚本会写入 `ORBIT_WORKER_PLATFORM` 与 `ORBIT_WORKER_CAPABILITIES=kudu,hdfs,hive,hbase`。

## 启动

### Windows 一键启动

```bat
start.bat
```

脚本会：

1. 检查 PowerShell、Go、Node.js 和 npm。
2. 计算源码哈希并与 `bin\.build-stamp` 比较；未变化且产物齐全时跳过构建。
3. 需要构建时安装前端依赖、构建管理端，并生成 Windows 控制端、Windows Agent 和 Linux Agent。
4. 新控制端先写入 `.new.exe`，构建成功后再替换正式文件。
5. 仅停止从同一项目目录启动的旧版 Orbit Console 进程。
6. 启动最新版本。

构建失败时，正在运行的旧服务不会被停止。强制重建可停止控制端后执行 `powershell -ExecutionPolicy Bypass -File scripts\build-all.ps1 -Force`。可选 Worker 不包含在一键启动中。

Windows 目标主机的接入与运维见 [Windows 使用说明](windows.md)。

### Linux 启动

执行：

```bash
chmod +x start.sh
./start.sh
```

`start.sh` 在 Go 与 npm 可用时调用 `scripts/build-all.sh --startup` 做同样的哈希检查，源码变化才重新构建；否则直接用现有二进制启动。它不会重启已在运行的进程，远程接入仍使用 `./start.sh --lan <IP>`。

### 直接运行控制服务

Windows：

```powershell
.\bin\orbit-console-control-windows-amd64.exe `
  -listen :8080 `
  -public-url http://127.0.0.1:8080 `
  -data-dir .\data `
  -agent-bin-dir .\bin `
  -admin-username admin `
  -admin-password 'change-me'
```

Linux：

```bash
./bin/orbit-console-control-linux-amd64 \
  -listen :8080 \
  -public-url https://console.example.com \
  -data-dir /var/lib/orbit-console \
  -agent-bin-dir /opt/orbit-console/bin \
  -admin-username admin \
  -admin-password 'change-me'
```

生产环境不要将示例密码写入脚本或版本库，应使用受限权限的环境文件或密钥管理方式。

### 健康检查

```bash
curl -fsS http://127.0.0.1:8080/api/health
```

正常响应：

```json
{"status":"ok"}
```

## 配置

命令行参数的优先级高于同名环境变量。

| 参数 | 环境变量 | 直接运行默认值 | 说明 |
| --- | --- | --- | --- |
| `-listen` | `ORBITCONSOLE_LISTEN` | `:8080` | HTTP 监听地址；启动脚本默认 `127.0.0.1:8080` |
| `-public-url` | `ORBITCONSOLE_PUBLIC_URL` | `http://localhost:8080` | Agent 和 Worker 访问控制服务的地址；启动脚本默认 `http://127.0.0.1:8080` |
| `-data-dir` | `ORBITCONSOLE_DATA_DIR` | `./data` | SQLite 数据目录 |
| `-agent-bin-dir` | `ORBITCONSOLE_AGENT_BIN_DIR` | `./bin` | Linux Agent 二进制目录 |
| `-worker-jar` | `ORBITCONSOLE_WORKER_JAR` | `<agent-bin-dir>/hadoop-worker.jar` | 兼容 Worker JAR 路径 |
| `-worker-jar-dir` | `ORBITCONSOLE_WORKER_JAR_DIR` | `<worker-jar 所在目录>` | 多平台 Worker JAR 目录（`hadoop-worker-<platform>.jar`） |
| `-worker-jar-base-url` | `ORBITCONSOLE_WORKER_JAR_BASE_URL` | 当前版本的 GitHub Release 地址 | 按需下载 Worker JAR 的目录地址或 URL 模板 |
| `-admin-username` | `ORBITCONSOLE_ADMIN_USERNAME` | `admin` | 初始管理员用户名 |
| `-admin-password` | `ORBITCONSOLE_ADMIN_PASSWORD` | 空 | 初始管理员密码；为空时首次启动生成随机密码 |
| `-version` | 无 | `dev` | 构建版本标识 |

初始管理员只在数据库没有任何用户时创建。后续修改用户名或密码不会重置已有账号。

## 远程 Agent 与网络可达性

`public-url` 必须是**目标 Linux 主机能够访问到的控制服务地址**。Agent 安装脚本、Agent 二进制下载、注册、心跳和结果上报都会使用该地址。

启动脚本默认只监听回环地址，适合本机管理。远程安装时使用 LAN 模式：

Windows：

```bat
start.bat --lan 192.168.1.10
```

Linux：

```bash
./start.sh --lan 192.168.1.10
```

`--lan` 会设置：

```text
ORBITCONSOLE_LISTEN=0.0.0.0:8080
ORBITCONSOLE_PUBLIC_URL=http://192.168.1.10:8080
```

地址必须是控制机的 IP 或域名，不是被管理 Linux 主机的地址。`--lan` 会监听所有 IPv4 接口，生产环境应配合防火墙限制来源，并通过 HTTPS 反向代理暴露服务。

在目标主机验证：

```bash
curl -I http://192.168.1.10:8080/install-agent.sh
```

返回 `200` 后，再在控制台执行 Agent 安装。Windows 防火墙需要允许目标主机访问 TCP 8080。

## systemd 部署

以下示例使用 `/opt/orbit-console` 存放二进制，使用 `/var/lib/orbit-console` 保存数据。

### 1. 创建服务账号和目录

```bash
sudo groupadd --system orbit-console
sudo useradd --system --gid orbit-console \
  --home-dir /var/lib/orbit-console \
  --shell /usr/sbin/nologin orbit-console
sudo install -d -o orbit-console -g orbit-console \
  /var/lib/orbit-console /opt/orbit-console/bin
```

### 2. 安装二进制

```bash
sudo install -m 0755 bin/orbit-console-control-linux-amd64 \
  /opt/orbit-console/orbit-console-control
sudo install -m 0755 bin/orbit-console-agent-linux-amd64 \
  /opt/orbit-console/bin/orbit-console-agent-linux-amd64
sudo install -m 0755 bin/orbit-console-agent-linux-arm64 \
  /opt/orbit-console/bin/orbit-console-agent-linux-arm64
sudo cp configs/orbit-console.service /etc/systemd/system/
```

ARM64 控制机应将控制服务二进制替换为 `orbit-console-control-linux-arm64`。

### 3. 配置环境文件

```bash
sudo install -m 0600 /dev/null /etc/orbit-console.env
sudoedit /etc/orbit-console.env
```

填写：

```bash
ORBITCONSOLE_PUBLIC_URL=https://console.example.com
ORBITCONSOLE_ADMIN_USERNAME=admin
ORBITCONSOLE_ADMIN_PASSWORD=replace-with-a-strong-password
```

`configs/orbit-console.service` 的 `ExecStart` 已显式包含 `-listen`、`-data-dir` 和 `-agent-bin-dir`。如需修改这三项，应直接编辑 service 文件；仅设置同名环境变量不会覆盖命令行参数。

仅修改 `/etc/orbit-console.env` 后，执行 `sudo systemctl restart orbit-console` 即可生效；修改 service 文件时，需要先执行 `sudo systemctl daemon-reload`，再重启服务。

### 4. 启动服务

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now orbit-console
sudo systemctl status orbit-console
```

查看日志：

```bash
journalctl -u orbit-console -n 100 --no-pager
```

## HTTPS 与生产检查

- 使用 HTTPS 反向代理，并将 `public-url` 配置为外部访问地址。
- 限制 8080 端口来源，只允许管理员网络和目标 Agent 网络访问。
- 保护 `/var/lib/orbit-console` 或自定义数据目录；其中包含数据库和加密材料。
- 为初始管理员设置强密码，不要长期保留在命令行历史中。
- 定期备份 SQLite 数据目录，并验证恢复流程。
- 只为 Agent 配置确实需要管理的目录，并定期回收不再使用的 ACL。
