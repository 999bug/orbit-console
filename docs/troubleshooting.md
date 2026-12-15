# 故障排查

本文收集 Orbit Console 部署、Agent 安装、目录权限和 Worker 的常见问题。

- [快速检查](#快速检查)
- [一键安装提示 curl (7)](#一键安装提示-curl-7)
- [Windows 一键启动构建失败](#windows-一键启动构建失败)
- [Agent 无法下载二进制](#agent-无法下载二进制)
- [Agent 提示 permission denied](#agent-提示-permission-denied)
- [提示 setfacl is required](#提示-setfacl-is-required)
- [允许目录不存在](#允许目录不存在)
- [主机指纹不匹配](#主机指纹不匹配)
- [Agent 离线](#agent-离线)
- [Worker 自动部署失败](#worker-自动部署失败)
- [Kudu Kerberos 认证失败](#kudu-kerberos-认证失败)
- [Worker 重启后离线](#worker-重启后离线)
- [忘记管理员密码](#忘记管理员密码)
- [重复运行启动脚本](#重复运行启动脚本)

## 快速检查

```bash
# 控制服务健康状态
curl -fsS http://127.0.0.1:8080/api/health

# 从目标 Linux 主机检查控制服务可达性
curl -I http://CONTROL_HOST:8080/install-agent.sh

# Agent 服务状态
systemctl status orbit-console-agent
journalctl -u orbit-console-agent -n 100 --no-pager
```

将 `CONTROL_HOST` 替换为目标主机可达的控制机地址。

## 一键安装提示 curl (7)

典型错误：

```text
agent installation failed: curl: (7) Failed to connect to 127.0.0.1:8080
```

原因通常不是 SSH 密码或指纹，而是控制服务使用默认回环地址作为 `public-url`。安装命令实际在 Linux 目标机上执行，因此 `127.0.0.1` 指向目标机自己。

处理：

1. 停止默认模式启动的控制服务。
2. 使用目标主机可达的控制机地址重启。

Windows：

```bat
start.bat --lan 192.168.1.10
```

Linux：

```bash
./start.sh --lan 192.168.1.10
```

不要填写被管理 Linux 主机的 IP。确认启动日志中的 `public-url` 是控制机地址，然后从目标机执行：

```bash
curl -I http://192.168.1.10:8080/install-agent.sh
```

- 返回 `200`：重新执行一键安装。
- 连接超时：检查 Windows/Linux 防火墙、路由和安全组。
- 连接被拒绝：检查控制服务是否监听非回环地址、端口是否被其他进程占用。

## Windows 一键启动构建失败

检查控制台中的 `npm`、`go build` 或 PowerShell 错误，并确认：

- Go 1.24+
- Node.js 22 LTS+
- npm 可用
- 当前目录是项目根目录

`start.bat` 在构建成功后才停止旧服务。构建失败时，正在运行的旧版控制服务会继续运行。若提示控制端可执行文件被占用，先停止运行中的控制端，再用 `powershell -ExecutionPolicy Bypass -File scripts\build-all.ps1 -Force` 强制重建。

## Windows Agent 安装与离线

Windows 10+ Agent 的安装报错、计划任务状态、日志位置与卸载方式见 [Windows 使用说明](windows.md)。

## Agent 无法下载二进制

确认控制服务的 `agent-bin-dir` 中存在目标架构的二进制：

```text
orbit-console-agent-linux-amd64
orbit-console-agent-linux-arm64
```

默认目录为 `./bin`。如果使用自定义目录，检查 `-agent-bin-dir` 或 `ORBITCONSOLE_AGENT_BIN_DIR`。

同时确认注册令牌未过期且未被此前的注册消费。令牌有效期为 24 小时；重新安装时使用一键安装流程会轮换令牌。

## Agent 提示 permission denied

1. 确认允许根目录存在，且服务账号可以进入其父目录。
2. 在控制台“注册 / 安装 → SSH 一键安装”点击“仅修复目录权限”。
3. 检查文件系统是否支持 ACL，以及文件是否位于只读挂载或带有不可变属性。

手动修复脚本时必须同时提供 `--confirm-changes` 和 `--permissions-only`。

## 提示 setfacl is required

安装脚本检测到缺少 `setfacl` 时会自动尝试安装 `acl` 软件包（支持 `apt-get`、`dnf`、`yum`、`microdnf`、`zypper`、`apk`）。

如果自动安装失败，请确认目标机可访问软件源且具备 root / sudo 权限，然后手动安装 `acl` 并重试：

Debian / Ubuntu：

```bash
sudo apt-get install -y acl
```

RHEL / Rocky Linux / AlmaLinux / Fedora：

```bash
sudo dnf install -y acl
```

脚本不会自动安装 `acl` 以外的系统软件包。

## 允许目录不存在

先在目标主机创建目录，再安装 Agent 或修改主机允许根目录。路径边界检查和 ACL 配置都要求目录真实存在。

允许根目录必须是绝对 Linux 路径，不能使用 `/`。

## 主机指纹不匹配

重新执行 SSH 测试，并通过可信渠道核对最新指纹。不要通过跳过确认来绕过指纹变化。

如果主机确实重装了系统或更换了 SSH 密钥，应先确认变化来源，再使用新的指纹继续安装。

## Agent 离线

```bash
systemctl status orbit-console-agent
journalctl -u orbit-console-agent -n 100 --no-pager
```

检查：

- systemd 服务是否 active。
- Agent 状态文件是否存在且可读。
- `public-url` 是否对目标主机可达。
- 控制服务是否仍在运行。
- 网络、DNS、防火墙或反向代理是否阻断 Agent 请求。

普通重启应使用已保存的长期令牌恢复，不需要重新消耗注册令牌。

## Worker 自动部署失败

1. 先查看 Worker 列表或部署弹窗中的部署进度和最后阶段（`install_message`）；如果 Worker 已经显示在线、版本一致且日志出现 `worker ready`，说明服务实际已安装，可重新部署一次清理旧的失败状态。
2. 在控制服务主机运行 `make build-worker`。
3. 确认默认 `bin/hadoop-worker.jar` / `bin/hadoop-worker-<platform>.jar` 或自定义 `worker-jar-dir` 路径存在且非空；若使用按需下载，检查控制服务日志中的下载地址、网络可达性与 `<data-dir>/worker-jars` 缓存权限，内网环境可配置 `ORBITCONSOLE_WORKER_JAR_BASE_URL`。目标主机下载约 200 MB 的 JAR 可能需要数分钟，部署脚本允许最长 20 分钟；跨站点较慢时可先把同版本同平台 JAR 预置到目标机 `/opt/orbit-console/lib/hadoop-worker.jar`，部署时会校验 SHA-256，匹配后跳过下载（见 [Hadoop Worker](worker.md#目标机预置-jar校验后跳过下载)）。
3. 确认目标主机具备 Java 17 或 21、`curl` 和 systemd；Java 24+ 不可用。
4. 确认目标主机可以访问 `public-url`。
5. 确认 SSH 账号具备 root 或 sudo 权限。
6. 查看目标机服务日志：

```bash
systemctl status orbit-console-worker@<ID>
journalctl -u orbit-console-worker@<ID> -n 100 --no-pager
```

将 `<ID>` 替换为控制台显示的 Worker ID。

如果日志提示 `Unit orbit-console-worker@<ID>.service has a bad unit file setting`，检查 `/etc/systemd/system/orbit-console-worker@.service` 的 `WorkingDirectory=` 是否带引号。systemd 不会去掉该指令值的引号，会把路径开头的 `"` 当作路径内容并判定为相对路径，导致服务无法启动。0.1.1 之前的控制服务会生成带引号的单元文件；升级控制服务后重新部署即可。临时手动修复：去掉 `WorkingDirectory` 值两侧的引号，执行 `systemctl daemon-reload`，再重启对应服务。

如果 Worker 已注册，但 Kudu 操作报 `java.lang.UnsupportedOperationException: getSubject is not supported`，说明目标机正在使用 Java 24+。Java 24 起 Security Manager 被永久禁用，Kudu 客户端依赖的 `Subject.getSubject` 不再可用。请在目标机安装 Java 17 或 21 后重新部署 Worker；安装器会跳过 Java 24+。

## Kudu Kerberos 认证失败

现象：Kudu 操作失败，错误码为 `KERBEROS_AUTH_FAILED`，或错误信息包含 `Kerberos login failed`、`Kerberos keytab is not readable`、`Kerberos authentication failed`。

排查：

1. 确认 `kerberos_principal` 在 KDC 中存在，并且该 principal 在 Kudu 侧具备对应库表的访问权限。
2. 在 Worker 主机确认 `orbit-worker` 账号可以读取 keytab。没有 `klist` 时先安装 `krb5-workstation`（RHEL 系）或 `krb5-user`（Debian 系）：

```bash
sudo -u orbit-worker test -r /etc/orbit-console/keytabs/orbit.keytab && echo readable
sudo -u orbit-worker klist -kte /etc/orbit-console/keytabs/orbit.keytab
```

3. 检查 keytab 路径与权限：Worker 的 systemd 单元启用了 `ProtectSystem=strict`、`ProtectHome=true`，不能读取 `/home`、`/root` 下的 keytab；同时确认父目录可被 `orbit-worker` 进入，SELinux 主机检查审计日志或文件上下文。
4. 检查 `krb5.conf`（或配置的 `kerberos_krb5_conf_path`）中的 `default_realm`、`kdc`、realm 映射是否正确，Worker 主机时间与 KDC 偏差过大（通常超过 5 分钟）会导致登录失败。
5. Master 地址使用主机名或 FQDN，并确认 Worker 主机能正向、反向解析到 Kudu 服务端 principal 对应的主机名（通常为 `kudu/<master-host>@REALM`）。使用 IP 地址时容易出现 GSSAPI 协商失败。
6. 查看 Worker 日志定位详细原因：

```bash
systemctl status orbit-console-worker@<ID>
journalctl -u orbit-console-worker@<ID> -n 100 --no-pager
```

临时排查可在 `/etc/orbit-console/worker-<ID>.env` 中追加 `JAVA_TOOL_OPTIONS="-Dsun.security.krb5.debug=true -Dkudu.jaas.debug=true"` 后重启服务；排查完成后移除该配置，重新部署 Worker 也会覆盖环境文件。

## Worker 重启后离线

普通重启应加载：

```text
/var/lib/orbit-console-worker/<Worker ID>/worker-state.json
```

检查对应 systemd 服务、状态文件权限、Java 版本和控制服务连通性。

“重新部署”会轮换注册令牌、清除旧状态并重新注册，不应用于排查普通重启问题。

## 忘记管理员密码

当前没有独立的密码重置页面。

- 如果是首次启动且未设置初始密码，可在控制服务日志中查找 `initial admin password`。Windows 的 `start.bat` 用户查看运行脚本的控制台窗口输出；Linux/systemd 部署使用 `journalctl -u orbit-console -n 100 --no-pager`。
- 如果已经创建用户，后续修改 `ORBITCONSOLE_ADMIN_PASSWORD` 或 `-admin-password` 不会重置账号。

生产环境应在首次部署时设置强密码，并妥善保管。

## 重复运行启动脚本

- `start.bat` 先做源码哈希检查，仅在有变化时重建；构建成功后停止从同一项目目录启动的旧版 Windows 控制服务，不会停止其他目录中的同名程序。
- `start.sh` 在 Go 与 npm 可用时同样做哈希检查并按需构建，否则直接使用现有二进制；它不会重启已在运行的进程。
- 仅修改 `/etc/orbit-console.env` 后，需要执行 `systemctl restart orbit-console`；修改 systemd unit 文件时，需要先执行 `systemctl daemon-reload`，再重启服务。
- `configs/orbit-console.service` 已显式设置 `-listen`、`-data-dir` 和 `-agent-bin-dir`；仅修改同名环境变量不会覆盖这些命令行参数。
