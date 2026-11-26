# Orbit Console

Orbit Console 是一个面向受控文件变更的管理控制台。它由 Go 控制服务、Linux Agent、React 管理端和 SQLite 组成，用于集中管理主机、保护目录、文件操作、变更任务、执行记录与审计日志。

项目不向 Agent 下发任意 Shell 命令。Agent 仅能访问主机上已配置的允许根目录，SSH 安装和权限修复都需要先确认主机指纹。

## 功能概览

- 主机注册、心跳状态与仪表盘统计
- SSH 凭据加密保存、一键添加主机
- SSH 指纹确认后安装 Agent
- 保护目录编辑与路径边界校验
- 目录浏览、文件编辑、上传、下载、重命名和删除
- Cron 变更任务、 dry-run、文件与字节限额
- 执行记录、步骤日志与审计
- 安装时自动配置目录 ACL，以及已有主机一键权限修复
- Kudu 集群配置和 Hadoop Worker 扩展模块

## 项目结构

```text
cmd/control/                控制服务入口
cmd/agent/                  Agent 入口
internal/control/           控制服务、SSH、数据库、API 与安装脚本
internal/agent/             Agent、路径保护与文件操作
internal/shared/            控制端与 Agent 共享协议
web/                        React + TypeScript + Vite 管理端
start.bat                   Windows 一键启动
start.sh                    Linux 一键启动
configs/orbit-console.service
scripts/build-all.sh        Linux/macOS 构建脚本
scripts/build-all.ps1       Windows 构建脚本
workers/hadoop-worker/      可选 Hadoop Worker
```

## 环境要求

- Go 1.24 或更高版本
- Node.js 22 LTS 或更高版本、npm
- 构建目标为 Linux 的 Agent 时，需要支持 Bash、systemd 和 `curl`；通过控制端 SSH 安装或修复权限时，目标主机也必须提供 `curl`
- 自动配置目录权限时，目标 Linux 主机需要 `setfacl`，通常由 `acl` 软件包提供
- 生产环境建议通过 HTTPS 反向代理暴露控制服务

## 本地开发

### 1. 启动控制服务

首次启动时，如果不传 `-admin-password`，服务会生成随机管理员密码并写入启动日志。

```bash
go run ./cmd/control \
  -listen :8080 \
  -public-url http://127.0.0.1:8080 \
  -data-dir ./data \
  -agent-bin-dir ./bin \
  -admin-username admin \
  -admin-password 'change-me'
```

打开 `http://127.0.0.1:8080/api/health` 可以检查服务状态。

### 2. 启动前端开发服务器

另开一个终端：

```bash
cd web
npm install
npm run dev
```

访问 `http://127.0.0.1:5173`。Vite 会把 `/api` 和 `/install-agent.sh` 代理到 `http://localhost:8080`。

### 3. 登录

默认用户名是 `admin`。密码使用启动参数 `ORBITCONSOLE_ADMIN_PASSWORD`、`-admin-password` 或首次启动生成的随机密码。

初始管理员只在数据库没有任何用户时创建；后续修改启动参数不会重置已有账号。

## 构建

### Linux / macOS / Git Bash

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

### Windows PowerShell

```powershell
powershell -ExecutionPolicy Bypass -File scripts/build-all.ps1
```

只构建当前平台的控制服务或 Agent：

```bash
make build-control
make build-agent
```

## 一键启动

启动脚本不会自动构建程序；请先完成上面的构建步骤。

Windows 双击 `start.bat`，或在命令提示符执行：

```bat
start.bat
```

Linux 赋予执行权限后运行：

```bash
chmod +x start.sh
./start.sh
```

脚本默认监听 `127.0.0.1:8080`，数据目录为 `./data`，Agent 二进制目录为 `./bin`。可通过 `ORBITCONSOLE_LISTEN`、`ORBITCONSOLE_PUBLIC_URL`、`ORBITCONSOLE_DATA_DIR`、`ORBITCONSOLE_AGENT_BIN_DIR`、`ORBITCONSOLE_ADMIN_USERNAME` 和 `ORBITCONSOLE_ADMIN_PASSWORD` 覆盖默认值。未设置初始管理员密码时，首次启动生成的密码会打印在日志中。

## 运行控制服务

### Windows

