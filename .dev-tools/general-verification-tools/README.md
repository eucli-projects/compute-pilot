> 归属：[开发工具总索引](../README.md)

# general-verification-tools：应用专属验证插件原子

本目录存放 `compute-pilot` 专属的应用级验证原子，与 `eucli-test-base@0.8.0` 通用纯 Go 底座（`cmd/*`、`common/*`）并列挂载于仓根 `eucli-run.json`，由跨平台纯 Go 执行器 [`cmd/run-actions`](../cmd/run-actions/README.md) 统一编排。

## 应用专属原子清单

| 原子 | 入口 | 职责 |
| --- | --- | --- |
| [`verify-app-lint`](verify-app-lint/README.md) | `node .dev-tools/general-verification-tools/verify-app-lint/run.mjs` | 桌面端 TypeScript 类型检查、ESLint 治理门禁、Rust Clippy 与 `--rust-test`（含 schema 还原与 `MAX_PATH` 零污染保护） |
| [`verify-inst-server`](verify-inst-server/README.md) | `go -C .dev-tools run ./general-verification-tools/verify-inst-server -root ..` | 服务端与 CLI 隔离实机验收：现编真实二进制、确定性铺数、冷启动鉴权、离线目录、CLI 持久化重启、双实例隔离、端口冲突与零污染停机 |

## 组合入口调度

```powershell
go -C .dev-tools run ./cmd/run-actions --root .. verify-fast
go -C .dev-tools run ./cmd/run-actions --root .. verify-instances-local
go -C .dev-tools run ./cmd/run-actions --root .. verify-all-local
```
