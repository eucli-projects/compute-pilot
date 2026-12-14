> 归属：[项目总入口](../README.md)

# 单一插件契约与外置协议（v1）

## 一、核心原则

1. **单一插件类型**：平台只定义一种一等插件契约——**场景插件（`ScenarioPlugin`）**。
2. **宿主零假设**：宿主核心（`internal/core`）绝不编译期导入任何具体插件，也绝不假设插件必须使用 SSH、看门狗、网盘、GPU 或按时计费。
3. **语言无关外置协议（v1）**：独立发布的插件以子进程形态运行在 `127.0.0.1:0` 随机回环端口上，与宿主通过纯 HTTP + JSON + NDJSON 交互。

## 二、外置插件包结构与启动握手

每个独立安装到 `<dataDir>/installed-plugins/<plugin-id>/` 的插件包包含一份白名单清单 `plugin.json` 与可执行入口文件：

```json
{
  "id": "comfyui-colab",
  "type": "comfyui-colab",
  "name": "ComfyUI × Colab",
  "version": "0.4.0",
  "protocol_version": 1,
  "executable": "comfyui-colab-plugin.exe"
}
```

宿主拉起插件时传入 `--serve --listen 127.0.0.1:0`，并通过环境变量注入临时通信密钥与隔离目录：`CP_PLUGIN_ID`、`CP_PLUGIN_TOKEN`、`CP_PLUGIN_DATA_DIR`、`CP_GLOBAL_DATA_DIR`、`CP_OUTPUT_DIR`、`CP_WORKFLOWS_DIR`、`CP_PLUGIN_OPTIONS_JSON`。

插件就绪后向 `stdout` 输出单行 JSON 握手帧：

```json
{"ready":true,"protocol_version":1,"http_url":"http://127.0.0.1:<port>","has_ui":true,"manifest":{...}}
```

## 三、回环控制与代理端点（均校验 `Authorization: Bearer <CP_PLUGIN_TOKEN>`）

| 端点 | 宿主映射行为 |
| :--- | :--- |
| `GET /_plugin/instances` | 汇总该插件当前活跃实例通用摘要（`InstanceSummary[]`） |
| `POST /_plugin/start` | 透传启动请求并触发全局实例更新事件 |
| `POST /_plugin/stop` | 透传停止请求并触发全局实例更新事件 |
| `POST /_plugin/invoke/<action>` | 透传标准化 CLI / API 动作调用 |
| `POST /_plugin/shutdown` | 宿主退出或插件热更新前的优雅停机通知 |
| `GET /_plugin/events` | 实时 NDJSON 事件流（`instances.updated`、`plugin.log`、`artifact.synced`），由宿主转发至全局 `/ws` 总线 |
| `ANY /_plugin/api/*` | 宿主在统一鉴权后反向代理自 `/api/plugins/<id>/*` |
| `GET /_plugin/ui/*` | 宿主反向代理自 `/plugins/<id>/ui/*`，供桌面端 iframe 承载 |

## 四、静态索引与商店安装

宿主提供 `GET /api/store/catalog`（O(1) 直读插件仓静态 `catalog.json`）与 `POST /api/store/install`（同源白名单校验 → 下载并强制校验字节大小与 SHA-256 → 防穿越解压 → 原子替换并热挂载外置插件）。
