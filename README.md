# Micros Scan

基于 **Go + [Viva](https://vivaui.dev/zh/)** 构建的原生跨平台桌面应用项目骨架，无 WebView 与浏览器内核依赖。

## 目录结构

```text
micros-scan/
├── .github/workflows/
│   ├── ci.yml               # 三平台测试与构建检查（Ubuntu / Windows / macOS）
│   └── release.yml          # 推送 v* 标签后三平台并行打包并发布 GitHub Release
├── cmd/micros-scan/
│   └── main.go              # 桌面应用入口
├── internal/uiapp/
│   ├── app.go               # 声明式 UI 页面与状态模型
│   └── app_test.go          # 无头（Headless）UI 自动化测试
├── tools/
│   └── release.sh           # 跨平台构建与打包脚本（借鉴 t8y2/motty）
├── Makefile
├── go.mod                   # 锁定 Go 1.26 与 viva CLI 工具（go tool viva）
└── viva.toml                # Viva 应用元数据与多平台打包配置
```

## 本地环境要求

* **Go 1.26 及以上版本**（或通过 Scoop / Homebrew 安装 `viva` CLI，首次运行时可自动拉取 Go 工具链）
* **Windows**：无需额外系统开发库；如需本地生成 NSIS 安装包，需安装 NSIS 3.10+
* **Linux**：运行时需系统自带 XCB、Pango、Cairo（有 Vulkan 驱动时自动 GPU 加速，否则回退内置 CPU 光栅器）
* **macOS**：需 Xcode Command Line Tools

## 常用命令

```bash
# 拉齐依赖并生成 go.sum
go mod tidy

# 运行无头 UI 测试（无需打开桌面窗口）
go test -v ./...

# 启动应用
go run ./cmd/micros-scan

# 使用 Viva 热重载开发模式
go tool viva dev .

# 构建本机发行版二进制
go tool viva build

# 打包本机安装包
go tool viva package
```

## 多平台自动发布（GitHub Actions）

本项目包含借鉴 `t8y2/motty` 设计的三平台自动发布流水线（`.github/workflows/release.yml`）：

1. 更新 `viva.toml` 中的 `version`（例如 `0.1.0`）并提交代码。
2. 创建并推送对应版本的 Git 标签：
   ```bash
   git tag v0.1.0
   git push origin v0.1.0
   ```
3. GitHub Actions 将自动分配三台云端构建机并行构建并发布到 GitHub Release：
   * `macos-15`：`darwin-arm64`、`darwin-amd64`（`.dmg`、`.zip`）
   * `ubuntu-24.04`：`linux-amd64`、`linux-arm64`（`.tar.gz`、`.deb`、`.rpm`）
   * `windows-latest`：`windows-amd64`、`windows-arm64`（NSIS `-setup.exe`、`.zip`）
   * 自动生成并上传 `SHA256SUMS` 校验文件。
