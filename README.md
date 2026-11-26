# Orbit Console

Orbit Console 是一个面向受控文件变更的管理控制台。它由 Go 控制服务、Linux Agent、React 管理端和 SQLite 组成，用于集中管理主机、保护目录、文件操作、变更任务、执行记录与审计日志。

项目不向 Agent 下发任意 Shell 命令。Agent 仅能访问主机上已配置的允许根目录。SSH 安装和权限修复需要先确认主机指纹，并在阅读目标机变更清单后明确同意；手动安装令牌也必须经过变更确认才会生成。

## 功能概览

- 主机注册、心跳状态与仪表盘统计
- SSH 凭据加密保存、一键添加主机
- SSH 指纹与目标机变更确认后安装 Agent
- 保护目录编辑与路径边界校验
- 目录浏览、文件编辑、上传、下载、重命名和删除
- Cron 变更任务、dry-run、文件与字节限额
- 执行记录、步骤日志与审计
- 确认后配置目录 ACL、已有主机一键修复，以及局部 ACL 失败警告
- Kudu 集群配置和 Hadoop Worker 扩展模块

## 项目结构

```text
cmd/control/                控制服务入口
cmd/agent/                  Agent 入口
internal/control/           控制服务、SSH、数据库、API 与安装脚本
internal/agent/             Agent、路径保护与文件操作
internal/shared/            控制端与 Agent 共享协议
web/                        React + TypeScript + Vite 管理端
start.bat                   Windows 一键启动（自动构建并重启）
start.sh                    Linux 启动（需预先构建）
configs/orbit-console.service
scripts/build-all.sh        Linux/macOS 构建脚本
scripts/build-all.ps1       Windows 完整构建与启动构建脚本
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

`start.bat` 会调用同一脚本的 `-Startup` 模式：只构建前端、Windows 控制服务和 Linux Agent（amd64/arm64），不生成 Windows Agent 或 Linux 控制端。控制端先写入 `bin/orbit-console-control-windows-amd64.new.exe`，构建成功后才替换正在使用的旧文件。

只构建当前平台的控制服务或 Agent：

```bash
make build-control
make build-agent
```

## 一键启动

### Windows

双击 `start.bat` 即可，不需要先手动构建。脚本会依次：

1. 检查 Windows PowerShell、Go、Node.js 和 npm。
2. 在 `web/` 执行 `npm install` 和 `npm run build`。
3. 编译 Windows 控制服务及 Linux Agent（amd64/arm64）。
4. 将新控制端写入临时文件，构建成功后再替换正式文件。
5. 仅停止从同一目录启动的旧版 Orbit Console 进程，然后启动最新版本。

首次构建需要 Go 1.24+、Node.js 22 LTS+ 和 npm；后续构建会复用本地依赖与 Go 缓存。构建失败时不会停止正在运行的旧服务。可选 Hadoop Worker 不纳入一键启动，需要时仍执行 `make build-worker`。

也可以在命令提示符执行：

```bat
start.bat
```

### Linux

`start.sh` 只负责启动，需要先构建对应架构的控制服务：

```bash
make build
chmod +x start.sh
./start.sh
```

### 默认配置

启动脚本默认监听 `127.0.0.1:8080`，数据目录为 `./data`，Agent 二进制目录为 `./bin`。可通过 `ORBITCONSOLE_LISTEN`、`ORBITCONSOLE_PUBLIC_URL`、`ORBITCONSOLE_DATA_DIR`、`ORBITCONSOLE_AGENT_BIN_DIR`、`ORBITCONSOLE_ADMIN_USERNAME` 和 `ORBITCONSOLE_ADMIN_PASSWORD` 覆盖默认值。未设置初始管理员密码时，首次启动生成的密码会打印在日志中。

远程 Linux 主机安装 Agent 时，目标主机必须能从 `ORBITCONSOLE_PUBLIC_URL` 下载安装脚本和 Agent 二进制。默认的 `http://127.0.0.1:8080` 只对控制台本机有效，不能用于远程主机。若使用默认一键启动后出现 `curl (7) Failed to connect to 127.0.0.1:8080`，停止控制服务并使用显式 LAN 模式重启，例如（将示例 IP 换成目标主机可达的控制台地址）：

Windows CMD：

```bat
start.bat --lan 192.168.1.10
```

Linux：

```bash
./start.sh --lan 192.168.1.10
```

`--lan` 会将监听地址设为 `0.0.0.0:8080`，并将 `ORBITCONSOLE_PUBLIC_URL` 设为 `http://<控制台地址>:8080`。确保防火墙允许目标主机访问控制服务的 8080 端口，并在目标主机执行 `curl -I http://192.168.1.10:8080/install-agent.sh` 验证连通性。生产环境建议使用 HTTPS 反向代理。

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
5. 阅读目标机配置变更清单，勾选同意。
6. 点击“确认指纹并一键安装”。

未勾选同意时，前端不会启用安装按钮，后端也会拒绝请求。安装脚本会创建独立的 `orbit-console` 系统用户，并以该用户运行 Agent，不会把 Agent 改为 root。

目标机变更范围：

- 创建 `orbit-console` 系统用户和用户组，以及 `/var/lib/orbit-console-agent` 数据目录。
- 对当前允许根目录递归添加 `u:orbit-console:rwX` ACL，并为目录添加默认 ACL。
- 安装 Agent 二进制，默认路径为 `/usr/local/bin/orbit-console-agent`；通过 SSH 安装时可在页面调整安装根目录。
- 写入并启用 `orbit-console-agent.service` systemd 服务。
- 不跟随目录树中的符号链接，不修改 SSH 或防火墙配置，也不自动安装系统软件包。

