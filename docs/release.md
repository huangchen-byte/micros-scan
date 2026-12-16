# 发版指南（Release Guide）

## 发版流程

本项目使用 `.github/workflows/release.yml` 自动完成 **Windows** 与 **Linux** 双平台四架构（`amd64` / `arm64`）打包并发布至 GitHub Releases：

1. 更新 `viva.toml` 中的 `version`（例如改为 `"0.1.1"`）。
2. 在本地运行 `go test -v ./...` 确认测试全部通过。
3. 提交代码并推送到 `main` 分支。
4. 创建并推送与 `viva.toml` 严格一致的 Git 标签：
   ```bash
   git tag v0.1.1
   git push origin v0.1.1
   ```
5. GitHub Actions 将执行以下流程：
   * `verify-tag`：校验标签名是否等于 `v<viva.toml version>`。
   * `build`：在 4 个矩阵任务上分别编译裁剪版静态 OpenCV + `WeChatQRCode` 桥接库，运行测试后通过 `-tags embed_bridge` 打入单文件安装包。
   * `publish`：汇总全部平台产物，生成 `SHA256SUMS` 并创建正式 GitHub Release。

## 试跑打包（不发布 Release）

在 GitHub 仓库的 **Actions -> Release -> Run workflow** 中，保持 `dry_run: true` 手动触发，即可在不打标签、不发布 Release 的情况下验证四目标编译与打包流程，产物将保留为 Workflow Artifacts（7 天）。

## 产物矩阵

| 平台 | `amd64` | `arm64` |
| :--- | :--- | :--- |
| **Windows** | `.exe`（免安装单文件）, `-setup.exe` | `.exe`（免安装单文件）, `-setup.exe` |
| **Linux** | `.deb`, `.rpm`, `.tar.gz` | `.deb`, `.rpm`, `.tar.gz` |

## 可选代码签名 Secrets

默认未配置签名 Secrets 时会跳过签名并正常产出安装包。如需启用 Windows 签名，可在仓库 **Settings -> Secrets and variables -> Actions** 中配置：

* **Windows 代码签名**：`WINDOWS_CERTIFICATE`、`WINDOWS_CERTIFICATE_PASSWORD`。