```powershell
.\bin\orbit-console-control-windows-amd64.exe `
  -listen :8080 `
  -public-url http://127.0.0.1:8080 `
  -data-dir .\data `
  -agent-bin-dir .\bin `
  -admin-username admin `
  -admin-password 'change-me'
```

### Linux

```bash
./bin/orbit-console-control-linux-amd64 \
  -listen :8080 \
  -public-url https://console.example.com \
  -data-dir /var/lib/orbit-console \
  -agent-bin-dir /opt/orbit-console/bin \
  -admin-username admin \
  -admin-password 'change-me'
```

`-public-url` 必须是目标 Agent 能够访问的地址。Agent 安装脚本和 Linux Agent 二进制都从该地址下载。使用 HTTPS 时，登录 Cookie 也会标记为 `Secure`。

常用环境变量：

```text
ORBITCONSOLE_LISTEN
ORBITCONSOLE_DATA_DIR
ORBITCONSOLE_PUBLIC_URL
ORBITCONSOLE_ADMIN_USERNAME
ORBITCONSOLE_ADMIN_PASSWORD
ORBITCONSOLE_AGENT_BIN_DIR
```

### systemd 部署示例

1. 创建服务账号和目录：

```bash
sudo groupadd --system orbit-console
sudo useradd --system --gid orbit-console \
  --home-dir /var/lib/orbit-console \
  --shell /usr/sbin/nologin orbit-console
sudo install -d -o orbit-console -g orbit-console \
  /var/lib/orbit-console /opt/orbit-console/bin
```

2. 部署控制服务和 Agent 二进制：

```bash
sudo install -m 0755 bin/orbit-console-control-linux-amd64 \
  /opt/orbit-console/orbit-console-control
sudo install -m 0755 bin/orbit-console-agent-linux-amd64 \
  /opt/orbit-console/bin/orbit-console-agent-linux-amd64
sudo install -m 0755 bin/orbit-console-agent-linux-arm64 \
  /opt/orbit-console/bin/orbit-console-agent-linux-arm64
sudo cp configs/orbit-console.service /etc/systemd/system/
```

按实际部署修改 service 文件中的路径、监听地址和 `agent-bin-dir`。

3. 创建权限为 `0600` 的环境文件，并按实际部署填写公网地址和初始管理员密码：

```bash
sudo install -m 0600 /dev/null /etc/orbit-console.env
sudoedit /etc/orbit-console.env
```

```bash
ORBITCONSOLE_PUBLIC_URL=https://console.example.com
ORBITCONSOLE_ADMIN_USERNAME=admin
ORBITCONSOLE_ADMIN_PASSWORD=replace-with-a-strong-password
```

4. 启动服务：

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now orbit-console
sudo systemctl status orbit-console
```

## 使用流程

### 1. 保存 SSH 凭据

以管理员登录，进入“主机管理 → SSH 凭据”，添加 SSH 用户名、密码、端口和可选的 sudo 密码。

凭据密码使用 AES-GCM 加密后保存，列表和审计接口不会返回明文。使用私钥登录时，也可以在安装抽屉中手动粘贴私钥。

### 2. 添加主机

可以选择：

- “一键添加主机”：选择已保存凭据，填写 SSH 地址和保护目录，系统先测试 SSH，再创建主机。
- “手动添加”：只创建主机记录，稍后再注册 Agent。

保护目录必须是目标主机上已存在的绝对 Linux 路径，不能使用 `/`。Agent 会解析符号链接，并把解析后的目录作为实际访问边界。

### 3. 安装 Agent

进入主机的“注册 / 安装”：

1. 填写 SSH 连接信息，或选择已保存凭据。
2. 点击“测试连接并获取指纹”。
3. 通过可信渠道核对主机指纹。
4. 勾选指纹确认。
5. 点击“确认指纹并一键安装”。

安装脚本会创建独立的 `orbit-console` 系统用户，并以该用户运行 Agent，不会把 Agent 改为 root。

也可以切换到“令牌与手动安装”，复制生成的命令到目标主机执行。手动命令同样包含当前保护目录参数。

### 4. 自动配置目录权限

安装脚本对每个允许根目录执行等价于以下操作的 ACL 配置：

```bash
setfacl -R -P -m u:orbit-console:rwX /path/to/allowed-root
find -P /path/to/allowed-root -type d \
  -exec setfacl -m d:u:orbit-console:rwx {} +
