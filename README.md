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

## 场景速查（先用现成工具，不另起炉灶）

- **改动验收**：统一走仓根 `eucli-run.json` 动作（轻检跑本机 `verify-static` / `verify-unit`，实机服务端与 CLI 验收跑 `verify-instances` / `verify-instances-local`，重型全量 `verify-all` 默认经 [ci-route](.dev-tools/ci-route/README.md) 走双平台云端 CI，离线或本机兜底跑 `verify-all-local`；Linux/macOS 用 `.dev-tools/run-action.sh`）。
- **三语言静态检查与 Rust 单测**：直调 [verify-static-lint](.dev-tools/general-verification-tools/verify-static-lint/README.md)（自动还原 `desktop/src-tauri/gen/schemas/` 并规避 Windows `MAX_PATH`，不手跑裸命令弄脏工作树）。
- **离线测试数据铺设与真机隔离验收**：用 [eucli-testdata](.dev-tools/eucli-testdata/README.md) 向独立目录确定性铺设 `baseline-ready` / `multi-plugin-catalog` 配置与离线目录（`testdata-list`），用 [verify-inst-server](.dev-tools/general-verification-tools/verify-inst-server/README.md) 一键完成真实 `compute-pilotd` / `compute-pilot` 跨平台隔离闭环核验。
- **开发场景插件 / 多实例调试桌面端**：先查 [单一插件契约与外置协议（v1）](docs/plugin-contract.md) 与 [桌面客户端说明](desktop/README.md)（多实例端口隔离见 [desktop/launch](desktop/launch/README.md)，编译输出重定向见 [desktop/dev](desktop/dev/README.md)）。

## 完整总目录

### 一、架构、契约与开发专题（[文档总索引](docs/README.md)）

| 章节 | 干嘛的 | 什么时候翻阅 |
| --- | --- | --- |
| [微内核架构与边界设计](docs/architecture.md) | 微内核宿主、外置插件进程承载、多仓物理拆离、便携数据落点与安全红线 | 初次了解项目设计或评审架构边界时 |
| [单一插件契约与外置协议（v1）](docs/plugin-contract.md) | 场景插件外置回环协议（v1）、启动握手、控制代理端点与静态索引商店安装流程 | 开发独立场景插件或对接插件商店时 |
| [开发、验证与云端 CI](docs/development.md) | `eucli-run` 分层验证动作、`ci-route` 云端 CI 路由、`run-action.sh` 与双平台 CI 流水线 | 本地自检、触发云端 CI 或维护验证动作时 |

### 二、桌面客户端与本机配置

| 章节 | 干嘛的 | 什么时候翻阅 |
| --- | --- | --- |
| [桌面客户端说明 (`desktop/`)](desktop/README.md) | 纯轻量 Tauri 外壳、托管服务端在线更新、本机 WebSocket 通信与常用开发构建命令 | 编译、运行、调试或打包桌面客户端时 |
| [本机开发输出配置 (`desktop/dev/`)](desktop/dev/README.md) | Rust 编译输出与发版 ZIP 暂存/输出目录的本机覆盖规则（`dev.local.json`） | 需要重定向桌面构建或打包输出目录时 |
| [本地多实例启动配置 (`desktop/launch/`)](desktop/launch/README.md) | 同机多实例隔离标识、便携数据目录与 Vite 开发服务器端口配置（`launch.local.json`） | 本机多分支并行调试桌面客户端时 |

### 三、开发工具与云端路由（[开发工具区](.dev-tools/README.md)）

| 工具 | 干嘛的 | 什么时候翻阅 |
| --- | --- | --- |
| [ci-route](.dev-tools/ci-route/README.md) | 重型验证默认云端 CI 路由器（防递归、绝不擅自推草稿、低频 30 秒接管，保留 `verify-all-local` 兜底） | 理解或排查 `verify-all` / `verify-instances` 云端路由行为时 |
| [eucli-testdata](.dev-tools/eucli-testdata/README.md) | 确定性测试数据生成器（`list` / `seed` / `clean`，支持 `baseline-ready` 与 `multi-plugin-catalog` 及受管目录安全守卫） | 铺设隔离 `compute-pilotd` / CLI 调试与验证数据时 |

### 四、自动化验证工具（[长期验证工具](.dev-tools/general-verification-tools/README.md)）

| 验证原子 | 干嘛的 | 覆盖边界 |
| --- | --- | --- |
| [verify-static-lint](.dev-tools/general-verification-tools/verify-static-lint/README.md) | 三语言统一静态检查与零污染 Rust 单测 | `desktop` `tsc` / ESLint、主仓与 `.dev-tools` `golangci-lint`、Rust `clippy` 与 `--rust-test` |
| [verify-secret-scan](.dev-tools/general-verification-tools/verify-secret-scan/README.md) | 静态密钥扫描与负向反证自测 | 工作树、暂存区与全量历史 `gitleaks` 扫描（`--redact` 脱敏） |
| [verify-doc-check](.dev-tools/general-verification-tools/verify-doc-check/README.md) | 静态文档体检与负向反证自测 | 死链、野文档、根目录一跳直达硬门禁与锚点 `edm` 体检 |
| [verify-inst-server](.dev-tools/general-verification-tools/verify-inst-server/README.md) | 服务端与 CLI 隔离实机验证原子 | 现编真实二进制、确定性铺数、冷启动与鉴权、离线目录、CLI 持久化重启、双实例隔离、端口冲突与零污染守卫 |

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

<!-- edm-dep: eucli-run.json @ 91e34d834cf2 -->
