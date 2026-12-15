# Orbit Console

![Go](https://img.shields.io/badge/Go-1.24+-00ADD8?logo=go&logoColor=white)
![React](https://img.shields.io/badge/React-18-61DAFB?logo=react&logoColor=black)
![Platform](https://img.shields.io/badge/Platform-Windows%20%7C%20Linux-lightgrey)
![License](https://img.shields.io/badge/License-MIT-green.svg)

> 面向 Linux 与 Windows（Win10+）主机的受控文件变更控制台。

Orbit Console 使用 Go 控制服务、Agent（Linux / Windows 10+）、React 管理端和 SQLite，集中管理主机、允许根目录、文件操作、变更任务、执行记录与审计日志。Agent 只执行白名单文件命令和预定义任务，不提供任意 Shell 命令通道。

当前项目处于 0.x 阶段，API 与数据结构仍可能调整。

## 为什么叫 Orbit

- **中心与卫星**：控制服务是引力中心，Agent 像卫星一样沿轨道运行，通过心跳向中心汇报状态。
- **受控轨迹**：Agent 只执行白名单文件命令和预定义任务，不提供任意 Shell，行为可预测、有边界。
- **可扩展轨道**：接入的主机越多，轨道越大，但始终由同一个控制台掌控。

## 功能特性

- 主机注册、心跳状态与仪表盘统计
- SSH 凭据加密保存、主机指纹核对与 Agent 一键安装
- 允许根目录边界校验、目录 ACL 自动配置与修复
- 文件浏览、编辑、上传、下载、重命名和删除
- Cron 变更任务与一次性任务、批量造数、dry-run、文件与字节限额
- 执行记录、步骤日志与管理操作审计
- 统一数据源工作台：Kudu、HDFS 文件、Hive 库表、HBase 表的 CRUD 与只读查询
- 可选 Hadoop Worker 部署：按 `apache` / `cdh6` / `cdp7` / `fi6.5.1` 构建多平台 JAR，Worker 平台与集群平台自动匹配
- 集群管理支持 Kudu / HDFS / Hive / HBase，支持 Kerberos keytab 认证与 XML 配置/表单混合配置
- 通用测试调度：对 Kudu / HDFS / Hive / HBase 定时执行造数与变更动作，用于验证全量、增量与定时备份
- Kudu 维护任务、表比对与测试操作

## 架构

```mermaid
flowchart LR
    U["管理员浏览器"] -->|"管理 API"| C["Go 控制服务"]
    C --> D[("SQLite")]
    C -->|"SSH 安装 / ACL"| A["Linux / Windows Agent"]
    A -->|"注册 / 心跳 / 命令 / 结果"| C
    C -->|"可选 JAR 分发"| W["Kudu Worker"]
    W -->|"注册 / 心跳 / 作业"| C
```

详细的组件职责、通信流程与安全边界见 [架构说明](docs/architecture.md)。

## 快速开始

### 下载发布包（推荐）

从 [Releases](https://github.com/999bug/orbit-console/releases) 下载对应系统的包，解压后直接启动，无需安装 Go、Node.js 或 Maven：

| 平台 | 发布包 |
| --- | --- |
| Windows 10+ | `orbit-console_<版本>_windows_amd64.zip` |
| Linux amd64 | `orbit-console_<版本>_linux_amd64.tar.gz` |
| Linux arm64 | `orbit-console_<版本>_linux_arm64.tar.gz` |

Windows 双击 `start.bat`；Linux 执行：

```bash
chmod +x start.sh
./start.sh
```

发布包已包含控制服务、各平台 Agent 和可选的 Kudu Worker JAR。远程主机接入时使用 `start.bat --lan <控制机IP>` 或 `./start.sh --lan <控制机IP>`。

Windows 二进制未签名，首次运行如出现 SmartScreen 提示，选择“更多信息 → 仍要运行”。

### Docker

数据目录必须挂载到容器外。默认使用宿主机目录 `/opt/orbit-console/data`，便于备份和迁移：

```bash
sudo mkdir -p /opt/orbit-console/data
sudo chown -R 10001:10001 /opt/orbit-console/data

docker run -d --name orbit-console --restart unless-stopped \
  -p 8080:8080 \
  -v /opt/orbit-console/data:/data \
  -e ORBITCONSOLE_PUBLIC_URL=http://<控制机IP>:8080 \
  -e ORBITCONSOLE_ADMIN_PASSWORD='change-me' \
  ghcr.io/999bug/orbit-console:latest
```

镜像以 UID/GID `10001` 运行，宿主机目录必须对该用户可写。`/data` 保存 SQLite 数据库与加密材料，删除容器或更新镜像不会丢失数据。生产环境请把 `latest` 换成固定版本标签（例如 `v0.1.2`）；SELinux 主机需要给挂载加 `:Z`；Windows/macOS 的 Docker Desktop 请把宿主机路径换成实际目录。升级时保留 `/opt/orbit-console/data`，按 [Docker 更新镜像](docs/deployment.md#更新镜像) 替换版本标签；标准单容器部署也可以使用 [一键更新脚本](docs/deployment.md#一键更新脚本)。

镜像支持 linux/amd64 与 linux/arm64。`ORBITCONSOLE_PUBLIC_URL` 必须是目标主机能访问到的控制服务地址；未设置 `ORBITCONSOLE_ADMIN_PASSWORD` 时，首次启动的随机密码见 `docker logs orbit-console`。

### 环境要求

使用发布包或 Docker 时，控制机只需要对应操作系统和可用端口。

从源码构建：

- Go 1.24+
- Node.js 22 LTS+ 与 npm

可选 Kudu Worker 构建需要 JDK 17+ 与 Maven；运行 Worker 的目标机需要 Java 17 或 21（Java 24+ 不可用）。Agent 目标主机为 Linux（systemd、`curl`，安装或修复 ACL 必须具备 `setfacl`）或 Windows 10 及以上。

完整部署要求见 [部署文档](docs/deployment.md#环境要求)。

### 源码构建（Windows）

```bat
git clone https://github.com/999bug/orbit-console.git
cd orbit-console
start.bat
```

`start.bat` 会先对源码做哈希检查：未变化且产物齐全时跳过构建，变化时才安装前端依赖、构建管理端、Windows 控制服务和 Linux / Windows Agent。构建成功后再停止并替换从同一项目目录启动的旧版控制服务；构建失败时不会停止正在运行的旧版本。需要强制重建时先停止控制端，再执行 `powershell -ExecutionPolicy Bypass -File scripts\build-all.ps1 -Force`。

停止控制端使用 `start.bat --stop`（等价于 `stop.bat`），会结束本目录 `bin\` 下启动的控制端进程，包括构建替换失败时以 `.new.exe` 运行的进程。Ctrl+C 可优雅停止；等待超过 10 秒时再按一次 Ctrl+C 会立即退出。

远程 Linux 主机安装 Agent 时，必须使用目标主机可达的控制机地址：

```bat
start.bat --lan 192.168.1.10
```

将 `192.168.1.10` 替换为 **Windows 控制机**的 IP 或域名，并确保防火墙允许目标主机访问 8080 端口。不要填写 Linux 目标机自己的 IP。

Windows 10 及以上目标主机不支持 SSH 一键安装：在主机详情的“注册 / 安装 → 令牌与手动安装”中切换到 Windows，复制命令并在目标机的管理员 PowerShell 中执行即可。脚本会注册 `OrbitConsoleAgent` 计划任务并以 SYSTEM 身份开机运行。启动、安装、升级、卸载与排查步骤见 [Windows 使用说明](docs/windows.md)。

### 源码构建（Linux）

```bash
git clone https://github.com/999bug/orbit-console.git
cd orbit-console
make build
chmod +x start.sh
./start.sh
```

`start.sh` 在 Go 与 npm 可用时会调用 `scripts/build-all.sh --startup` 做同样的哈希检查，源码变化才重新构建，否则直接使用现有二进制；它不会重启已在运行的进程。

### 首次登录

打开 `http://127.0.0.1:8080`，默认用户名为 `admin`。

- 如果启动时设置了 `ORBITCONSOLE_ADMIN_PASSWORD` 或 `-admin-password`，使用该密码登录。
- 如果没有设置，首次启动会生成随机管理员密码；Windows 下查看运行 `start.bat` 的控制台窗口输出，Linux/systemd 部署则查看控制服务日志。
- 初始管理员只在数据库没有任何用户时创建，后续修改启动参数不会重置已有账号。

生产环境请通过 [部署文档](docs/deployment.md) 配置 HTTPS、强密码和 systemd 服务。

## 使用流程

1. 登录控制台，保存 SSH 凭据。
2. 添加主机并配置允许根目录。
3. 测试 SSH 连接，核对并确认主机指纹。
4. 阅读目标机变更清单并明确同意后安装 Agent。
5. 在主机详情中管理文件、创建变更任务并查看执行记录。
6. 如需 Kudu 能力，构建并部署可选 Worker。

Agent 安装、ACL 修复和文件任务的完整说明见 [Agent 使用文档](docs/agent.md)。

## 文档导航

| 文档 | 内容 |
| --- | --- |
| [部署](docs/deployment.md) | 构建、启动、配置、LAN 模式、systemd 与 HTTPS |
| [Agent 使用](docs/agent.md) | 主机注册、安装、ACL、文件操作与变更任务 |
| [数据源与 CRUD](docs/data-sources.md) | HDFS / Hive / HBase / Kudu 配置字段、操作矩阵、范围限制与定时测试调度 |
| [平台兼容](docs/hive-platforms.md) | CDH6 / CDP7 / FusionInsight 6.5.1 / Apache 的平台差异与验收步骤 |
| [Windows 使用](docs/windows.md) | 控制端启动、增量构建、Windows Agent 安装与计划任务运维 |
| [Kudu Worker](docs/worker.md) | Worker 构建、部署、注册与服务排查 |
| [架构说明](docs/architecture.md) | 组件职责、协议流程、数据存储与安全模型 |
| [故障排查](docs/troubleshooting.md) | 安装、权限、离线、Worker 等常见问题 |
| [发布流程](docs/release.md) | 版本号、手动触发发布、产物与镜像验证 |

## 开发

```bash
# Go 测试
make test
go vet ./...

# 前端类型检查与构建
cd web
npm install
npm run build

# 可选 Worker 测试
make test-worker
```

本地开发时分别启动控制服务和 Vite 开发服务器：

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

## 安全说明

- 只允许 Agent 访问已配置的允许根目录，并解析符号链接以防止路径越界。
- ACL 用于授予服务账号文件访问权限，但它不是操作系统沙箱；只应添加确实需要管理的目录。
- SSH 安装与权限修复需要核对主机指纹并明确确认目标机变更。
- 生产环境应使用 HTTPS，并妥善保护控制服务数据目录、SSH 凭据和注册令牌。
- 不要在公开 Issue 或 Pull Request 中提交真实凭据、令牌、数据库或主机敏感信息。

更多限制与信任边界见 [架构说明](docs/architecture.md#安全边界)。

## 参与贡献

欢迎通过 Issue 和 Pull Request 反馈问题或提交改进。提交前请运行相关测试，并尽量保持变更聚焦。当前仓库尚未配置 CI，贡献者需要在本地完成验证。

## 许可证

[Orbit Console](LICENSE) 使用 [MIT License](LICENSE)。