```

效果是：

- `orbit-console` 可以读取、修改现有目录和文件。
- 目录获得执行权限；`rwX` 只会给目录或原本可执行的文件添加执行位。
- 默认 ACL 只影响之后新建的目录和文件；已存在的条目由前面的递归 ACL 命令处理。
- 只处理主机已配置的保护目录，不修改文件系统根目录。
- 不跟随目录树中的符号链接。
- 安装完成后会以服务账号实际检查目录是否可读、可写、可进入。

如果目标主机没有 `setfacl`，安装会失败并提示安装 `acl` 软件包。项目不会自动安装系统软件包。

```bash
# Debian / Ubuntu
sudo apt-get install -y acl

# RHEL / Rocky / AlmaLinux / Fedora
sudo dnf install -y acl
```

### 5. 修复已有主机的目录权限

已经安装 Agent 的主机如果出现 `permission denied`：

1. 进入“主机管理 → 注册 / 安装”。
2. 在“SSH 测试与安装”页重新测试连接并确认指纹。
3. 点击“修复目录权限”。

修复操作只更新当前保护目录的 ACL，不会重装 Agent、不会重启服务。修复接口本身不会轮换注册令牌；只有进入“令牌与手动安装”页或手动刷新令牌时，才会生成新的手动安装令牌。

也可以先在目标主机下载并检查脚本，再手动执行。生产环境应通过可信渠道核验脚本内容：

```bash
curl -fsSL https://console.example.com/install-agent.sh \
  -o /tmp/orbit-console-install-agent.sh
less /tmp/orbit-console-install-agent.sh
sudo bash /tmp/orbit-console-install-agent.sh \
  --permissions-only \
  --allowed-root /home/cvbak
rm -f /tmp/orbit-console-install-agent.sh
```

多个目录重复添加 `--allowed-root`。如果 Agent 使用自定义服务账号，再添加 `--service-user USER`。

### 6. 文件与任务

- 在主机详情的“文件”页浏览和编辑保护目录内的文件。
- 在“变更任务”页配置 Cron、根目录、文件步骤、dry-run、超时、文件数和字节限额。
- 在“执行记录”页查看运行统计、步骤日志和错误。
- 在“审计”页查看登录、主机、凭据、安装和权限修复等操作。

## 测试

```bash
go test ./...
go vet ./...
cd web && npm run build
```

可选 Hadoop Worker：

```bash
make test-worker
make build-worker
```

## 常见问题

### Agent 报 `permission denied`

使用页面上的“修复目录权限”，或手动执行 `--permissions-only` 命令。如果仍失败，检查保护目录的父目录是否允许 `orbit-console` 进入，并确认文件系统支持 ACL。

### 提示 `setfacl is required`

在目标主机安装 `acl` 软件包后重试安装或权限修复。

### 允许目录不存在

先在目标主机创建目录，再安装 Agent 或更新主机保护目录。路径边界检查和 ACL 配置都要求目录真实存在。

### Agent 无法下载二进制

确认控制服务的 `-agent-bin-dir` 中存在对应架构的 Linux Agent：

```text
orbit-console-agent-linux-amd64
orbit-console-agent-linux-arm64
```

### 主机指纹不匹配

重新执行 SSH 测试，并通过可信渠道核对最新指纹。不要跳过指纹确认。

### Agent 离线

检查目标主机服务：

```bash
systemctl status orbit-console-agent
journalctl -u orbit-console-agent -n 100 --no-pager
```

同时确认 `-public-url` 对目标主机可达，且控制服务正在提供 `/api/agent/download/{token}`。

### 忘记管理员密码

项目目前没有独立的密码重置页面。如果是首次启动且未设置初始密码，可在控制服务日志中查找 `initial admin password`。生产环境应在首次部署时通过环境变量或启动参数设置强密码。

## 安全说明

- 生产环境使用 HTTPS，并妥善保管控制服务数据目录。
- SSH 凭据、注册令牌和主机指纹只通过受保护的管理流程使用。
- ACL 会在配置范围内授予服务账号写权限，只应添加确实需要由 Agent 管理的主机目录。
- 移除保护目录或不再需要 Agent 写权限时，应同步回收对应 ACL；项目不会自动撤销已经授予的权限。
- 删除 SSH 凭据不会停止已经注册的 Agent；需要撤销 Agent 时，应删除对应主机或使 Agent 失去控制服务访问能力。
