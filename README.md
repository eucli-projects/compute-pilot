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

- **快速本地自检**：统一走仓根 `eucli-run.json` 动作（`verify-fast` = `verify-static` + `verify-unit`；跨平台也可直调 `go -C .dev-tools run ./cmd/run-actions --root .. verify-fast`）。
- **重型实机与全量验收**：`verify-instances` / `verify-all` 默认经 [`cmd/ci-route`](.dev-tools/cmd/ci-route/README.md) 接管或触发双平台云端 CI（跑完自动归档当次日志）；定期复盘可用 [`cmd/ci-logs`](.dev-tools/cmd/ci-logs/README.md)（动作 `ci-logs-sync`）增量同步最近 100 次云端日志；离线或本机兜底跑 `verify-instances-local` / `verify-all-local`。
- **桌面端静态检查与 Rust 单测**：直调 [`verify-app-lint`](.dev-tools/general-verification-tools/verify-app-lint/README.md)（自动还原 `desktop/src-tauri/gen/schemas/` 并规避 Windows `MAX_PATH`）；Go 静态门禁统一由 [`cmd/verify-static-lint`](.dev-tools/cmd/verify-static-lint/README.md) 覆盖。
- **离线测试数据铺设与真机隔离验收**：用 [`cmd/eucli-testdata`](.dev-tools/cmd/eucli-testdata/README.md) 向独立目录确定性铺设 `baseline-ready` / `multi-plugin-catalog` 配置与离线目录（`testdata-list`），用 [`verify-inst-server`](.dev-tools/general-verification-tools/verify-inst-server/README.md) 一键完成真实 `compute-pilotd` / `compute-pilot` 跨平台隔离闭环核验。
- **开发场景插件 / 多实例调试桌面端**：先查 [单一插件契约与外置协议（v1）](docs/plugin-contract.md) 与 [桌面客户端说明](desktop/README.md)（多实例端口隔离见 [desktop/launch](desktop/launch/README.md)，编译输出重定向见 [desktop/dev](desktop/dev/README.md)）。

## 完整总目录

### 一、架构、契约与开发专题（[文档总索引](docs/README.md)）

| 章节 | 干嘛的 | 什么时候翻阅 |
| --- | --- | --- |
| [微内核架构与边界设计](docs/architecture.md) | 微内核宿主、外置插件进程承载、多仓物理拆离、便携数据落点与安全红线 | 初次了解项目设计或评审架构边界时 |
| [单一插件契约与外置协议（v1）](docs/plugin-contract.md) | 场景插件外置回环协议（v1）、启动握手、控制代理端点与静态索引商店安装流程 | 开发独立场景插件或对接插件商店时 |
| [开发、验证与云端 CI](docs/development.md) | `eucli-run` 分层验证动作、纯 Go `run-actions` / `ci-route` 与双平台 CI 流水线 | 本地自检、触发云端 CI 或维护验证动作时 |

### 二、桌面客户端与本机配置

| 章节 | 干嘛的 | 什么时候翻阅 |
| --- | --- | --- |
| [桌面客户端说明 (`desktop/`)](desktop/README.md) | 纯轻量 Tauri 外壳、托管服务端在线更新、本机 WebSocket 通信与常用开发构建命令 | 编译、运行、调试或打包桌面客户端时 |
| [本机开发输出配置 (`desktop/dev/`)](desktop/dev/README.md) | Rust 编译输出与发版 ZIP 暂存/输出目录的本机覆盖规则（`dev.local.json`） | 需要重定向桌面构建或打包输出目录时 |
| [本地多实例启动配置 (`desktop/launch/`)](desktop/launch/README.md) | 同机多实例隔离标识、便携数据目录与 Vite 开发服务器端口配置（`launch.local.json`） | 本机多分支并行调试桌面客户端时 |

### 三、纯 Go 治理底座与编排工具（[开发工具总索引](.dev-tools/README.md)）

