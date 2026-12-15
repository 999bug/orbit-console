# 项目档案（project-profile）

> 生成方式：detect-profile.sh 探测 + 用户确认（2026-11-30）。仍标「未定」的项见 §9。
> 每个项目只改这一个文件。写 `未定` 表示还没确认——去确认，不要猜。
> 这里的事实优先于通用规范；通用规范不写项目事实。
>
> 安装时已按探测结果填过初稿。还剩「未定」的，跑 `/ai-dev-standards:profile` 补齐。
> **升级不会改这个文件**；需要按新模板重整时，手动跑同一条命令。

## 0. 遇到「未定」怎么办

**【红线】不许猜。** 没填完的 profile 比没有更危险：AI 会拿示例值当事实，一路错下去。

遇到 `未定` 就停下来问，一次问清。只有三种情况可以不等：用户已给出等价信息、该项与当前任务无关、用户说"先按默认走"。

判定标准：**猜错的代价 > 多问一句的成本时，必须问。**

## 1. 基本信息

```yaml
project: orbitConsole
type: oss                         # oss = GitHub 开源 | internal = 公司内部
visibility: public                # public | private
description: 面向 Linux 与 Windows（Win10+）主机的受控文件变更控制台。
```

`type` 决定提交身份、敏感信息尺度、发布链路。下面各节按类型给默认值，不符就显式写出来。

## 2. 技术栈

```yaml
languages:                        # 只填实际用到的，版本写实际值，不写 "8+"
  go: 1.24
  typescript: 5.7
  java: 17                        # workers/hadoop-worker（可选 Kudu Worker）
  python: 3                       # tests/ 下的 Playwright 测试脚本，版本未固定
framework: go net/http（标准库）+ React 18（antd 5）+ Spring Boot（Kudu Worker）
package_manager: go modules       # web 用 npm，workers 用 Maven
build_command: bash scripts/build-all.sh
test_command: go test ./...
dev_command: ./start.sh           # Windows 用 start.bat；开发时 go run ./cmd/control 与 cd web && npm run dev 分别启动
```

## 3. 提交与推送

```yaml
git_user_name: saul
git_user_email: 57277097+999bug@users.noreply.github.com
commit_style: conventional        # company = [NF]/[BF] 前缀+单号 | conventional = feat:/fix:
issue_tracker: GitHub Issues
auto_commit: true                 # 改完自动提交，不必每次问
push_policy: on-request           # on-request（等授权）| never | allowed
```

## 4. 交付与发布

```yaml
deploy_target: none
release_trigger: manual           # manual（Actions 手动）| tag | push-main
version_scheme: 语义化 semver      # v1.0.<run_number> | 语义化 semver | 日期 yyyy.mm.dd
registry: none
pages: no                         # 只有纯静态产物才 yes
```

## 5. 敏感信息

```yaml
secrets_location: 本地 configs/orbit-console.env   # GitHub Repository secrets | 内网 vault | 本地 .env
never_commit:                     # 除通用规则外的项目特有项；没有写「无」
  - data/（SQLite 数据库与运行数据）
  - agent-state.json / pending-results.json（Agent 运行时状态）
  - 含真实密码或令牌的 .env 与 configs/orbit-console.env
internal_endpoints:
  allowed_in_docs: false          # 内网地址能否写进公开文档
```

## 6. 作用域与验证

```yaml
ai_scope:                         # 只写目录路径，不写"前端代码"这种描述
  - cmd
  - internal
  - web
  - workers
log_language: en                  # en（默认）| zh（项目历史全中文时）
verify_build: bash scripts/build-all.sh
verify_test: go test ./...
verify_test_policy: full          # full | compile-only（用 compile-only 要在 §8 写原因）
test_port: 9099                   # 自测端口，避开默认端口
# 有冒烟/版本/UI 检查就补：verify_smoke、verify_version、verify_ui，写命令
```

`verify_*` 为空时按通用规范兜底：构建 + 测试 + 起服务实测。填了就必须跑填的那条。

## 7. 项目自有文档

```yaml
related_docs:                     # 先读这些再动手，优先级高于通用建议
  - findings.md
  - progress.md
  - task_plan.md
  - docs/architecture.md
  - docs/deployment.md
```

## 8. 覆盖与例外

通用规范里不适用或需要偏离的，逐条写「规则 / 偏离 / 理由」。没有写「无」。

```yaml
overrides: []
```

## 9. 已知的雷区

只写会影响判断的那几条：字段名与含义不符、不能碰的模块、必须连真实环境才能跑的测试。

- Windows 环境没有 `make`（Git Bash 与 PowerShell PATH 均无）。`make build` / `make test` 不可用；用 `bash scripts/build-all.sh` 与 `go test ./...`（2026-11-30 已实跑通过）。也可用 `mingw32-make`（已安装，未验证）。
- `configs/orbit-console.env` 未被 `.gitignore` 覆盖（只忽略了 `.env`），提交前确认没有真实密码或令牌。
- Python 只用于 `tests/` 下的 Playwright UI/冒烟脚本；仓库未声明 Python 版本，也没有依赖清单。
- `tests/.tmp-control/` 下的 Playwright UI 测试需要先启动控制服务与 Vite 开发服务器（默认 `127.0.0.1:5173`）；`tests/kudu-*.py` 需要真实 Kudu 集群、运行中的控制服务与 `ORBIT_*` 环境变量。两者都不属于默认验证命令。
- Windows 10+ 目标主机不支持 SSH 一键安装，需在管理员 PowerShell 中用令牌手动安装 Agent。
- Linux Agent 安装与 ACL 依赖 systemd、curl、setfacl（缺少 setfacl 时安装脚本会尝试通过系统包管理器自动安装 acl）；Kudu Worker 为可选组件，需要 JDK 17 与 Maven。
- Kudu Worker 运行在 Java 24+ 时会因 Security Manager 被永久禁用而调用 `Subject.getSubject` 失败；安装脚本只接受 Java 17/21，并跳过 24+。

## 10. 附：从 /init 产物抽取的原文（可选）

项目原先没有 `CLAUDE.md` / `AGENTS.md` 正文；当前两个文件是本次安装生成的指针，无历史内容可归档。
