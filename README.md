# compute-pilot

面向算力与服务部署场景的**微内核插件宿主与统一控制中转平台（Compute Scenario Hub）**。

本仓库专注**本体与核心平台**（领域无关微内核服务端 `compute-pilotd`、无状态薄 CLI `compute-pilot`、桌面客户端 `compute-pilot-desktop` 以及服务端发布静态索引 `catalog.json`）；具体业务场景插件（如 `comfyui-colab`）与可复用领域模块独立维护并发布在配套插件仓 `compute-pilot-plugins`。

## 定位与边界

- **中心服务端（微内核宿主）做什么**：
  - 发现、拉起与管理已安装的外置进程场景插件，并在退出时通知插件优雅清理；
  - 为每个插件分配隔离的私有数据目录，反向代理挂载插件专属 HTTP 接口与自带前端页面；
  - 统一负责本机安全鉴权、WebSocket 实时事件广播与基于静态索引（`catalog.json`）的插件安全下载校验（来源白名单 + 字节大小 + SHA-256）；
  - 汇总展示各插件主动上报的活跃运行实例，并将启停与业务动作请求透传给对应插件。
- **中心服务端不做什么**：
  - 严禁内置任何云商 API、具体应用依赖、SSH 隧道、看门狗、网盘、模型或加密抢救实现；所有具体场景完全由外置独立插件自治实现。

## 文档导航

| 文档 | 干嘛的 | 什么时候必读 |
| :--- | :--- | :--- |
| [微内核架构与边界设计](./docs/architecture.md) | 阐述微内核宿主、外置插件进程承载、双仓发布架构与本机通信协议 | 初次了解项目设计或评审架构边界时 |
| [单一插件契约与开发指南](./docs/plugin-contract.md) | 定义场景插件外置协议（v1）、通用实例摘要、静态索引规范与商店安装流程 | 开发独立场景插件或对接插件商店时 |
| [桌面客户端说明](./desktop/README.md) | 介绍桌面控制台、托管 `compute-pilotd` 侧车与插件自托管界面承载方式 | 编译、运行或打包桌面客户端时 |
| [开发、验证与云端 CI](./docs/development.md) | 说明轻量本机验证、`verify-all` 默认云端 CI 路由、`verify-all-local` 离线兜底与双平台 CI 流水线 | 本地自检、触发云端 CI 或维护验证动作时 |
| [开发工具区（.dev-tools）](./.dev-tools/README.md) | 汇总 `ci-route` 云端路由器、静态检查/密钥扫描原子与 Linux 动作调度器 | 维护仓内开发工具与验证原子时 |

## 发布（Release）

- **CLI / 服务端通道（默认云端发布）**：手动触发 [`.github/workflows/release-cli.yml`](.github/workflows/release-cli.yml)（调用 `eucli-projects/release-workflows/.github/workflows/release-cli.yml@main`），发布至本仓 GitHub Releases 并自动更新 `eucli-projects/eucli-cli-release`：

  ```bash
  gh workflow run release-cli.yml -f dry_run=true   # 预演（不上传、不写远端索引）
  gh workflow run release-cli.yml                   # 正式发布
  ```

- **桌面客户端通道（默认云端发布）**：手动触发 [`.github/workflows/release-app.yml`](.github/workflows/release-app.yml)（调用 `eucli-projects/release-workflows/.github/workflows/release-fw-app.yml@main`），发布至本仓 GitHub Releases 并自动更新 `eucli-projects/fast-window-plugins-download`：

  ```bash
  gh workflow run release-app.yml -f dry_run=true   # 预演（不上传、不写远端索引）
  gh workflow run release-app.yml                   # 正式发布
  ```

- **可选本地发布**：显式要求本地执行时复用 `eucli-projects/release-workflows`（`node <release-workflows>/bin/release.mjs cli|fw-app ...`）。
