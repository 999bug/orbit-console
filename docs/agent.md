# Agent 使用

本文介绍如何注册 Linux / Windows（Win10+）主机、安装 Agent、配置目录权限，以及使用文件操作和变更任务。

- [前置条件](#前置条件)
- [添加主机](#添加主机)
- [一键安装 Agent](#一键安装-agent)
- [目标机变更范围](#目标机变更范围)
- [目录 ACL](#目录-acl)
- [手动安装](#手动安装)
- [Windows 目标主机（Win10+）](#windows-目标主机win10)
- [文件操作](#文件操作)
- [变更任务](#变更任务)
- [服务运维](#服务运维)
- [安全边界](#安全边界)

## 前置条件

目标 Linux 主机需要：

- 可用的 SSH 账号，并具备 root 或 sudo 权限
- systemd
- `curl`
- 已存在的允许根目录
- 目录 ACL 工具 `setfacl`（安装脚本检测到缺失时会尝试自动安装 `acl` 软件包）

自动安装支持 `apt-get`、`dnf`、`yum`、`microdnf`、`zypper` 和 `apk`。如果目标机无法访问软件源或自动安装失败，可先手动安装：

Debian / Ubuntu：

```bash
sudo apt-get install -y acl
```

RHEL / Rocky Linux / AlmaLinux / Fedora：

```bash
sudo dnf install -y acl
```

控制服务必须已通过 LAN 模式或反向代理暴露给目标主机，详见 [部署文档](deployment.md#远程-agent-与网络可达性)。

## 添加主机

1. 以管理员登录控制台。
2. 进入“主机管理 → SSH 凭据”，保存 SSH 用户名、密码和可选的 sudo 密码。
3. 选择“一键添加主机”或“手动添加”。
4. 填写主机名称、SSH 地址和允许根目录。
5. 提交后进入主机的“注册 / 安装”。

允许根目录必须是目标主机上已存在的绝对路径：Linux 使用 `/srv/data` 形式且不能是 `/`，Windows（Win10+）使用 `D:\data` 形式且不能是盘符根目录 `D:\`。Agent 会解析符号链接，并把解析后的目录作为实际访问边界。

创建主机记录时，后端会生成初始注册令牌；手动安装命令和安装操作仍需经过目标机变更确认。

## 一键安装 Agent

1. 填写 SSH 连接信息，或选择已保存凭据。
2. 点击“测试连接并安装 Agent”。一次操作完成 SSH 测试、显示主机指纹并执行安装；测试成功后无需额外确认点击。
3. 在“主机管理 → 一键添加主机”中勾选“同时部署 Worker”时，Agent 安装完成后会自动在后台部署 Worker。

页面按钮点击即表示确认使用测试返回的主机指纹并同意目标机变更；后端仍会拒绝缺少指纹或变更确认的 API 请求。安装过程使用 SSH 执行预定义安装脚本，不会向 Agent 下发任意 Shell 命令。

SSH 安装页面默认安装根目录为 `/opt/orbit-console`；手动安装脚本 `install_agent.sh` 的默认值为 `/usr/local`。最终 Agent 二进制位于 `<安装根目录>/bin/orbit-console-agent`。

## 目标机变更范围

安装脚本会：

- 创建 `orbit-console` 系统用户和用户组。
- 创建 `/var/lib/orbit-console-agent` 数据目录。
- 目标机缺少 `setfacl` 时，尝试通过系统包管理器自动安装 `acl` 软件包。
- 对允许根目录递归配置访问 ACL，并为目录配置默认 ACL。
- 安装 Agent 二进制。
- 写入并启用 `orbit-console-agent.service` systemd 服务。
- 以 `orbit-console` 服务账号运行 Agent，而不是 root。

安装过程不会：

- 跟随目录树中的符号链接。
- 修改 SSH 或防火墙配置。
- 自动安装 `acl` 以外的系统软件包。
- 通过项目 ACL 授予允许根目录之外的 Agent 文件访问权限。

## 目录 ACL

安装或修复权限前必须明确确认目标机变更。确认后，脚本对每个允许根目录执行等价于以下操作的 ACL 配置：

```bash
setfacl -R -P -m u:orbit-console:rwX -- /path/to/allowed-root
find -P /path/to/allowed-root -type d \
  -exec setfacl -m d:u:orbit-console:rwx -- {} +
```

效果：

- `orbit-console` 可以读取和修改现有目录及文件。
- 目录获得执行权限；`rwX` 只会给目录或原本可执行的文件添加执行位。
- 默认 ACL 影响之后新建的目录和文件。
- 只处理已配置的允许根目录，不修改文件系统根目录。
- 不跟随目录树中的符号链接。

安装完成后，脚本会以服务账号实际检查允许根目录是否可读、可写、可进入。

如果个别文件因不可变属性、只读挂载或文件系统不支持 ACL 而失败，脚本会打印警告并继续；根目录不可访问时安装才会失败。此时应处理对应文件或挂载属性，或缩小允许根目录。

### 修复已有主机权限

1. 进入“主机管理 → 注册 / 安装 → SSH 一键安装”。
2. 点击“仅修复目录权限”；首次执行会自动测试 SSH 并获取当前主机指纹。

修复操作只更新当前允许根目录的 ACL，不会重装 Agent，也不会重启服务。修复接口本身不会轮换注册令牌。

## 手动安装

在控制台切换到“手动安装”，点击“生成安装命令与令牌”即可获取安装命令和注册令牌。

也可以下载并检查脚本后手动执行：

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

多个允许根目录需要重复添加 `--allowed-root`。自定义服务账号时添加 `--service-user USER`。安装脚本要求显式传入 `--confirm-changes`，否则不会修改目标机。

只修复 ACL，不安装或重装 Agent：

```bash
sudo bash /tmp/orbit-console-install-agent.sh \
  --confirm-changes \
  --permissions-only \
  --allowed-root /srv/orbit-data
```

## Windows 目标主机（Win10+）

Windows 目标主机不使用 SSH、systemd 和 ACL：

1. 添加主机时允许根目录填写已存在的绝对路径，例如 `D:\data`。
2. 在主机详情的“注册 / 安装 → 手动安装”中点击“生成安装命令与令牌”，切换到“Windows 10+ / 管理员 PowerShell”并复制命令。
3. 在目标机上以管理员身份打开 PowerShell，执行该命令。

安装脚本 `install_agent.ps1` 会：

- 校验 Windows 10+ 版本和管理员权限。
- 从控制服务下载 `orbit-console-agent-windows-amd64.exe` 到 `%ProgramData%\orbit-console-agent\bin`。
- 写入 `start-agent.cmd`，注册 `OrbitConsoleAgent` 计划任务，以 SYSTEM 身份开机启动。
- 将 Agent 日志写入 `%ProgramData%\orbit-console-agent\agent.log`。

限制与运维：

- Agent 以 SYSTEM 运行，本身拥有本机完整文件权限，因此安装时不修改目录 ACL；只应把确实需要管理的目录加入允许根目录。
- 控制台的 SSH 一键安装与“修复目录权限”仅适用于 Linux；Windows 主机只显示手动安装入口。
- 文件页会自动使用 Windows 反斜杠路径（如 `D:\data\logs`）展示和导航。
- 手动启动或排查：`schtasks /Run /TN OrbitConsoleAgent`、`Get-Content "$env:ProgramData\orbit-console-agent\agent.log" -Tail 50`。

完整的 Windows 启动、增量构建、升级、卸载与故障排查见 [Windows 使用说明](windows.md)。

## 文件操作

Agent 在线后，可在主机详情的“文件”页执行：

- 目录浏览
- 文本查看与编辑
- 上传与下载
- 创建目录
- 重命名
- 删除

所有路径都必须位于主机已配置的允许根目录内。控制端会通过 Agent 执行白名单文件命令，Agent 会再次进行路径边界检查。

## 变更任务

在“变更任务”页可以配置：

- 执行方式：一次性（保存后立即执行）或周期性（Cron 表达式与时区）
- 任务根目录
- 一个或多个文件步骤
- dry-run
- 超时时间
- 最大文件数和最大字节数
- 遇到错误是否停止

创建页提供三种方式：

- **批量造数**：填写测试数据目录、递归层级、每层目录数、每个目录文件数、目录/文件名模板（`{level}`、`{index}` 占位符）和文件大小（固定或随机范围），实时预览目录数、文件数与占用大小。
- **常用操作**：新建目录、新建/覆盖文件、追加内容。
- **高级设置**：直接编辑步骤 JSON 与全部限额、策略。

支持的步骤类型：

| 步骤 | 说明 |
| --- | --- |
| `generate_tree` | 按层级递归创建目录，并在每个目录内生成指定数量和大小范围的随机文件 |
| `create_file` | 创建文件，可生成随机内容 |
| `append_file` | 追加内容 |
| `overwrite_file` | 覆盖内容 |
| `create_dir` | 创建目录 |
| `rename_file` | 重命名文件或目录 |
| `delete_files` | 按模式删除文件 |

`generate_tree` 示例：在 `test-data` 下创建 2 层、每层 10 个子目录，每个目录 5 个 1KB–10KB 的随机文件：

```json
{
  "type": "generate_tree",
  "path": "test-data",
  "levels": 2,
  "dirs_per_level": 10,
  "files_per_dir": 5,
  "dir_name": "dir-L{level}-{index}",
  "file_name": "file-{index}.bin",
  "min_size": "1KB",
  "max_size": "10KB"
}
```

执行前会先按文件总数和最大可能体积校验 `max_files` / `max_bytes`，超限时不会写入任何文件；预演模式只统计不落盘。一次性任务要求目标主机在线，创建后会立即下发执行一次。

路径支持 `{{timestamp}}`、`{{random}}` 和 `{{hostname}}` 模板。任务根目录必须是允许根目录本身或其子目录。

在“执行记录”页查看运行状态、文件统计、步骤日志和错误；在“审计”页查看主机、凭据、安装和权限修复等管理操作。

## 服务运维

```bash
systemctl status orbit-console-agent
journalctl -u orbit-console-agent -n 100 --no-pager
systemctl restart orbit-console-agent
```

Agent 状态默认保存在：

```text
/var/lib/orbit-console-agent/state.json
```

普通重启会使用已保存的注册信息恢复心跳，不会再次消耗一次性注册令牌。

## 安全边界

- Agent 只支持白名单文件命令和 `run_task`，不支持任意 Shell。
- 路径保护会解析符号链接，防止通过链接或 `..` 越出允许根目录。
- ACL 是文件访问授权机制，不是操作系统沙箱；服务账号仍具备操作系统用户权限。
- 删除允许根目录前应同步回收对应 ACL，项目不会自动撤销已授予的权限。
- 删除 SSH 凭据不会停止已经注册的 Agent；需要撤销 Agent 时，应删除对应主机或使其无法访问控制服务。
