> 归属：[项目总入口](../README.md)

# 单一插件契约与开发指南

## 一、核心原则

1. **单一插件类型**：平台只定义一种一等插件契约——**场景插件（`ScenarioPlugin`）**。
2. **宿主零假设**：宿主核心（`internal/core`）绝不导入任何具体插件，也绝不假设插件必须使用 SSH、看门狗、网盘、GPU 或按时计费。
3. **纯 JSON 协议边界**：跨边界传递的元信息、启停参数、实例摘要与动作结果均为纯 JSON 可序列化值对象，为未来演进至通过独立静态索引仓库与发布工具（`eucli-release`）按需下载、独立更新的外置进程插件（插件商店形态）保留零重构演进空间。

## 二、统一插件接口（`internal/plugin`）

### 2.1 必选核心契约（`ScenarioPlugin`）

| 方法 | 作用 |
| :--- | :--- |
| `Manifest() PluginManifest` | 返回插件 ID、显示名称、版本、简介、支持的 CLI 动作列表与特性标签 |
| `Init(ctx, HostContext) error` | 宿主启动时注入隔离的私有数据目录、插件配置块、本机回环端口分配器与实时事件发射器 |
| `Instances() []InstanceSummary` | 返回该插件当前运行中的活跃实例通用摘要 |
| `Start(ctx, StartRequest) (InstanceSummary, error)` | 按请求参数启动新实例（插件自行定义 `params` 字段结构） |
| `Stop(ctx, instanceID, reason) error` | 停止并清理指定实例（空 `instanceID` 时由插件按默认策略处理） |
| `Invoke(ctx, action, ActionRequest) (ActionResponse, error)` | 执行插件对外暴露的标准化业务动作（供 CLI、脚本或 AI Agent 统一调用） |
| `Shutdown(ctx) error` | 服务端优雅退出时触发的资源清理钩子 |

### 2.2 通用实例摘要（`InstanceSummary`）

为避免宿主硬编码特定云商字段，所有差异化运行指标一律通过 `metrics` 键值对上报，宿主首页原样渲染：

- `id`、`plugin_id`、`title`、`state`（`starting` / `ready` / `stopping` / `stopped`）
- `access_url`（可选：本地可访问地址，存在时宿主首页自动渲染「打开应用」按钮）
- `tags`（可选：紧凑标签，如硬件规格或配置档位）
- `metrics`（可选：`[{ "label": "...", "value": "..." }]`，如运行时长、空闲倒计时、估算花费、连接数或任务进度）
- `last_error`（可选：最近错误信息）

### 2.3 可选扩展能力接口

| 可选接口 | 宿主挂载行为 |
| :--- | :--- |
| `UIProvider`（`UIAssets() (fs.FS, string)`） | 宿主自动托管静态资源于 `/plugins/<plugin-id>/ui/*`，桌面端点击插件卡片即完整承载该页面 |
| `HTTPRouteProvider`（`HTTPHandler() http.Handler`） | 宿主在统一鉴权保护下将插件私有 API 挂载于 `/api/plugins/<plugin-id>/*` |

## 三、新场景插件接入步骤

1. 在 `plugins/<your-plugin>/` 下实现 `plugin.ScenarioPlugin`（按需实现 `UIProvider` 与 `HTTPRouteProvider`）。
2. 若需要 Colab 算力与 Drive 能力、ComfyUI 接口与模型库、或隧道/看门狗/密文抢救能力，直接在编译期按需引用 `modules/colab`、`modules/comfyui` 或 `internal/*` 工具库，不改动 `internal/core`。
3. 在 `cmd/compute-pilotd` 组合根注册该插件类型工厂，在配置中启用即可自动出现在桌面端首页与 CLI 列表中。
4. 插件自带页面通过 URL 查询参数获取本机临时 `token`，调用 `/api/plugins/<id>/*` 与 `/ws?token=...`，并可通过 `window.parent.postMessage({ type: 'pilot:open-url', url }, '*')` 请桌面宿主安全打开外部浏览器地址。
