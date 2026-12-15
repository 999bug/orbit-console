# 架构说明

本文介绍 Orbit Console 的组件职责、通信流程、数据存储与安全边界。

- [组件](#组件)
- [Agent 注册与命令流程](#agent-注册与命令流程)
- [变更任务流程](#变更任务流程)
- [Worker 作业流程](#worker-作业流程)
- [API 分组](#api-分组)
- [数据存储](#数据存储)
- [安全边界](#安全边界)
- [已知限制](#已知限制)

## 组件

| 组件 | 技术 | 职责 |
| --- | --- | --- |
| 管理端 | React、TypeScript、Vite、Ant Design | 主机、凭据、文件、任务、审计与 Worker 管理界面 |
| 控制服务 | Go、SQLite | 认证、API、SSH 安装、命令队列、任务与作业调度、审计 |
| Agent（Linux / Windows 10+） | Go | 注册、心跳、文件命令、任务执行、结果上报 |
| Hadoop Worker | Java、Spring Boot | Kudu / HDFS / Hive / HBase 数据源操作（按平台 profile 构建四份 JAR） |
| 安装脚本 | Bash / PowerShell | 在目标机安装 Agent，配置 ACL 与 systemd 或计划任务 |

管理端构建产物嵌入 Go 控制服务，生产环境通常只运行一个控制服务进程。开发环境可单独运行 Vite，并由 Vite 代理 `/api` 和安装脚本。

## Agent 注册与命令流程

1. 管理员创建主机记录，控制服务生成 24 小时有效的一次性注册令牌，数据库中只保存令牌哈希。
2. 管理员通过 SSH 测试连接并核对主机指纹。
3. 确认目标机变更后，控制服务通过 SSH 执行安装脚本。
4. Windows 10+ 目标主机没有 SSH 流程：管理员复制控制台生成的 PowerShell 命令，在目标机管理员终端执行，注册 SYSTEM 计划任务。
4. 安装脚本从 `public-url` 下载 Agent 二进制并配置 systemd 服务。
5. Agent 使用注册令牌调用 `/api/agent/enroll`，注册成功后获得长期 Agent 令牌。
6. Agent 使用长期令牌执行心跳、长轮询命令和结果上报。

Agent 支持的命令类型：

- `file_list`
- `file_read`
- `file_write`
- `file_mkdir`
- `file_rename`
- `file_delete`
- `file_download`
- `file_upload`
- `run_task`

未定义的类型会被拒绝，包括任意 Shell 命令。

## 变更任务流程

1. 管理员创建任务，指定执行方式（一次性或 Cron）、时区、根目录、步骤和资源限额。
2. 控制服务校验任务根目录是否位于主机允许根目录内；一次性任务在主机在线时立即下发执行。
3. Agent 通过心跳同步周期任务，并在本地按 Cron 调度。
4. Agent 执行文件步骤（含递归批量造数 `generate_tree`），可先运行 dry-run。
5. Agent 上报运行状态、文件统计、步骤日志和错误。
6. 控制服务保存执行记录，供管理端查询和审计。

任务步骤只包含预定义文件操作，不包含系统命令。

## Worker 作业流程

1. 控制服务保存 Worker 记录、Kudu 集群配置和作业。
2. Worker 使用注册令牌完成首次注册，随后使用长期令牌心跳。
3. Worker 长轮询作业队列，控制服务按 operation 前缀与集群/Worker 平台匹配校验后通过租约机制分配任务。
4. Worker 的 `JobRouter` 按前缀分派给 Kudu / HDFS / Hive / HBase Handler 执行并提交结果。
5. 控制服务更新作业状态、资源锁与测试调度运行记录；Hive 密码在作业派发时解密下发，库中只保存密文。

## API 分组

主要路由定义在 `internal/control/server.go`。

| 分组 | 用途 |
| --- | --- |
| `/api/auth`、`/api/dashboard` | 登录、当前用户与仪表盘 |
| `/api/hosts`、`/api/ssh-credentials` | 主机、SSH 凭据、安装与权限修复 |
| `/api/hosts/{id}/files` | 文件浏览、编辑、上传与下载 |
| `/api/tasks`、`/api/runs`、`/api/audit` | 任务、执行记录与审计 |
| `/api/agent/*` | Agent 注册、心跳、命令、结果与二进制下载 |
| `/api/workers`、`/api/clusters`、`/api/jobs` | Worker、集群与作业管理（集群类型 kudu / hdfs / hive / hbase） |
| `/api/test-schedules` | 通用测试调度（旧 `/api/kudu/test-schedules` 保持兼容） |
| `/api/worker/*` | Worker 注册、心跳、作业与按平台 JAR 下载 |
| `/install-agent.sh`、`/install-worker.sh` | 目标机安装脚本 |

API 仍处于 0.x 阶段，路径和数据结构可能调整。

## 数据存储

控制服务使用内嵌 SQLite，主要保存：

- 用户与认证信息
- 主机、允许根目录和注册状态
- SSH 凭据密文
- 文件命令与上传下载 artifact 元数据
- 变更任务与执行记录
- 审计日志
- Worker（含 platform 字段）、集群配置（Kudu / HDFS / Hive / HBase）与作业
- 通用测试调度与运行记录（`test_schedules` / `test_schedule_runs`，旧 Kudu 调度表启动时幂等迁移）

Agent 和 Worker 在目标机本地保存状态文件和待上报结果。普通重启后可使用已保存的长期令牌恢复通信。

当前架构以内嵌 SQLite 和单一控制服务进程为主，不包含多副本高可用机制。

## 安全边界

### 文件访问

Agent 使用 PathGuard 检查路径，并通过符号链接解析防止越界。任务根目录也必须位于主机允许根目录内。

ACL 为 `orbit-console` 服务账号授予允许目录的读写权限，但 ACL 不是操作系统沙箱。只应配置确实需要由 Agent 管理的目录，并及时回收不再使用的 ACL。

### 凭据与令牌

- SSH 凭据使用 AES-GCM 加密，密钥派生自控制服务 JWT secret。
- 注册令牌和长期 Agent/Worker 令牌在数据库中保存哈希。
- 一次性注册令牌有效期为 24 小时，注册成功后标记为已使用。
- 数据目录包含数据库和加密相关材料，必须限制访问并妥善备份。

### SSH 与目标机确认

SSH 安装、权限修复和 Worker 部署需要核对主机指纹，并明确确认目标机变更。控制服务仍会通过 SSH 执行预定义 Bash 脚本；“Agent 不支持任意 Shell”不等于整个系统完全不使用 Shell。

### 审计

审计日志记录登录、主机、凭据、安装、权限修复和 Worker 等管理操作，但不代表所有文件读取内容都会进入审计。需要更细粒度追踪时，应结合操作系统审计、文件系统日志或外部日志系统。

## 已知限制

- 不提供任意 Shell 命令通道。
- ACL 依赖目标文件系统支持 POSIX ACL。
- 删除允许根目录不会自动撤销已授予的 ACL。
- 删除 SSH 凭据不会停止已注册 Agent。
- 删除控制平面 Worker 记录不会自动停止远程 systemd 服务。
- 当前没有前端自动化测试脚本和 GitHub Actions CI，提交前需要在本地运行 Go、前端和 Worker 相关验证。
