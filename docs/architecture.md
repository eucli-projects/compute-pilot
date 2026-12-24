> 归属：[项目总入口](../README.md)

# 微内核架构与边界设计

## 一、设计哲学：双仓物理拆离与外置垂直闭环

在云算力与具体应用的真实组合中，不同算力平台的计费、磁盘持久性、网络限制与防滥用策略差异极大。强行在运行时抽象出 M×N 的通用算力/应用协议只会导致边界漏风。

因此平台采用 **「纯微内核本体仓 + 独立场景插件仓 + 外置进程回环协议」** 架构：

- **本体仓（`compute-pilot`）**：只做领域无关的微内核宿主（`compute-pilotd`）、独立薄 CLI（`compute-pilot`）和桌面外壳（`compute-pilot-desktop`），源码中**零具体云商或应用依赖**；同时维护本仓静态发布索引 `catalog.json` 供桌面端在线更新服务端本体。
- **场景插件仓（`compute-pilot-plugins`）**：独立存放可复用领域模块（如 Colab、ComfyUI）与完整垂直场景插件（如 `comfyui-colab`），每个插件编译为独立可执行包发布到插件仓 Release，并在插件仓源码内维护统一的静态插件索引 `catalog.json`。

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
- 公开源码、发布脚本与对外文档中严禁硬编码私人账号、密钥或本机绝对路径；GitHub 发布事务统一通过本仓 GitHub Actions 发布工作流（`release-cli.yml` / `release-app.yml`，底层调用 `eucli-projects/release-workflows`）完成。
