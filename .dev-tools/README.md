> 归属：[项目总入口](../README.md)

# `.dev-tools`：开发工具、纯 Go 治理底座与分支适配器

本目录与产品源码及正式发版链路物理隔离。通用测试与治理底座对齐 `eucli-test-base@0.11.1`（纯标准库 Go 模块 `compute-pilot-devtools`，零第三方依赖），应用专属桌面端静态检查插槽与服务端/CLI 实机隔离验收原子挂载在同一隔离区内协同工作。

## 目录导航

| 模块 / 工具 / 配置 | 干嘛的 | 什么时候必读 |
| --- | --- | --- |
| `adapter.toml`（契约 4） | 声明开分支时由 `desktop/launch/launch.example.json` 渲染分支专属 `desktop/launch/launch.local.json` | 调整多分支隔离配置模板时 |
| [common/](common/README.md) | 零依赖纯 Go 公共底座（自隔离会话、进程树、造数引擎、CI 路由、跨平台动作编排、预览与占位原语） | 新增或扩展验证原子与业务造数主题时 |
| [cmd/run-actions/](cmd/run-actions/README.md) | 跨平台读取仓根 `eucli-run.json` 顺序或有界并行编排薄封装动作（Windows / Linux / macOS 通用） | 本地或云端 CI 触发组合验证入口时 |
| [cmd/ci-route/](cmd/ci-route/README.md) | 将 `verify-all` / `verify-instances` 默认路由到云端 CI（结束后自动归档日志）并保留 `*-local` 离线兜底 | 理解或排查云端验证路由与防递归守卫时 |
| [cmd/ci-logs/](cmd/ci-logs/README.md) | 云端测试与发版运行日志本机 100 次滚动归档工具（`ci-logs-sync`） | 增量补拉最近 100 次云端日志与汇总索引用于定期复盘时 |
| [cmd/eucli-testdata/](cmd/eucli-testdata/README.md) | 确定性测试数据生成器（`list` / `generate` / `seed` / `clean`，支持 `baseline-ready`、`multi-plugin-catalog`、`stress` 等预设） | 外部目录注入确定性隔离 `compute-pilotd` / CLI 数据时 |
| [cmd/verify-doc-check/](cmd/verify-doc-check/README.md) | `edm` 严格一跳文档体检原子与双项负向反证 | 验证文档树零死链、一跳直达与依赖锚点时 |
| [cmd/verify-secret-scan/](cmd/verify-secret-scan/README.md) | `gitleaks` 三模式脱敏密钥扫描原子与陷阱反证 | 验证工作区、暂存区与全历史零凭据泄露时 |
| [cmd/verify-static-lint/](cmd/verify-static-lint/README.md) | Go 静态门禁原子（主仓与 `.dev-tools` `gofmt` + `go build` + `go vet` + `golangci-lint`） | 验证 Go 编译、类型与架构边界 `depguard` 门禁时 |
| [cmd/verify-ssot/](cmd/verify-ssot/README.md) | 跨清单版本一致性通用基线与单一事实源按仓定制引导原子 | 核查跨清单与跨边界单一事实源一致性时 |
| [cmd/verify-lint-baseline/](cmd/verify-lint-baseline/README.md) | 递归多栈严格 Lint 配置基线（`LINT-09/10/11`，覆盖 `desktop/src-tauri/Cargo.toml` 与 `desktop/eslint.config.mjs`） | 核对多栈严格 Lint 配置防漂移时 |
| [cmd/verify-timeout-baseline/](cmd/verify-timeout-baseline/README.md) | 全仓 Go 与 JS/TS 一刀切硬编码超时基线（`AP-01`） | 拦截裸写硬编码超时字面量时 |
| [cmd/verify-test-system/](cmd/verify-test-system/README.md) | 测试与治理体系合规元自检原子（含 `SIZE-01`、`CI-01/02`、`ISO-01/02/03`、`TPL-01`） | 校验仓库测试与治理体系合规性时 |
| [cmd/verify-isolation/](cmd/verify-isolation/README.md) | 底座自隔离会话、并发、锁/端口冲突与孙进程树清零验收原子 | 校验隔离底座与零污染承诺时 |
| [cmd/verify-testdata/](cmd/verify-testdata/README.md) | 造数目录与确定性/增量/守卫/回收验收及模板基线定制引导原子（含 `--static` 快检与 `--json`） | 校验测试数据生成器契约并在快检/全检中核验造数目录时 |
| [cmd/verify-repro-build/](cmd/verify-repro-build/README.md) | 双目录独立缓存逐字节 SHA-256 可复现构建验收原子（核验 `compute-pilot` 与 `compute-pilotd` 双二进制） | 校验构建可复现性与工作区零污染时 |
| [cmd/verify-benchmark/](cmd/verify-benchmark/README.md) | 预热多轮中位数/P95 与基线回归性能验收原子 | 验证绝对耗时上限或防止性能退化时 |
| [general-verification-tools/](general-verification-tools/README.md) | 应用专属验证插件原子：桌面端静态检查插槽（`verify-app-lint`）与服务端/CLI 隔离实机验收（`verify-inst-server`） | 执行桌面端静态/Rust 单测或真实服务端/CLI 端到端验收时 |

## 按仓定制占位入口

以下 7 颗与 `compute-pilot` 场景相关且尚未单独落地的占位入口通过 `verify-placeholders` 接入 `verify-instances-local`，运行即打印适用条件、补全方向与裁剪指引（支持 `--json`）；已由现有实测覆盖的 `verify-functional`（Go/Rust/桌面单元、契约与属性测试）、`verify-service-auth`（`verify-inst-server`）与 `verify-frontend-governance`（`desktop/eslint.config.mjs` + `governanceRatchet.contract.test.ts`）已按需裁剪：

| 占位入口 | 对应场景 |
| --- | --- |
| [cmd/verify-data-migration/](cmd/verify-data-migration/README.md) | 数据迁移与故障恢复安全 |
| [cmd/verify-extension-install/](cmd/verify-extension-install/README.md) | 扩展安装、更新与破包拦截 |
| [cmd/verify-subprocess-safety/](cmd/verify-subprocess-safety/README.md) | 子进程限流与进程树安全终止 |
| [cmd/verify-security-policy/](cmd/verify-security-policy/README.md) | 安全策略判定验证 |
| [cmd/verify-build-cache/](cmd/verify-build-cache/README.md) | 云端构建缓存配置与同仓互通 |
| [cmd/verify-path-centralization/](cmd/verify-path-centralization/README.md) | 路径与文件名函数化归口（去硬拼接） |
| [cmd/verify-visual-tokens/](cmd/verify-visual-tokens/README.md) | 视觉色号与间距设计令牌化（去硬编码） |

## 自测

```powershell
go -C .dev-tools test -count=1 ./...
node --test ".dev-tools/general-verification-tools/verify-app-lint/**/*.test.mjs"
```

<!-- edm-dep: .dev-tools/adapter.toml @ 97823f5cda70 -->
