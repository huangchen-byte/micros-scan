# Micros Scan UI 样式与配置控件规范（Viva v0.7.1）

本文档定义 Micros Scan 桌面端（特别是配置管理页及后续新增表单页面）的统一视觉规范、设计 Token 与标准控件调用方式。所有标准控件原语已固化在 [`internal/uiapp/setting_controls.go`](../internal/uiapp/setting_controls.go) 中，后续新增配置项必须直接复用这些原语，不再手写零散的行布局或临时控件样式。

---

## 1. 整体布局结构

配置页统一采用 **分组标题 + 圆角细边框卡片 + 1px 行间分隔线 + 左右结构设置行** 的层次：

1. **顶部操作栏**：左侧保留全局次要操作（如 `恢复默认参数`），右侧显示统一提示文案（如 `修改后自动保存 | 带 * 为启动监控必填项`）。配置项采用即时校验并自动保存，不设手动“保存/取消”按钮。
2. **分组区块（`settingSection`）**：
   - 分组标题（15px，Semibold）与分组说明（12px，Muted）位于卡片上方，左内边距 `2px`。
   - 卡片容器背景使用 `theme.Card`，1px 柔和边框（`theme.Foreground` 叠加 `0.12` 透明度），圆角 `theme.Metrics.RadiusSurface + 2`。
   - 相邻两行之间由 `settingSection` 自动插入 `ui.Divider()`，业务代码无需手动维护分隔线。
3. **单行解剖（`settingRow`）**：
   - **左侧信息区**：`Grow(1).Basis(0)` 占满剩余宽度；上方为配置项标题（14px，Semibold，必填项自动在标题右侧追加 `theme.Danger` 红色 `*`），下方为 `ui.Wrap` 自动换行说明（12px，Muted）。
   - **右侧控件区**：`Shrink(0)` 垂直居中（`Items(ui.Center)`），与左侧保持 `24px` 间距，不随左侧多行说明发生错位。

---

## 2. 设计 Token（与 `setting_controls.go` 保持一致）

| Token 常量 | 当前值 | 用途 |
| :--- | :--- | :--- |
| `settingSectionGap` | `20` | 相邻配置分组之间的垂直间距 |
| `settingHeaderGap` | `8` | 分组标题区与卡片容器之间的间距 |
| `settingRowPadX` | `20` | 单条配置行的左右内边距 |
| `settingRowPadY` | `14` | 单条配置行的上下内边距 |
| `settingRowGap` | `24` | 左侧信息区与右侧控件区的最小水平间距 |
| `settingSectionTitleSz` | `15` | 分组标题字号（`gfx.WeightSemibold`） |
| `settingTitleFontSize` | `14` | 配置项标题字号（`gfx.WeightSemibold`） |
| `settingDescFontSize` | `12` | 配置项说明字号（`Muted()` + `ui.Wrap`） |
| `settingNumberWidth` | `160` | 纯数字步进器（`inputnumber`）统一宽度 |
| `settingTextWidth` | `260` | 单行文本输入框默认宽度 |
| `settingSelectWidth` | `220` | 下拉选择框（`ui.Select`）统一宽度 |

---

## 3. 控件选型决策表

新增配置项时，按数据类型从下表直接选定标准原语：

