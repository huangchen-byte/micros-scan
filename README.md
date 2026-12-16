# Micros Scan

基于 **Go 1.26 + [Viva](https://vivaui.dev/zh/)** 构建的原生桌面与无头双模扫描识别应用，由原 Spring Boot `scan-config` 重制而来。支持目录落盘监听（含写入稳定检测与存量扫描开关）、OpenCV `WeChatQRCode` 二维码识别与 `gozxing` 一维条码兜底、远程 Base64 JSON 上传重试、结果备份归档与失败一键重试、以及可选兼容的本地 HTTP 调试服务。

## 目录结构

```text
micros-scan/
├── .github/workflows/
│   ├── ci.yml               # Windows / Linux 测试与构建检查
│   └── release.yml          # Windows / Linux (amd64 / arm64) 桥接构建与发布
├── cmd/micros-scan/
│   └── main.go              # 桌面托盘常驻 + --headless / --config 入口
├── internal/
│   ├── config/              # TOML 配置文件加载、校验与原子保存
│   ├── logging/             # slog 滚动文件日志与 UI 内存缓冲（含 trace_id）
│   ├── recognizer/          # QR -> Barcode 流水线、图像解码及裁剪坐标映射
│   │   ├── wechat/          # purego 零 CGO 加载 WeChatQRCode 桥接库 + Caffe 模型
│   │   └── barcode/         # 纯 Go gozxing 一维条码解码
│   ├── uploader/            # JSON Base64 HTTP 上传与指数退避重试
│   ├── watcher/             # 目录轮询与文件写入稳定检测
│   ├── service/             # Worker 调度池、安全归档与失败记录重试
│   ├── httpserver/          # 可选本地 /scan-config/scan/qrcode/* 调试接口
│   └── uiapp/               # Viva 4 页签桌面界面（监控台/调试/配置/日志）与无头测试
├── native/wechat_qrcode_bridge/ # 极简 C ABI 桥接层（裁剪静态 OpenCV WeChatQRCode）
├── tools/
│   ├── build-native-bridge.ps1  # Windows amd64/arm64 桥接库构建脚本
│   ├── build-native-bridge.sh   # Linux amd64/arm64 桥接库构建脚本
│   └── release.sh               # Windows / Linux 跨平台打包脚本
├── Makefile
├── go.mod
└── viva.toml
```

## 本地环境要求

* **Go 1.26 及以上版本**
* **日常纯 Go 开发与无头测试**：无需安装 C++ OpenCV 开发环境，Go 侧通过 `purego` 零 CGO 动态加载桥接库，未放置桥接库时自动降级并提示状态。
* **如需本地编译 `WeChatQRCode` 桥接库**：需要 `git`、`cmake` 及 C++ 编译器（Windows MSVC / Linux `g++`）。
* **Linux 桌面运行**：需要系统自带 XCB、Pango、Cairo；无图形界面服务器可使用 `--headless` 模式。

## 常用命令

```bash
# 拉齐依赖并生成 go.sum
go mod tidy

# 运行全部单元测试与 Viva 无头 UI 测试（无需显示服务器或 OpenCV 环境）
go test -v ./...

# 启动桌面应用（开发热重载）
go tool viva dev .

# 无头模式启动（指定配置文件）
go run ./cmd/micros-scan --headless --config /path/to/config.toml

# 构建本机发行版二进制
go tool viva build
```

## 原生 WeChatQRCode 桥接库构建（可选）

```powershell
# Windows (生成 internal/recognizer/wechat/prebuilt/windows_amd64/wechat_qrcode_bridge.dll)
.\tools\build-native-bridge.ps1 -Arch amd64

# 携带真实桥接库运行测试
$env:MICROS_SCAN_BRIDGE_LIB = "$PWD\internal\recognizer\wechat\prebuilt\windows_amd64\wechat_qrcode_bridge.dll"
go test -v ./internal/recognizer/wechat -run TestWeChatRealSample
```

```bash
# Linux
bash tools/build-native-bridge.sh amd64
```

## 多平台自动发布（GitHub Actions）

1. 更新 `viva.toml` 中的 `version`（例如 `0.1.1`）并提交代码。
2. 创建并推送对应版本的 Git 标签：
   ```bash
   git tag v0.1.1
   git push origin v0.1.1
   ```
3. GitHub Actions 将在 4 个目标上并行编译裁剪版 OpenCV 桥接库、内嵌打包并发布到 GitHub Release：
   * `linux/amd64`、`linux/arm64`（`.tar.gz`、`.deb`、`.rpm`）
   * `windows/amd64`、`windows/arm64`（NSIS `-setup.exe`、`.zip`）
   * 自动生成并上传 `SHA256SUMS` 校验文件。
