# Kudu Worker

Orbit Console 提供可选的 Java Worker，用于执行 Kudu 集群与表操作。当前 Worker 仅实现 `kudu` 能力；协议中保留的其他 capability 不代表已有对应实现。

- [构建 Worker](#构建-worker)
- [部署 Worker](#部署-worker)
- [目标机变更](#目标机变更)
- [注册与令牌](#注册与令牌)
- [支持的操作](#支持的操作)
- [服务排查](#服务排查)
- [删除与重新部署](#删除与重新部署)

## 构建 Worker

在控制服务所在主机执行：

```bash
make build-worker
```

生成的 JAR 默认复制到：

```text
bin/hadoop-worker.jar
```

控制服务默认从 `<agent-bin-dir>/hadoop-worker.jar` 读取。如果 JAR 位于其他位置，使用 `-worker-jar` 或 `ORBITCONSOLE_WORKER_JAR` 指定。

JAR 不存在、不是普通文件或为空时，Worker 部署接口返回 `503`，不会通过 SSH 下发不完整安装任务。

## 部署 Worker

目标主机需要预装：

- Java 17+
- `curl`
- systemd
- 可访问控制服务的 `public-url`

SSH 账号需要具备 root 或 sudo 权限。项目不会自动安装 Java 或其他系统软件包。

安装脚本会从 `JAVA_HOME`、SSH 环境的 `PATH`、`/usr/lib/jvm`、`/usr/java`、`/opt` 和 `/usr/local/openjdk-*` 中查找可执行的 Java，选择检测到的最高 JDK 17+ 版本写入 Worker 的 systemd 服务。该过程只检测版本，不会修改系统默认 Java 或 `update-alternatives` 配置。

1. 以管理员进入“Kudu Worker”。
2. 点击“添加并部署 Worker”。
3. 填写 Worker 名称、SSH 地址、端口和认证方式，或选择已保存凭据。
4. 确认安装目录，默认 `/opt/orbit-console`。
5. 点击“测试连接并获取指纹”，通过可信渠道核对 SHA256 指纹。
6. 勾选指纹确认，阅读目标机变更清单并勾选同意。
7. 点击“确认指纹并添加部署”。
8. 等待控制服务分发 JAR、启动 systemd 服务，并确认 Worker 完成注册与心跳。

未同时确认指纹和目标机变更时，前端不会启用部署按钮，后端也会拒绝请求。

## 目标机变更

自动部署会：

- 创建独立的 `orbit-worker` 系统账号。
- 安装 JAR 到 `<安装根目录>/lib/hadoop-worker.jar`，默认 `/opt/orbit-console/lib/hadoop-worker.jar`。
- 创建 `/etc/orbit-console/worker-<Worker ID>.env`，权限为 `0600`。
- 创建状态目录 `/var/lib/orbit-console-worker/<Worker ID>/`，Worker 会在其中写入 `worker-state.json`。
- 创建 `orbit-console-worker@.service` 模板。
- 启动并启用 `orbit-console-worker@<Worker ID>.service`。
- 以 `orbit-worker` 用户运行 Worker，不直接使用 root。

服务通过 `ReadWritePaths` 明确允许写入对应 Worker 状态目录，并通过 `PrivateTmp=true` 提供独立临时目录；同时启用 `NoNewPrivileges`、`ProtectSystem=strict`、`ProtectHome=true` 等限制。这些设置用于减少文件系统权限，但不是完整沙箱。

## 注册与令牌

创建 Worker 记录时会生成注册令牌，24 小时后过期。部署接口在确认指纹和目标机变更后轮换令牌，并通过 SSH 安装脚本配置服务。

令牌流程：

1. 安装脚本使用注册令牌下载 JAR；下载本身不消费令牌。
2. Worker 首次启动时使用注册令牌调用 `/api/worker/enroll`。
3. 注册成功后，一次性注册令牌被标记为已使用。
4. 控制服务返回长期 Worker 令牌，Worker 将其持久化到状态文件。
5. 后续心跳和作业请求使用长期 Worker 令牌。

普通重启会加载已保存的 Worker 令牌，不再次消耗注册令牌。

## 支持的操作

当前 Kudu Worker 支持：

- 集群连通性测试与状态查询
- 表列表、表描述与表查询
- 创建、删除和重命名表
- 添加和删除列
- 行数据变更

## 服务排查

将 `<ID>` 替换为控制台显示的 Worker ID：

```bash
systemctl status orbit-console-worker@<ID>
journalctl -u orbit-console-worker@<ID> -n 100 --no-pager
```

检查：

- 控制服务是否能读取有效 JAR。
- 目标主机 Java 版本是否至少为 17。
- 目标主机能否访问 `public-url`。
- SSH 指纹与目标机变更确认是否完成。
- 注册令牌是否过期或已经使用。
- `/etc/orbit-console/worker-<ID>.env` 和状态文件权限是否正确。

## 删除与重新部署

- “重新部署”会轮换注册令牌、清除旧状态并重新注册。
- 删除控制平面中的 Worker 记录不会自动停止远程主机上的 systemd 服务。
- 需要彻底移除 Worker 时，还应停止并删除对应远程服务、环境文件和状态目录。
