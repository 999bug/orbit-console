# 发布流程

面向维护者。发布通过 GitHub Actions 手动触发，产物发布到 GitHub Releases 与 GHCR。

## 前置条件

- 对仓库有 Actions 运行权限。
- `.github/workflows/release.yml` 已合并到默认分支 `main`。
- 版本号使用语义化版本并带 `v` 前缀，例如 `v0.1.0`；已存在的 tag 不能重复发布。
- 仓库允许 Actions 使用 `GITHUB_TOKEN` 写入 Release 与 Packages（工作流已声明 `contents: write` 和 `packages: write`）。

## 发布步骤

1. 确认 `main` 通过测试：

   ```bash
   go test ./...
   ```

2. 打开 GitHub 仓库的 **Actions → Release → Run workflow**。
3. 填写版本号（默认 `v0.1.0`），需要时勾选 prerelease。
4. 等待 `test → build → package / docker → publish` 全部通过。

工作流在触发时的提交上创建 tag，不会移动已有 tag。发布失败后重跑前，先删除同名 tag 或改用新版本号。

## 产物

发布包文件名中的 `<版本>` 不带 `v` 前缀，例如 tag `v0.1.0` 对应 `orbit-console_0.1.0_*.zip`。

| 产物 | 内容 |
| --- | --- |
| `orbit-console_<版本>_windows_amd64.zip` | Windows 控制端、各平台 Agent、四平台 Hadoop Worker JAR、启动脚本与文档 |
| `orbit-console_<版本>_linux_amd64.tar.gz` | Linux amd64 控制端、各平台 Agent、四平台 Hadoop Worker JAR、启动脚本与文档 |
| `orbit-console_<版本>_linux_arm64.tar.gz` | Linux arm64 控制端，其余同上 |
| `hadoop-worker_<版本>_<platform>.jar` | 四平台 Worker JAR（`apache` / `cdh6` / `cdp7` / `fi6.5.1`），供单独升级或部署 |
| `hadoop-worker_<版本>.jar` | apache 构建副本，兼容旧部署 |
| `SHA256SUMS` | 上述文件的 SHA-256 校验和 |
| `ghcr.io/999bug/orbit-console:<版本>` | 多架构容器镜像（linux/amd64、linux/arm64），轻量控制面，Worker JAR 按需从 Release 下载并缓存到 `/data/worker-jars` |
| `ghcr.io/999bug/orbit-console:latest` | 非预发布版本自动更新 |

## 发布后验证

- Release 页面资产齐全，`SHA256SUMS` 可校验：

  ```bash
  sha256sum -c SHA256SUMS
  ```

- Windows：解压后双击 `start.bat`，打开 `http://127.0.0.1:8080`。
- Linux：解压后执行 `chmod +x start.sh && ./start.sh`。
- Docker：

  ```bash
  docker run --rm -p 8080:8080 -v orbit-data:/data \
    -e ORBITCONSOLE_PUBLIC_URL=http://127.0.0.1:8080 \
    ghcr.io/999bug/orbit-console:<版本>
  curl -fsS http://127.0.0.1:8080/api/health
  ```

- 控制服务 `-version` 输出应与发布版本一致。

## 回滚

- 删除错误的 Release 与 tag：

  ```bash
  gh release delete v0.1.0 --cleanup-tag
  ```

- 容器镜像可在仓库的 Packages 页面删除对应版本；已拉取的镜像不受影响。
- 已下载的发布包不受影响，修复后发布新版本。

## 注意

- Windows 二进制未签名，首次运行会出现 SmartScreen 提示。
- 首次推送镜像后，在仓库的 **Packages** 页面把 `orbit-console` 包可见性设为 **Public**，否则匿名 `docker pull ghcr.io/999bug/orbit-console` 会失败。
- 发布包不包含真实配置或凭据，只包含 `configs/orbit-console.env.example`。
- 发布工作流会运行 Go 测试和四平台 Worker（apache / cdh6 / cdp7 / fi6.5.1）单元测试；测试失败时不会创建 Release。