| 数据与交互场景 | 对应原语 | 底层 Viva 组件 | 适用边界 |
| :--- | :--- | :--- | :--- |
| 只读信息展示（无按钮） | `settingInfoRow` | 只读 `ui.Text`（右对齐省略） | 监控台“上传接口”等仅展示当前状态值的配置/摘要行 |
| 目录 / 文件路径选择 | `settingPathRow` | 只读 `ui.Text` + `ui.Button("选择").Outline()` | 不允许手输易错路径；右侧仅展示当前结果与“选择”按钮，可选路径启用 `AllowClear: true` |
| 纯数字调整（整数 / 小数） | `settingNumberRow` | `ui/inputnumber`（`[-]` / 居中数字框 / `[+]`） | 所有数值型参数（间隔、超时、端口、并发数、大小上限、保留天数等） |
| 固定项枚举（2–4 个短项） | `settingChoiceRow` | `ui.Choice`（`components.BeginSegmentedControl`） | 如日志级别 `DEBUG / INFO / WARN / ERROR`、关闭行为、策略模式 |
| 固定项枚举（>4 项或长标签） | `settingSelectRow` | `ui.Select` | 选项数量超过 4 个或单个选项文字过长导致分段条过宽时使用 |
| 布尔开关 | `settingSwitchRow` | `ui.Switch` | 所有启用/关闭类配置项，禁止再使用带缩进说明的旧式 `Checkbox` |
| 单行自由文本 | `settingTextRow` | `ui.TextField` | IP/主机、路径前缀、逗号分隔扩展名等无法枚举的短文本 |
| 多字段复合输入 | `settingBlockRow` | 标题说明在上 + 下方自定义紧凑输入条 | 仅用于强关联的多段输入（如三段式远程上传地址 `IP + 端口 + 路径`） |

---

## 4. 标准控件使用方式

### 4.1 分组容器 `settingSection` / `settingSectionWithExtra`

```go
settingSection(
	"分组标题",
	"一句话说明本组配置的作用范围",
	func() { /* 第一行控件 */ },
	func() { /* 第二行控件 */ },
)

// 当分组头部右侧需要操作按钮（如“开始监控”、“启动 HTTP 服务”、“清空视图”）时：
settingSectionWithExtra(
	"分组标题",
	"分组说明",
	func() { ui.Button("操作按钮").Primary() },
	func() { /* 第一行控件 */ },
)
```

### 4.2 路径 / 目录选择 `settingPathRow`

- 右侧只读展示**完整全路径**（不做中间省略或截断），便于用户一眼核对精确目录位置。
- 空值时展示 `EmptyText` 柔和提示。
- 允许留空的目录（例如“留空则直接删除原文件”）设置 `AllowClear: true`，有值时在“选择”按钮左侧显示轻量 `清空` 按钮。
- 弹出系统原生目录对话框必须走 `ui.After`（参考 `pickDirectoryAfterPaint`），避免在渲染回调中阻塞事件循环。

```go
settingPathRow(
	settingRowMeta{
		Title:       "备份目录",
		Description: "处理后归档目录；留空则直接删除原文件。",
	},
	m.settings.backPath,
	settingPathOptions{
		ButtonText: "选择",
		EmptyText:  "未设置（直接删除原文件）",
		Disabled:   m.dialogBusy,
		AllowClear: true,
		OnPick: func() {
			m.pickDirectoryAfterPaint("选择备份目录", &m.settings.backPath, "选择备份目录失败")
		},
		OnClear: func() {
			m.settings.backPath = ""
			changed = true
		},
	},
)
```

### 4.3 纯数字调整 `settingNumberRow`

- 基于 Viva 原生 `github.com/vivaui/viva/ui/inputnumber`，支持点击 `[-]`/`[+]` 步进、键盘直接输入、上下方向键、`PageUp`/`PageDown`（10 倍步长）、`Home`/`End`（极值）以及自动范围钳位与非法输入回退。
- **重要约束**：每个 `*inputnumber.InputNumber` 必须保存在 `settingsForm`（或页面 `Model`）中持久化，并在首次渲染前完成初始化（`initControls()`），**禁止每帧重新 `inputnumber.New()` 或按值拷贝**。
- 必须调用 `ButtonLabels("减少"+label, "增加"+label)`，保证无障碍名称与无头测试定位唯一。

