> 归属：[长期验证工具](../README.md)

# verify-app-lint：桌面端前端与 Rust 静态检查插槽原子

`verify-app-lint` 对 `compute-pilot` 桌面端（`desktop/`）执行三项静态检查：TypeScript 类型检查、ESLint 类型感知与治理门禁、Rust Tauri 外壳 `clippy`；`--rust-test` 模式复用同一零工作区污染保护执行 Rust 单元测试。Go 静态门禁统一由 [`cmd/verify-static-lint`](../../cmd/verify-static-lint/README.md) 覆盖。

## 运行方式

```powershell
node .dev-tools/general-verification-tools/verify-app-lint/run.mjs
node .dev-tools/general-verification-tools/verify-app-lint/run.mjs --rust-test
```

在仓根 `eucli-run.json` 中分别登记为 `atom-app-lint`（默认模式）与 `atom-test-rust`（`--rust-test` 模式）。

## 覆盖范围

| 序号 | 检查项 | 实际命令 |
| --- | --- | --- |
| 1 | TypeScript 类型检查 | `pnpm --dir desktop run typecheck` |
| 2 | TypeScript / React 广义与治理 Lint | `pnpm --dir desktop run lint` |
| 3 | Rust 桌面外壳 Clippy | `cargo clippy --manifest-path desktop/src-tauri/Cargo.toml --all-targets -- -D warnings` |

`--rust-test` 模式执行 `cargo test --manifest-path desktop/src-tauri/Cargo.toml --bins`。

## 零污染保护策略

执行 `cargo clippy` / `cargo test` 时自动执行三层工作区保护并在结束时强制恢复：

1. **受控 schema 精确还原**：快照并逐字节还原 `desktop/src-tauri/gen/schemas/*.json`，删除运行期间新增的 schema 文件。
2. **缺失前端产物最小占位**：仅当 `desktop/dist/index.html` 缺失时创建临时占位文件，结束后删除自建占位与空目录。
3. **MAX_PATH 规避**：未显式设置 `CARGO_TARGET_DIR` 且 `desktop/src-tauri/target` 路径超过 100 字符时，临时重定向至 `<tmp>/compute-pilot-cargo-target`。

## 自测

```powershell
node --test ".dev-tools/general-verification-tools/verify-app-lint/**/*.test.mjs"
```
