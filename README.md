<p align="center">
  <img src="assets/banner.jpg" alt="Micros Scan Banner" width="100%" />
</p>

# Micros Scan

基于 **Go 1.26 + [Viva](https://vivaui.dev/zh/)** 构建的原生桌面与无头双模扫描识别应用，由原 Spring Boot `scan-config` 重制而来。支持目录落盘监听（含写入稳定检测、存量扫描开关与扩展名过滤）、静态链接的 OpenCV `WeChatQRCode` 二维码识别（内嵌加密模型内存解密，零模型落盘）与 `gozxing` 一维条码兜底、远程 Base64 JSON 上传重试（支持自定义 `remote_save_path`）、结果备份归档与失败一键重试、深色模式与开机自启/系统托盘常驻、以及可选兼容的本地 HTTP 调试服务。

## 目录结构

```text
micros-scan/
├── .github/workflows/
│   ├── ci.yml                     # Windows / Linux 测试、go vet 与构建检查
│   └── release.yml                # Windows / Linux (amd64 / arm64) 静态引擎编译、混淆打包与发布
├── assets/
│   ├── assets.go                  # go:embed 应用图标资源
│   ├── banner.jpg                 # README 项目头图
│   └── icon.png                   # 窗口与系统托盘图标
├── cmd/micros-scan/
│   └── main.go                    # 桌面托盘常驻 + --headless / --config / --autostart 入口
├── docs/
│   ├── development.md             # 本地开发指南
│   ├── release.md                 # 多平台发版指南
│   └── ui-style-guide.md          # Viva 桌面端界面规范
├── internal/
│   ├── autostart/                 # 基于 Viva 原生 API 的开机自动启动管理（兼容 Windows 8.3 短路径）
│   ├── config/                    # TOML 配置文件加载、校验、相对路径解析与原子保存
│   ├── logging/                   # slog 滚动文件日志（info/error 分离）与 UI 内存缓冲（含 trace_id）
│   ├── pathutil/                  # 跨平台路径规范化与临时目录检测（兼容 Windows 8.3 短路径）
│   ├── recognizer/                # QR -> Barcode 流水线、图像解码及裁剪坐标映射
│   │   ├── qrengine/              # CGO 静态链接 qr_engine + 内嵌加密 models.bin 内存解密（无 tag 时安全降级）
│   │   └── barcode/               # 纯 Go gozxing 一维条码解码
│   ├── uploader/                  # JSON Base64 HTTP 上传、连通性探测与指数退避重试
│   ├── watcher/                   # 目录轮询与文件写入稳定检测
│   ├── service/                   # Worker 调度池、安全归档与失败记录重试
│   ├── httpserver/                # 可选本地 /scan-config/scan/qrcode/* 兼容调试接口
│   └── uiapp/                     # Viva 4 页签桌面界面（监控台/调试/侧边栏配置/日志，支持深色模式）与无头测试
├── native/qr_engine/              # 极简 C++ 静态库封装（裁剪版静态 OpenCV 4.9.0 WeChatQRCode）
├── tools/
│   ├── build-native-engine.ps1    # Windows amd64/arm64 静态 OpenCV + qr_engine 构建脚本（llvm-mingw）
│   ├── build-native-engine.sh     # Linux amd64/arm64 静态 OpenCV + qr_engine 构建脚本
│   ├── pack-models/               # 将 Caffe 模型加密打包为 internal/recognizer/qrengine/assets/models.bin
│   ├── patch-opencv/              # 为 OpenCV 4.9.0 wechat_qrcode 打补丁以支持内存加载模型
│   ├── patch-winres/              # 为 garble 构建后的 Windows 可执行文件嵌入图标与版本资源
│   └── release.sh                 # Windows / Linux 跨平台构建、garble 混淆与 Viva 打包脚本
├── Makefile
├── go.mod
└── viva.toml
```

## 本地环境要求

* **Go 1.26 及以上版本**（`viva` CLI 已通过 `go.mod` 的 `tool` 指令锁定版本，直接使用 `go tool viva` 调用）。
* **日常纯 Go 开发与无头测试**：无需安装 C++ OpenCV 环境或开启 CGO；未指定 `-tags native_engine` 构建时，`qrengine` 自动使用 stub 进入安全降级状态，一维条码识别与全部单元/无头 UI 测试均可直接运行。
* **如需本地编译原生 `qr_engine` 静态库**：
  * **Windows**：需要 `git`、`cmake`、`ninja` 以及 `llvm-mingw` 工具链（通过 `-LlvmMingwDir` 或环境变量 `LLVM_MINGW_DIR` 指定）。
  * **Linux**：需要 `git`、`cmake`、`ninja-build` 与 `g++`。
* **Linux 桌面运行**：需要系统自带 XCB、Pango、Cairo；无图形界面服务器可使用 `--headless` 模式。

## 常用命令

```bash
# 拉齐依赖并生成 go.sum
go mod tidy

# 运行全部单元测试与 Viva 无头 UI 测试（无需显示服务器或 OpenCV 环境）
go test -v ./...

# 运行竞态检测与静态检查
go test -race ./...
go vet ./...

# 启动桌面应用（开发热重载）
go tool viva dev .

# 无头模式启动（指定配置文件）
go run ./cmd/micros-scan --headless --config /path/to/config.toml

# 构建本机发行版二进制
go tool viva build
```

## 原生 QR 引擎构建（可选）

原生构建脚本会自动拉取 OpenCV 4.9.0 与 `opencv_contrib`，通过 `tools/patch-opencv` 打入内存模型加载补丁，编译裁剪版静态 OpenCV 与 `native/qr_engine`，并生成 `build/native-cache/<os>-<arch>/cgo.env`：

```powershell
# Windows（需预先配置 LLVM_MINGW_DIR 或传入 -LlvmMingwDir）
.\tools\build-native-engine.ps1 -Arch amd64

# 在 Git Bash / MSYS2 中加载 cgo.env 并运行原生 CGO 集成测试
source build/native-cache/windows-amd64/cgo.env
go test -v -tags native_engine ./...
```

```bash
# Linux
bash tools/build-native-engine.sh amd64
source build/native-cache/linux-amd64/cgo.env
go test -v -tags native_engine ./...
```

## 多平台自动发布（GitHub Actions）

1. 更新 `viva.toml` 中的 `version`（当前为 `1.0.0`），运行 `go test -v ./...` 确认通过后提交并推送至 `main` 分支。
2. 创建并推送与 `viva.toml` 严格一致的 Git 标签：
   ```bash
   git tag v1.0.0
   git push origin v1.0.0
   ```
3. GitHub Actions（`.github/workflows/release.yml`）将先校验标签一致性，再在 4 个目标上并行编译裁剪版静态 OpenCV 4.9.0 与 `qr_engine`，启用 `-tags native_engine` 静态链接并使用 `garble` 混淆构建（Windows 额外通过 `tools/patch-winres` 嵌入图标与版本元数据），最终发布到 GitHub Release：
   * `windows/amd64`、`windows/arm64`（免安装单文件 `.exe`、NSIS `-setup.exe`）
   * `linux/amd64`、`linux/arm64`（`.deb`、`.rpm`、`.tar.gz`）
   * 自动生成下载表格与 `SHA256SUMS` 校验文件。
4. 如仅需验证编译与打包流程而不发布公开 Release，可在 GitHub Actions 页面手动触发 **Release** 工作流并保持 `dry_run: true`。

## 相关文档

* [开发指南](docs/development.md)
* [发版指南](docs/release.md)
* [UI 视觉与交互规范](docs/ui-style-guide.md)
