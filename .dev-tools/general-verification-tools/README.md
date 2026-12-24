> 归属：[开发工具区](../README.md)

# general-verification-tools：长期验证工具

本目录按测试主题存放 `compute-pilot` 的可独立直调验证原子，由仓根 `eucli-run.json`（及 `desktop/eucli-run.json`、`.dev-tools/run-action.sh`）的薄封装按动作名串行编排，并在本机与双平台云端 CI 共享同一入口。

## 原子清单

| 原子 | 入口 | 职责 |
| --- | --- | --- |
| [`verify-static-lint`](verify-static-lint/README.md) | `node .dev-tools/general-verification-tools/verify-static-lint/run.mjs` | 三语言统一静态检查：TypeScript 类型检查与 ESLint、主仓与 `.dev-tools` `golangci-lint`、Rust `cargo clippy -- -D warnings`；`--rust-test` 复用零污染保护执行 Rust 桌面壳单测 |
| [`verify-secret-scan`](verify-secret-scan/README.md) | `node .dev-tools/general-verification-tools/verify-secret-scan/run.mjs` | 静态密钥扫描：以仓根 `.gitleaks.toml` 依次扫描工作树、暂存区与全量历史，强制 `--redact` 脱敏 |
| [`verify-doc-check`](verify-doc-check/README.md) | `node .dev-tools/general-verification-tools/verify-doc-check/run.mjs` | 静态文档体检：基于 `edm` 校验死链、野文档、根 `README.md` 一跳直达硬门禁（`depth-exceeded`）与全部 Git 依赖锚点 |
| [`verify-inst-server`](verify-inst-server/README.md) | `go -C .dev-tools run ./general-verification-tools/verify-inst-server -root ..` | 服务端与 CLI 实机隔离验收：现编真实二进制、用 `eucli-testdata` 铺数、端到端核验冷启动、鉴权、离线目录、CLI 持久化重启、双实例隔离、端口冲突与零污染停机 |

## `eucli-run` 封装入口

| 封装 | 串行动作 | 用途 |
| --- | --- | --- |
| `verify-static` | `atom-static-lint` → `atom-secret-scan` → `atom-doc-check` → `atom-version-check` | 三语言静态检查、密钥扫描、文档一跳门禁与桌面版本一致性（默认本机） |
| `verify-unit` | `atom-test-go-race` → `atom-test-devtools` → `atom-test-rust` → `atom-test-desktop-build` → `atom-test-desktop-unit` → `atom-test-desktop-property` → `atom-test-secret-scan` → `atom-test-doc-check` | 全量 Go/Rust/桌面单测、属性测试与密钥扫描/文档体检自测（默认本机） |
| `verify-instances` | `ci-route`（默认路由至云端 CI） | 默认接管或触发双平台云端实机隔离验收 |
| `verify-instances-local` | `atom-inst-server` | 本机显式执行服务端与 CLI 隔离实机验收 |
| `verify-all` | `ci-route`（默认路由至云端 CI） | 默认接管或触发双平台云端 GitHub Actions CI |
| `verify-all-local` | `verify-static` → `verify-unit` → `verify-instances-local` | 纯本机离线兜底的全量静态、单测与实机验收 |

在仓库根执行：

```powershell
eucli-run run compute-pilot verify-static
eucli-run run compute-pilot verify-unit
eucli-run run compute-pilot verify-instances        # 默认走云端 CI
eucli-run run compute-pilot verify-instances-local  # 本机实机验收
eucli-run run compute-pilot verify-all              # 默认走云端 CI
eucli-run run compute-pilot verify-all-local        # 本机兜底全量
```

Linux / macOS 可使用 `./.dev-tools/run-action.sh <动作名>` 执行同一批动作。

<!-- edm-dep: eucli-run.json @ 4bc83d466c46 -->
