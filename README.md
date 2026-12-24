# compute-pilot

面向算力与服务部署场景的**微内核插件宿主与统一控制中转平台（Compute Scenario Hub）**。

本仓库专注**本体与核心平台**（领域无关微内核服务端 `compute-pilotd`、无状态薄 CLI `compute-pilot`、桌面客户端 `compute-pilot-desktop` 以及服务端发布静态索引 `catalog.json`）。具体业务场景插件由各自独立仓库维护源码并发布 GitHub Releases（例如 `comfyui-colab` 独立托管并发布在 `eucli-projects/colab-comfyui-cp-plugin`）；配套目录仓 `eucli-projects/compute-pilot-plugins` 为**纯静态目录索引仓库**（仅维护 `catalog.json`，零 Releases）。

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
| [微内核架构与边界设计](./docs/architecture.md) | 阐述微内核宿主、外置插件进程承载、多仓发布架构与本机通信协议 | 初次了解项目设计或评审架构边界时 |
| [单一插件契约与开发指南](./docs/plugin-contract.md) | 定义场景插件外置协议（v1）、通用实例摘要、静态索引规范与商店安装流程 | 开发独立场景插件或对接插件商店时 |
| [桌面客户端说明](./desktop/README.md) | 介绍桌面控制台、托管 `compute-pilotd` 侧车与插件自托管界面承载方式 | 编译、运行或打包桌面客户端时 |
| [开发、验证与云端 CI](./docs/development.md) | 说明轻量本机验证、`verify-all` 默认云端 CI 路由、`verify-all-local` 离线兜底与双平台 CI 流水线 | 本地自检、触发云端 CI 或维护验证动作时 |
| [开发工具区（.dev-tools）](./.dev-tools/README.md) | 汇总 `ci-route` 云端路由器、静态检查/密钥扫描原子与 Linux 动作调度器 | 维护仓内开发工具与验证原子时 |

## 发布（Release）

本仓库包含 **3 条完全独立的发布通道**，默认均通过 GitHub Actions 云端手动触发（底层分别复用对应领域发布仓）：

1. **微内核服务端本体（`compute-pilotd`）**：版本源为 `internal/protocol/types.go`（`ServerVersion`）；默认云端手动触发 [`.github/workflows/release-server.yml`](.github/workflows/release-server.yml)（底层调用 `eucli-projects/compute-pilot-release-workflows/.github/workflows/release-cp-server.yml@main`），发布至本仓 GitHub Releases（tag `compute-pilotd-v<version>`）并自动原子更新本仓根目录 `catalog.json`（供桌面客户端检查更新）：

   ```bash
   gh workflow run release-server.yml -f dry_run=true   # 预演（不上传、不写本仓 catalog.json）
   gh workflow run release-server.yml                   # 正式发布
   ```

2. **薄客户端命令行（`compute-pilot`）**：版本源为 `internal/protocol/types.go`（`ServerVersion`）与 `cmd/compute-pilot/release.json`（须同步一致）；默认云端手动触发 [`.github/workflows/release-cli.yml`](.github/workflows/release-cli.yml)（底层调用 `eucli-projects/eucli-cli-release-workflows/.github/workflows/release-cli.yml@main`），发布至本仓 GitHub Releases 并自动更新 `eucli-projects/eucli-cli-release` 的 `catalog.json`：

   ```bash
   gh workflow run release-cli.yml -f dry_run=true      # 预演（不上传、不写远端索引）
   gh workflow run release-cli.yml                      # 正式发布
   ```

3. **桌面客户端（`compute-pilot-desktop`）**：使用 `pnpm --dir desktop run apps:bump` 同步升版；默认云端手动触发 [`.github/workflows/release-app.yml`](.github/workflows/release-app.yml)（底层调用 `eucli-projects/fast-window-release-workflows/.github/workflows/release-fw-app.yml@main`），发布至本仓 GitHub Releases 并自动更新 `eucli-projects/fast-window-plugins-download` 的 `catalog.json`：

   ```bash
   gh workflow run release-app.yml -f dry_run=true      # 预演（不上传、不写远端索引）
   gh workflow run release-app.yml                      # 正式发布
   ```

4. **可选本地发布**：分别复用对应领域发布仓 CLI 并通过 `--core <release-workflows>` 指向通用内核（`node <compute-pilot-release-workflows>/bin/cp-release.mjs server ...` / `node <eucli-cli-release-workflows>/bin/cli-release.mjs ...` / `node <fast-window-release-workflows>/bin/fw-release.mjs app ...`；正式发布需提供对应 `GITHUB_TOKEN`，跨仓更新索引时另需 `INDEX_REPO_TOKEN`）。