```go
// 1. 在 settingsForm 中声明并初始化：
f.numConcurrency = newIntStepper("并发 Worker 数", 1, 64, 1)

// 2. 在视图中渲染：
if settingNumberRow(
	settingRowMeta{
		Title:       "并发 Worker 数",
		Description: "同时处理的图片数，建议不超过 CPU 核数，范围 1 至 64，默认 2。",
	},
	m.settings.numConcurrency,
	&m.settings.concurrency,
) {
	changed = true
}
```

### 4.4 固定项分段选择 `settingChoiceRow`

- 基于 Viva 原生 `ui.Choice`，渲染为紧凑分段滑块控件。
- 适用 2–4 个简短选项；若超过 4 个或单选项超过 6 个汉字，请改用 `settingSelectRow`。

```go
logLevels := []string{"debug", "info", "warn", "error"}
if settingChoiceRow(
	settingRowMeta{
		Title:       "日志级别",
		Description: "控制落盘及实时日志视图输出的最低级别，默认 INFO。",
	},
	&m.settings.logLevel,
	logLevels,
	func(v string) string { return strings.ToUpper(v) },
) {
	changed = true
}
```

### 4.5 布尔开关 `settingSwitchRow`

- 右侧仅绘制纯净开关，不重复绘制可见标签；自动将 `meta.Title` 写入 `.Label(meta.Title)` 作为无障碍与测试点击名称。

```go
if settingSwitchRow(
	settingRowMeta{
		Title:       "启动应用时自动开始监控",
		Description: "监听目录与远程上传地址均已配置时，打开程序即自动启动目录监控。",
	},
	&m.settings.autoStartMonitor,
) {
	changed = true
}
```

### 4.6 单行文本输入 `settingTextRow`

- `width` 传 `0` 时使用默认宽度 `settingTextWidth`（`260`），短字段（如本机 IP、上下文路径）可传 `220`，长字段（如扩展名列表）可传 `280`。

```go
if settingTextRow(
	settingRowMeta{
		Title:       "监听地址",
		Description: "本地调试服务绑定地址，默认 127.0.0.1 仅允许本机访问。",
	},
	&m.settings.httpHost,
	"127.0.0.1",
	220,
) {
	changed = true
}
```

### 4.7 复合配置行 `settingBlockRow`

- 仅当单一逻辑配置包含多个强关联子输入（如三段式 URL）时使用，保持与普通行完全一致的 `PadX`/`PadY` 与标题说明排版。

---

## 5. 文案与校验约定

1. **标题**：简洁名词短语，带单位的数值项在标题末尾标注单位，例如 `轮询间隔 (ms)`、`停机等待 (秒)`、`单图上限 (MB)`。
2. **说明**：一句完整书面语，数值项说明必须写明 **含义 + 有效范围 + 默认值**（例如 `目录扫描周期，范围 100 至 600000 ms，默认 5000 ms。`）。
3. **必填项**：通过 `settingRowMeta{Required: true}` 统一渲染红色 `*`，禁止在 `Title` 字符串中手写星号。
4. **数值边界**：UI 侧 `inputnumber` 的 `Min`/`Max` 必须落在 `internal/config/config.go` 中 `Validate()` 允许的合法范围内，防止出现 UI 允许但保存时报错的割裂体验。

---

## 6. 无头 UI 测试约定

在 [`internal/uiapp/app_test.go`](../internal/uiapp/app_test.go) 中为新增配置项补充基于 `app.NewDriver` 的无头测试：

- **路径选择**：多个 `"选择"` 按钮使用 `clickControlNth(t, driver, "选择", idx)` 按顺序定位；验证路径展示文本时直接断言完整路径。
- **数字步进器**：使用 `clickControl(t, driver, "增加<名称>")` / `"减少<名称>"`，点击后调用 `driver.Pump()` 触发 `inputnumber.Changed()` 的下一帧同步。
- **固定项分段选择**：直接按选项显示文本点击（如 `clickControl(t, driver, "WARN")`）。
- **布尔开关**：直接按 `meta.Title` 点击（如 `clickControl(t, driver, "启动应用时自动开始监控")`）。
