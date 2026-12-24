> 归属：[项目总入口](../README.md)

# 微内核架构与边界设计

## 一、设计哲学：多仓物理拆离与外置垂直闭环

在云算力与具体应用的真实组合中，不同算力平台的计费、磁盘持久性、网络限制与防滥用策略差异极大。强行在运行时抽象出 M×N 的通用算力/应用协议只会导致边界漏风。

因此平台采用 **「纯微内核本体仓 + 独立场景插件仓 + 纯静态目录索引仓 + 外置进程回环协议」** 架构：

- **本体仓（`compute-pilot`）**：只做领域无关的微内核宿主（`compute-pilotd`）、独立薄 CLI（`compute-pilot`）和桌面外壳（`compute-pilot-desktop`），源码中**零具体云商或应用依赖**；同时维护本仓根目录静态发布索引 `catalog.json` 供桌面端在线更新服务端本体。
- **独立场景插件仓（如 `eucli-projects/colab-comfyui-cp-plugin`）**：独立存放具体垂直场景插件（如 `comfyui-colab`）的源码与 GitHub Releases，每个插件编译为独立可执行包发布在各自插件仓 Release 中。
- **静态目录索引仓（`eucli-projects/compute-pilot-plugins`）**：纯静态目录索引仓库，仅维护统一静态插件索引 `catalog.json`（零 GitHub Releases，不承载插件源码或安装包），供宿主插件商店 O(1) 查询并按白名单校验下载各独立插件仓 Release 资产。

## 二、物理拆离与组件职责

| 组件 | 定位 | 职责边界 |
| :--- | :--- | :--- |
| **`compute-pilotd`（中心服务端）** | 常驻本机微内核宿主 | 仅绑定 `127.0.0.1`；自动扫描并拉起 `<dataDir>/installed-plugins/*` 中的外置插件进程、隔离每个插件的私有数据目录、统一鉴权与 CORS、反向代理 `/api/plugins/<id>/*` 与 `/plugins/<id>/ui/*`、提供 `/ws` 双向 RPC 与实时广播、提供 `/api/store/*` 静态索引查询与校验安装 |
| **`compute-pilot`（薄 CLI）** | 无状态命令行客户端 | 通过 HTTP 调用 `compute-pilotd` 执行启停、状态查询与插件动作；严禁内嵌业务编排逻辑 |
| **`compute-pilot-desktop`（桌面客户端）** | 纯轻量外壳与插件 UI 承载端 | 独立发布至 Fast Window 商店，安装包不随包夹带服务端；首次运行引导用户从内置官方 `catalog.json` 下载、校验字节大小与 SHA-256 并启动 `compute-pilotd`，支持在线更新、内置「场景插件商店」与承载插件自托管页面 |
| **外置场景插件包** | 独立发布的可执行自治单元 | 随 `plugin.json` 安装至便携数据目录，通过本机回环 HTTP+JSON+NDJSON 协议（v1）与宿主通信，可按版本独立发布、下载、升级与替换 |

## 三、数据落点与安全红线

- 所有运行状态严格锚定在应用自带便携数据目录（`FW_APP_DATA_DIR` 或实例根目录下的 `data/`），绝不读写系统全局 `AppData` 或污染工作目录。
- 托管服务端落点在 `<dataDir>/server/`，插件包落点在 `<dataDir>/installed-plugins/<id>/`，插件运行私有数据隔离在 `<dataDir>/plugins/<id>/`，三层分离确保全新安装纯净空白且升级绝不丢失用户数据与凭据。
- 静态索引下载强制执行来源白名单、字节长度核对、SHA-256 校验与防路径穿越解压。
- 公开源码、发布脚本与对外文档中严禁硬编码私人账号、密钥或本机绝对路径；本仓 3 条独立发布通道统一通过 GitHub Actions 云端发布工作流（底层分别调用对应领域发布仓）完成：
  - **微内核服务端（`compute-pilotd`）**：版本源 `internal/protocol/types.go`（`ServerVersion`）；手动触发 [`.github/workflows/release-server.yml`](../.github/workflows/release-server.yml)（调用 `eucli-projects/compute-pilot-release-workflows/.github/workflows/release-cp-server.yml@main`，`gh workflow run release-server.yml -f dry_run=true` / `gh workflow run release-server.yml`），发至本仓 Release（tag `compute-pilotd-v<version>`）并自动原子更新本仓根目录 `catalog.json`。
  - **薄客户端命令行（`compute-pilot`）**：版本源 `internal/protocol/types.go`（`ServerVersion`）与 `cmd/compute-pilot/release.json`（须同步一致）；手动触发 [`.github/workflows/release-cli.yml`](../.github/workflows/release-cli.yml)（调用 `eucli-projects/eucli-cli-release-workflows/.github/workflows/release-cli.yml@main`，`gh workflow run release-cli.yml -f dry_run=true` / `gh workflow run release-cli.yml`），发至本仓 Release 并更新 `eucli-projects/eucli-cli-release` 的 `catalog.json`。
  - **桌面客户端（`compute-pilot-desktop`）**：使用 `pnpm --dir desktop run apps:bump` 同步升版；手动触发 [`.github/workflows/release-app.yml`](../.github/workflows/release-app.yml)（调用 `eucli-projects/fast-window-release-workflows/.github/workflows/release-fw-app.yml@main`，`gh workflow run release-app.yml -f dry_run=true` / `gh workflow run release-app.yml`），发至本仓 Release 并更新 `eucli-projects/fast-window-plugins-download` 的 `catalog.json`。
  - **可选本地发布**：分别复用对应领域发布仓 CLI 并通过 `--core <release-workflows>` 指向通用内核（`bin/cp-release.mjs server` / `bin/cli-release.mjs` / `bin/fw-release.mjs app`；正式发布需提供对应 `GITHUB_TOKEN`，跨仓更新索引时另需 `INDEX_REPO_TOKEN`）。