| 工具 / 模块 | 干嘛的 | 什么时候翻阅 |
| --- | --- | --- |
| [共享支撑底座 (`common/`)](.dev-tools/common/README.md) | 零依赖公共支撑：自隔离会话、进程树回收、哨兵目录、造数引擎、CI 路由与动作执行器 | 扩展验证原子、业务造数主题或排查隔离原语时 |
| [跨平台动作执行器 (`run-actions`)](.dev-tools/cmd/run-actions/README.md) | 跨平台读取 `eucli-run.json` 顺序或有界并行编排薄封装动作，防环并透传退出码 | 本地或云端 CI 调度组合验证动作时 |
| [云端 CI 路由器 (`ci-route`)](.dev-tools/cmd/ci-route/README.md) | 重型验证默认云端 CI 路由器（防递归、防误推草稿、低频接管、跑完自动归档日志，保留 `*-local` 兜底） | 理解或排查 `verify-all` / `verify-instances` 云端路由行为时 |
| [云端日志滚动档案 (`ci-logs`)](.dev-tools/cmd/ci-logs/README.md) | 增量拉取最近 100 次云端测试与发版完整日志、作业耗时与汇总索引（`ci-logs-sync`） | 定期复盘云端耗时瓶颈、偶发抖动与历史失败根因时 |
| [测试数据生成器 (`eucli-testdata`)](.dev-tools/cmd/eucli-testdata/README.md) | 确定性测试数据生成器（`list` / `generate` / `seed` / `clean`，支持 `baseline-ready` 与 `multi-plugin-catalog` 及安全守卫） | 铺设隔离 `compute-pilotd` / CLI 调试与验证数据时 |

### 四、自动化验证原子（[应用专属验证插件](.dev-tools/general-verification-tools/README.md)）

| 验证原子 | 干嘛的 | 覆盖边界 |
| --- | --- | --- |
| [Go 静态检查 (`verify-static-lint`)](.dev-tools/cmd/verify-static-lint/README.md) | 主仓与 `.dev-tools` 统一 Go 静态门禁 | `gofmt`、`go build`、`go vet` 与 `golangci-lint`（含 `depguard` 边界隔离） |
| [桌面端静态检查 (`verify-app-lint`)](.dev-tools/general-verification-tools/verify-app-lint/README.md) | 桌面端前端与 Rust 静态检查插槽及 `--rust-test` | `desktop` `tsc` / 严格类型感知 ESLint、Rust `clippy` 与零污染 Rust 单测 |
| [静态密钥扫描 (`verify-secret-scan`)](.dev-tools/cmd/verify-secret-scan/README.md) | 三模式静态密钥扫描与合成陷阱负向反证 | 工作区、暂存区与全量历史 `gitleaks --redact` 脱敏扫描 |
| [静态文档体检 (`verify-doc-check`)](.dev-tools/cmd/verify-doc-check/README.md) | `edm` 严格文档体检与双项负向反证 | 死链、野文档、根目录一跳直达硬门禁与 Git 依赖锚点 |
| [单一事实源基线 (`verify-ssot`)](.dev-tools/cmd/verify-ssot/README.md) | 跨清单版本一致性基线与单一事实源按仓定制引导 | 根清单版本漂移拦截与跨边界一致性核查指引 |
| [多栈 Lint 配置基线 (`verify-lint-baseline`)](.dev-tools/cmd/verify-lint-baseline/README.md) | 递归扫描并核对 Rust/TS/Python 严格 Lint 配置基线 | `LINT-09`（Cargo Clippy）、`LINT-10`（tsconfig/ESLint）防漂移拦截 |
| [硬编码超时基线 (`verify-timeout-baseline`)](.dev-tools/cmd/verify-timeout-baseline/README.md) | 全仓 Go 与 JS/TS 一刀切硬编码超时扫描基线 | `AP-01`（`http.Client.Timeout` / `context.WithTimeout` / `AbortSignal.timeout`）拦截 |
| [测试体系元自检 (`verify-test-system`)](.dev-tools/cmd/verify-test-system/README.md) | 测试与治理体系全量合规元自检 | `SIZE-01`（单文件行数上限）、`CI-01/02`、`ISO-01/02/03`、`TPL-01`、`DOC-*` 与洁净度 |
| [服务端与 CLI 隔离实机验收 (`verify-inst-server`)](.dev-tools/general-verification-tools/verify-inst-server/README.md) | 真实 `compute-pilotd` 与 `compute-pilot` 跨平台端到端隔离验收 | 现编双二进制、确定性铺数、冷启动鉴权、离线目录、CLI 持久化重启、双实例隔离、端口冲突与零污染 |
| [隔离底座与进程树自检 (`verify-isolation`)](.dev-tools/cmd/verify-isolation/README.md) | 黑盒验证自隔离底座 5 项硬不变量 | 并发隔离、锁/端口冲突拒绝、参数优先级、孙进程树清零与零污染 |
| [测试数据基线与端到端验收 (`verify-testdata`)](.dev-tools/cmd/verify-testdata/README.md) | 校验 `eucli-testdata` 目录与全生命周期确定性契约（含 `--static` 快检与基线提示） | `--static` 目录快检接入 `verify-static-readonly`，逐字节确定性、防重追加、路径边界守卫、安全清理与零污染接入 `verify-instances-local` |
| [可复现构建验收 (`verify-repro-build`)](.dev-tools/cmd/verify-repro-build/README.md) | 双目录独立缓存逐字节 SHA-256 可复现构建验收 | `compute-pilot` 与 `compute-pilotd` 双二进制确定性编译与探针核验 |
| [性能基准验收 (`verify-benchmark`)](.dev-tools/cmd/verify-benchmark/README.md) | 预热多轮中位数/P95 与基线回归性能门禁 | 绝对耗时上限与基线退化核验 |

