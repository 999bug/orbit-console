# Windows 使用说明

适用于 Windows 10 及以上版本。本文覆盖控制端启动、Windows 目标主机接入、文件管理、Agent 计划任务运维与常见问题。

- [启动控制端](#1-启动控制端)
- [添加 Windows 目标主机](#2-添加-windows-目标主机)
- [安装 Agent](#3-安装-agent)
- [文件管理](#4-文件管理)
- [计划任务运维](#5-计划任务运维)
- [常见问题](#6-常见问题)
- [限制](#7-限制)

## 1. 启动控制端

环境要求：Windows 10+。

- 使用 [Releases](https://github.com/999bug/orbit-console/releases) 发布包：无需安装 Go、Node.js 或 npm，解压后直接运行 `start.bat`。
- 从源码运行：需要 Go 1.24+、Node.js 22 LTS+、npm。

```bat
start.bat
```

首次启动会在控制台输出随机管理员密码，打开 `http://127.0.0.1:8080` 登录。

需要让其他机器安装 Agent 时，用控制机可达地址启动并放行 8080 端口：

```bat
start.bat --lan 192.168.1.10
```

`start.bat` 会计算前端与 Go 源码的 SHA256，写入 `bin\.build-stamp`：

- 源码未变化且产物齐全时直接跳过编译，通常 1 秒内完成。
- 源码变化时重新构建管理端、Windows 控制端和 Linux / Windows Agent，再用 `.new.exe` 替换正式文件并重启服务。
- 构建失败时不会停止正在运行的旧服务。
- 缺少 Go/Node.js 或 `scripts\build-all.ps1` 时，直接使用 `bin\` 中的预编译二进制；两者都不存在时提示安装工具链或下载发布包。

需要忽略哈希强制重建（先停止运行中的控制端，否则 exe 被占用无法覆盖）：

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\build-all.ps1 -Force
```

停止控制端：

```bat
start.bat --stop
```

等价于运行 `stop.bat`。它会结束本目录 `bin\` 下启动的所有控制端进程（包括构建替换失败时以 `.new.exe` 运行的进程）。没有运行中的实例时返回成功并给出提示。不要直接关闭控制台窗口：窗口关闭不会执行优雅退出。也可以在原控制台按一次 Ctrl+C 优雅停止；若页面仍有连接导致等待，再按一次 Ctrl+C 会立即强制退出。

控制端数据默认保存在 `data\`，删除前请先备份。

## 2. 添加 Windows 目标主机

1. 以管理员登录控制台，进入“主机管理”。
2. 点击“添加主机”，填写名称与允许根目录。
3. 允许根目录必须是目标机已存在的绝对路径，例如 `D:\data`；不能填写盘符根目录 `D:\`。
4. 保存后进入主机的“注册 / 安装”。

若列表中的主机配置了 Windows 根目录，安装页会自动切到 Windows 命令，不显示 SSH 安装入口。

## 3. 安装 Agent

1. 主机详情页点击“注册 / 安装”。
2. 打开“令牌与手动安装 → Windows 10+ / 管理员 PowerShell”。
3. 阅读目标机变更说明并勾选同意，复制命令。
4. 在目标机上以管理员身份打开 PowerShell，粘贴执行。

安装脚本会：

- 校验 Windows 10+ 版本和管理员权限，校验允许目录存在。
- 从控制服务下载 `orbit-console-agent-windows-amd64.exe` 到 `%ProgramData%\orbit-console-agent\bin`。
- 写入 `start-agent.cmd` 启动脚本。
- 结束并重建计划任务 `OrbitConsoleAgent`，以 SYSTEM 身份开机启动。
- 将日志写入 `%ProgramData%\orbit-console-agent\agent.log`。

安装命令包含一次性注册令牌，请勿转发。通常 1～2 分钟后主机信息页显示 `online` 与 `os=windows`。

## 4. 文件管理

主机在线后，在“文件”页可执行目录浏览、文本编辑、上传、下载、新建目录、重命名和删除。路径按 Windows 反斜杠展示（如 `D:\data\logs`），所有操作都限制在允许根目录内。

## 5. 计划任务运维

```powershell
# 查看状态
schtasks /Query /TN OrbitConsoleAgent /V /FO LIST
# 手动启动 / 停止
schtasks /Run /TN OrbitConsoleAgent
schtasks /End /TN OrbitConsoleAgent
# 查看最近日志
Get-Content "$env:ProgramData\orbit-console-agent\agent.log" -Tail 50
```

升级 Agent：在控制台重新生成并执行安装命令即可，脚本会结束并删除旧任务后重建，二进制原地覆盖。

卸载 Agent：

```powershell
schtasks /End /TN OrbitConsoleAgent
schtasks /Delete /TN OrbitConsoleAgent /F
Remove-Item -Recurse -Force "$env:ProgramData\orbit-console-agent"
```

## 6. 常见问题

| 现象 | 处理 |
| --- | --- |
| 提示 `run this installer from an elevated PowerShell` | 用“以管理员身份运行”打开 PowerShell 后重试 |
| 提示 `Windows 10 or later is required` | 目标机系统版本低于 Windows 10，不支持 |
| 提示 `allowed root is not an existing directory` | 先在目标机创建该目录，或修正主机配置 |
| 提示 `using a drive root is not allowed` | 不允许把 `D:\` 整个盘符作为根目录 |
| 主机一直离线 | 检查计划任务状态与 `agent.log`；确认 8080 防火墙放行；确认安装命令中的控制服务地址是目标机可达地址 |
| 命令里仍是 `127.0.0.1` | 用 `start.bat --lan <控制机IP>` 重启控制端，再重新生成安装命令 |
| 控制端地址填错 | 在安装页“控制服务地址”修改后重新复制命令 |
| 强制重建时报文件被占用 | 先 `schtasks` 或任务管理器停止控制端后再执行 `-Force` 构建 |

## 7. 限制

- Windows 主机没有 SSH 一键安装与“修复目录权限”，这两项仅适用于 Linux。
- Agent 以 SYSTEM 运行，不额外修改目录 ACL，只依靠允许根目录与路径解析做边界控制；请尽量最小化根目录。
- 计划任务只在开机时启动，未配置崩溃自动重启。
- 仅提供 Windows amd64 二进制，不支持 Windows arm64。
- Agent 只执行白名单文件命令和预定义任务，不提供任意 Shell 通道。