也可以切换到“令牌与手动安装”。该模式同样需要先阅读并勾选目标机变更同意，才会生成注册令牌和安装命令；手动命令包含 `--confirm-changes` 和当前保护目录参数。

### 4. 自动配置目录权限

安装或修复权限前必须明确确认目标机变更。确认后，安装脚本对每个允许根目录执行等价于以下操作的 ACL 配置：

```bash
setfacl -R -P -m u:orbit-console:rwX -- /path/to/allowed-root
find -P /path/to/allowed-root -type d \
  -exec setfacl -m d:u:orbit-console:rwx -- {} +
```

效果是：

- `orbit-console` 可以读取、修改现有目录和文件。
- 目录获得执行权限；`rwX` 只会给目录或原本可执行的文件添加执行位。
- 默认 ACL 只影响之后新建的目录和文件；已存在的条目由前面的递归 ACL 命令处理。
- 只处理主机已配置的保护目录，不修改文件系统根目录。
- 不跟随目录树中的符号链接。
- 安装完成后会以服务账号实际检查目录是否可读、可写、可进入。

如果目标主机没有 `setfacl`，安装会失败并提示安装 `acl` 软件包。项目不会自动安装系统软件包。

如果个别文件因不可变属性、只读挂载或文件系统不支持 ACL 而返回“不允许的操作”，脚本会打印警告并继续执行；最终仍会验证 `orbit-console` 能否访问允许根目录，根目录不可访问时安装才会失败。确实需要访问这些文件时，应处理对应文件或挂载属性，或缩小允许根目录。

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
3. 阅读目录 ACL 变更清单并勾选同意。
4. 点击“修复目录权限”。

未勾选同意时，修复按钮不会启用，后端也会拒绝请求。修复操作只更新当前保护目录的 ACL，不会重装 Agent、不会重启服务。修复接口本身不会轮换注册令牌；只有在“令牌与手动安装”页勾选同意后，才会生成新的手动安装令牌。

也可以先在目标主机下载并检查脚本，再手动执行。生产环境应通过可信渠道核验脚本内容：

```bash
curl -fsSL https://console.example.com/install-agent.sh \
  -o /tmp/orbit-console-install-agent.sh
less /tmp/orbit-console-install-agent.sh
sudo bash /tmp/orbit-console-install-agent.sh \
  --confirm-changes \
  --permissions-only \
  --allowed-root /home/cvbak
rm -f /tmp/orbit-console-install-agent.sh
```

多个目录重复添加 `--allowed-root`。如果 Agent 使用自定义服务账号，再添加 `--service-user USER`。安装脚本要求显式传入 `--confirm-changes`，否则不会修改目标机。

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

使用页面上的“修复目录权限”前，先重新确认指纹并阅读、同意 ACL 变更；手动执行 `--permissions-only` 时也必须带 `--confirm-changes`。如果仍失败，检查保护目录的父目录是否允许 `orbit-console` 进入，并确认文件系统支持 ACL。

### 提示 `setfacl is required`

在目标主机安装 `acl` 软件包后重试安装或权限修复。

### 允许目录不存在

先在目标主机创建目录，再安装 Agent 或更新主机保护目录。路径边界检查和 ACL 配置都要求目录真实存在。

### Windows 一键启动构建失败

检查控制台输出中的 `npm` 或 `go build` 错误，并确认已安装 Go 1.24+、Node.js 22 LTS+ 和 npm。修复后重新双击 `start.bat`；自动构建失败时，旧版控制服务会继续运行。

### 重复运行 `start.bat` 会怎样

脚本会重新构建并重启从当前项目目录启动的旧版控制服务，不会停止其他目录中的同名程序。若只是启动 Linux 控制服务，`start.sh` 不会自动构建或重启已有进程。

### Agent 无法下载二进制

确认控制服务的 `-agent-bin-dir` 中存在对应架构的 Linux Agent：

```text
orbit-console-agent-linux-amd64
orbit-console-agent-linux-arm64
```

### 主机指纹不匹配

重新执行 SSH 测试，并通过可信渠道核对最新指纹。不要跳过指纹确认。

### 一键安装提示 `curl (7) Failed to connect to 127.0.0.1:8080`

这不是 SSH 密码或指纹问题，而是目标主机把 `127.0.0.1` 当成了自己的回环地址。按“一键启动”中的说明设置目标主机可达的 `ORBITCONSOLE_PUBLIC_URL`，同时让控制服务监听非回环地址，重启控制服务后重试。如果目标主机与控制台不在同一局域网，请使用目标主机可达的域名或 IP，或通过 HTTPS 反向代理暴露控制服务。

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
- 安装、权限修复和手动安装令牌生成必须经过明确变更确认；后端会拒绝未确认请求，SSH 安装和权限修复的确认操作会写入审计日志。
- SSH 凭据、注册令牌和主机指纹只通过受保护的管理流程使用。
- ACL 会在配置范围内授予服务账号写权限，只应添加确实需要由 Agent 管理的主机目录。
- 移除保护目录或不再需要 Agent 写权限时，应同步回收对应 ACL；项目不会自动撤销已经授予的权限。
- 删除 SSH 凭据不会停止已经注册的 Agent；需要撤销 Agent 时，应删除对应主机或使 Agent 失去控制服务访问能力。
