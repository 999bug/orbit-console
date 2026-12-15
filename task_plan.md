# MVP 实施计划

## 目标
在空目录中实现 Agent 模式的文件变更任务管理 MVP：Go 控制服务、Linux Agent、React 管理端、SQLite、主机注册与心跳、Cron 本地调度、文件变更步骤、执行日志和审计。项目不实现备份、压缩、上传或恢复。

## 阶段
- [x] 1. 初始化项目结构、依赖和基础配置
- [x] 2. 实现控制服务：数据库、认证、主机、任务、命令、运行记录、审计
- [x] 3. 实现 Agent：注册、心跳、任务同步、本地 Cron、文件变更执行、结果上报
- [x] 4. 实现 React 管理端：登录、仪表盘、主机、文件任务、执行记录、审计
- [x] 5. 联调、单元测试、构建 Windows/Linux 控制服务和 Linux Agent
- [x] 6. 验证安全边界和核心使用流程，整理启动说明
- [x] 7. 主机保护目录编辑、SSH 凭据管理、凭据一键添加与概览统计修正
- [x] 8. Kudu 集群 Kerberos 认证、HDFS/Hive/HBase CRUD 与定时测试调度、多平台 Worker 与前端多数据源布局重构（真实集群验收待提供环境）

## 关键决策
- 控制服务与 Agent 使用 Go；管理端使用 React + TypeScript + Vite。
- 控制服务使用 SQLite，单二进制嵌入前端静态资源。
- Agent 主动通过 HTTPS 长轮询连接控制服务。
- Cron 配置由控制服务同步，Agent 本地到点执行。
- 文件操作采用预定义步骤，不开放任意 Shell 命令。
- 备份能力明确排除，仅生成文件变化供外部服务监视。
- SSH 凭据密码和 sudo 密码使用 AES-GCM 加密保存，接口只返回元数据。
- 一键添加先验证 SSH，再创建主机；安装 Agent 仍要求人工核对并确认主机指纹。
- 仪表盘主机状态复用主机列表的 scanHost 逻辑，今日运行按服务端本地日历日统计。

## 错误记录
| 错误 | 尝试 | 解决方案 |
|---|---|---|
| 空项目执行 go mod tidy 清理依赖 | 1 | 重新锁定 JWT、Cron、bcrypt/SSH、SQLite 兼容版本 |
| 自定义数据库接口返回类型不协变 | 1 | 控制服务直接使用 *sql.DB |
| 编译检查发现缺失导入与 WriteHeader 误用 | 1 | 补齐 net/http、shared、io 导入并修正响应写入 |
| 每次心跳重建 Cron 导致定时任务推迟 | 1 | 复用配置未变化任务，仅重建变化任务 |
| 命令租约回收后旧结果可能覆盖新结果 | 1 | 增加逐次派发令牌，条件更新结果并拒绝过期令牌 |
| WSL 临时目录和状态文件消失导致首次注册失败 | 1 | 重建测试目录、轮换注册令牌并重新注册 |
| 根目录撤销脚本误用不存在的 `/files/list` 路由 | 1 | 改用真实 `GET /api/hosts/{id}/files` 后确认旧根目录返回 409 |
| 宿主机预设 GOARCH=386 导致 Windows 产物架构错误 | 1 | 构建脚本显式指定 GOOS/GOARCH 并设置 CGO_ENABLED=0 |
| Git Bash 下 npm --prefix install 错误读取根目录 package.json | 1 | 构建脚本进入 web 目录执行 npm install/build |
| SQLite julianday 无法解析控制服务写入的 RFC3339 时间戳 | 1 | 今日统计改用固定宽度 UTC RFC3339 边界进行词法比较 |
| SSH 指纹使用带填充 Base64，与 ssh-keygen 标准格式不一致 | 1 | 改用 RawStdEncoding，并通过模拟 SSH 服务回归验证 |
| 一键添加表单缺少 Space 导入导致 TypeScript 构建失败 | 1 | 补齐导入并重新执行前端生产构建 |
