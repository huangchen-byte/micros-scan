# 开发指南（Development Guide）

## 环境要求

* **Go 1.26 及以上版本**（本机工具链位于 `D:\Work\Go\go`）
* **Viva CLI**：已通过 `go.mod` 中的 `tool github.com/vivaui/viva/cmd/viva` 锁定版本，使用 `go tool viva` 调用。
* **纯 Go 日常开发**：主程序与 Viva、条码引擎均不依赖 CGO；`go test -v ./...` 与 `go tool viva dev .` 可直接在普通 Go 环境运行。
* **原生桥接库构建（仅在需要本地运行 WeChatQRCode 引擎时）**：需要 `cmake`、`git` 与 C++17 编译器，执行 `tools/build-native-bridge.ps1`（Windows）或 `tools/build-native-bridge.sh`（Linux）。
* **Linux 运行依赖**：桌面模式需要系统 XCB、Pango、Cairo；纯服务器环境使用 `--headless` 参数运行。

## 目录结构

* `cmd/micros-scan/main.go`：双模启动入口（桌面窗口 + 系统托盘常驻 / `--headless` 后台模式 / `--config` 指定配置）。
* `internal/config/`：程序同级目录 TOML 配置管理（默认 `<exe目录>/config.toml`、`models/`、`logs/`、`native/`，支持 `--config` 覆盖）。
* `internal/logging/`：基于 `slog` 的滚动文件日志（info + error 分离）与 UI 内存缓冲。
* `internal/recognizer/`：双引擎识别流水线（WeChatQRCode 优先 + `gozxing` 条码兜底并追加 `_B`）。
* `internal/uploader/`、`internal/watcher/`、`internal/service/`：目录轮询、文件写入稳定检测、Worker 池、HTTP Base64 上传重试、防覆盖归档与任务重试。
* `internal/httpserver/`：可选本地 HTTP 调试服务（兼容原 `/scan-config/scan/qrcode/*` 8 个接口）。
* `internal/uiapp/`：Viva 4 页签桌面界面与 `app.NewDriver` 无头测试。
* `native/wechat_qrcode_bridge/`：OpenCV `WeChatQRCode` 极简 C ABI 桥接源码。
* `tools/`：`build-native-bridge.*` 与 `release.sh`（保持 LF）。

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