### 五、按仓定制占位入口（待按需补全为实测后摘牌）

| 占位入口 | 对应场景 | 处理方式 |
| --- | --- | --- |
| [数据迁移与恢复 (`verify-data-migration`)](.dev-tools/cmd/verify-data-migration/README.md) | 持久化配置与数据目录跨版本升级、回滚与局部损坏防护 | 运行查看指引；就地补全实测后摘除占位 |
| [扩展安装与破包拦截 (`verify-extension-install`)](.dev-tools/cmd/verify-extension-install/README.md) | 插件商店端到端安装、活跃实例防覆盖与破包/路径穿越拒装 | 运行查看指引；就地补全实测后摘除占位 |
| [子进程安全与进程树 (`verify-subprocess-safety`)](.dev-tools/cmd/verify-subprocess-safety/README.md) | 外置插件与托管服务端派生子进程的限流、防洪与整棵进程树清理 | 运行查看指引；就地补全实测后摘除占位 |
| [安全策略判定 (`verify-security-policy`)](.dev-tools/cmd/verify-security-policy/README.md) | 路径穿越守卫、下载源白名单与外链守卫的绕过与防误杀验证 | 运行查看指引；就地补全实测后摘除占位 |
| [云端构建缓存互通 (`verify-build-cache`)](.dev-tools/cmd/verify-build-cache/README.md) | 核对日常 CI 与三条发版工作流的依赖/编译缓存键互通 | 运行查看指引；就地补全实测后摘除占位 |
| [路径与文件名函数化归口 (`verify-path-centralization`)](.dev-tools/cmd/verify-path-centralization/README.md) | 拦截路径入口模块之外散写配置/数据/日志固定文件名与路径拼接 | 运行查看指引；就地补全实测后摘除占位 |
| [视觉色号与间距设计令牌化 (`verify-visual-tokens`)](.dev-tools/cmd/verify-visual-tokens/README.md) | 拦截桌面端样式与组件中裸写色号及固定间距字面量，强制走主题令牌 | 运行查看指引；就地补全实测后摘除占位 |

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

<!-- edm-dep: eucli-run.json @ b8ad15a745c3 -->
