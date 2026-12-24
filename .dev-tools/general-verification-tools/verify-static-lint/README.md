> 归属：[长期验证工具](../README.md)

# verify-static-lint：三语言统一静态检查原子

`verify-static-lint` 对 `compute-pilot` 执行一次性三语言静态检查：TypeScript 类型与广义 Lint（`desktop/`）、Go 主仓与 `.dev-tools` 广义 Lint、Rust 桌面外壳广义 Lint。默认模式依次执行 4 项检查；`--rust-test` 模式复用同一零污染保护执行 Rust 桌面壳单测。任一步失败立即非零退出。

## 运行方式

在仓库根执行：

```powershell
node .dev-tools/general-verification-tools/verify-static-lint/run.mjs
node .dev-tools/general-verification-tools/verify-static-lint/run.mjs --rust-test
```

在 `eucli-run.json` 中分别登记为 `atom-static-lint`（默认模式）与 `atom-test-rust`（`--rust-test` 模式）。

## 4 项静态检查（默认模式）

| 序号 | 检查项 | 实际命令 |
| --- | --- | --- |
| 1 | TypeScript 类型检查 | `pnpm run typecheck`（cwd=`desktop`） |
| 2 | TypeScript / React 广义 Lint | `pnpm run lint`（cwd=`desktop`） |
| 3 | Go 主仓与 `.dev-tools` 广义 Lint | `golangci-lint config verify --config .golangci.yml` + 主仓 `golangci-lint run --config .golangci.yml --max-issues-per-linter=0 --max-same-issues=0 ./...` + `.dev-tools` `golangci-lint run --config ../.golangci.yml --max-issues-per-linter=0 --max-same-issues=0 ./...` |
| 4 | Rust 桌面外壳广义 Lint | `cargo clippy --manifest-path desktop/src-tauri/Cargo.toml --all-targets -- -D warnings` |

`--rust-test` 模式执行 `cargo test --manifest-path desktop/src-tauri/Cargo.toml --bins`。

## 零污染保护策略

执行 `cargo clippy` / `cargo test` 时，`tauri-build` 会重生成受控 schema 且要求前端构建入口存在。本原子在 Rust 阶段外围做三层保护并在 `finally` 语义中强制回收：

1. **受控 schema 精确还原**：运行前记录 `desktop/src-tauri/gen/schemas/*.json` 原始字节；运行后逐字节还原改动并删除本次新增的 schema 文件。
2. **缺失前端产物最小占位**：仅当 `desktop/dist/index.html` 缺失时创建最小占位 HTML，结束后删除自建占位与空目录；已存在的真实构建产物一律不碰。
3. **MAX_PATH 规避**：未显式设置 `CARGO_TARGET_DIR` 且 `desktop/src-tauri/target` 路径长度超过 100 字符时，临时重定向 `CARGO_TARGET_DIR` 至 `<tmp>/compute-pilot-cargo-target`。

## 退出码

- `0`：全部检查通过（或 `-h` / `--help`）。
- `1`：未知参数、命令无法启动、任一检查非零退出或零污染恢复失败。

<!-- edm-dep: .dev-tools/general-verification-tools/verify-static-lint/run.mjs @ 0feca6398584 -->
