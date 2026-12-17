# 开发指南（Development Guide）

## 环境要求

* **Go 1.26 及以上版本**（本机工具链位于 `D:\Work\Go\go`）
* **Viva CLI**：已通过 `go.mod` 中的 `tool github.com/vivaui/viva/cmd/viva` 锁定版本，使用 `go tool viva` 调用。
* **纯 Go 日常开发**：主程序与 Viva、条码引擎在未启用 `-tags native_engine` 时不依赖 CGO；`qrengine` 自动使用 stub 进入安全降级状态，`go test -v ./...` 与 `go tool viva dev .` 可直接在普通 Go 环境运行。
* **原生静态 QR 引擎构建（仅在需要本地运行 WeChatQRCode 引擎时）**：
  * **Windows**：需要 `git`、`cmake`、`ninja` 与 `llvm-mingw` 工具链（通过 `-LlvmMingwDir` 或环境变量 `LLVM_MINGW_DIR` 指定），执行 `.\tools\build-native-engine.ps1 -Arch amd64`。
  * **Linux**：需要 `git`、`cmake`、`ninja-build` 与 `g++`，执行 `bash tools/build-native-engine.sh amd64`。
* **Linux 运行依赖**：桌面模式需要系统 XCB、Pango、Cairo；纯服务器环境使用 `--headless` 参数运行。

## 目录结构

* `cmd/micros-scan/main.go`：双模启动入口（桌面窗口 + 系统托盘常驻 / `--headless` 后台模式 / `--config` 指定配置 / `--autostart` 开机自启标识）。
* `assets/`：应用图标（`assets.go` 嵌入 `icon.png`）与 README 头图（`banner.jpg`）。
* `internal/autostart/`：基于 Viva 原生 API 的开机自动启动管理。
* `internal/config/`：程序同级目录 TOML 配置管理（默认 `<exe目录>/config/config.toml`、`<exe目录>/config/log`、`<exe目录>/scanImg`，支持 `--config` 覆盖）。
* `internal/logging/`：基于 `slog` 的滚动文件日志（info + error 分离）与 UI 内存缓冲。
* `internal/pathutil/`：跨平台符号链接、Windows 8.3 短路径解析与临时目录检测。
* `internal/recognizer/`：双引擎识别流水线（`qrengine` 静态链接 `WeChatQRCode` + 加密模型内存解密优先，`gozxing` 条码兜底并追加 `_B`）。
* `internal/uploader/`、`internal/watcher/`、`internal/service/`：目录轮询、文件写入稳定检测、Worker 池、HTTP Base64 上传重试、防覆盖归档与任务重试。
* `internal/httpserver/`：可选本地 HTTP 调试服务（兼容原 `/scan-config/scan/qrcode/*` 接口）。
* `internal/uiapp/`：Viva 4 页签桌面界面（含深色模式、侧边栏设置与可折叠区块）与 `app.NewDriver` 无头测试。
* `native/qr_engine/`：裁剪版静态 OpenCV 4.9.0 `WeChatQRCode` 的 C++ 静态库封装。
* `tools/`：`build-native-engine.*`、`pack-models`、`patch-opencv`、`patch-winres` 与 `release.sh`（保持 LF）。

## 日常开发命令

```bash
# 拉齐依赖与校验文件
go mod tidy

# 运行全部单元测试与无头 UI 测试
go test -v ./...

# 启动热重载开发窗口
go tool viva dev .

# 构建本机发行版二进制（输出到 build/dist/）
go tool viva build
```

## 编写无头 UI 测试

Viva 提供 `app.NewDriver` 无头驱动，可在不启动显示服务器的环境中执行真实布局、绘制、点击和文本断言。新增界面交互时，请在 `internal/uiapp/` 下补充对应的 `*_test.go` 用例。
