> 归属：[文档总索引](README.md)

# 开发、验证与云端 CI

`compute-pilot` 对齐 `eucli-repo-base@0.1.0` 与 `eucli-test-base@0.11.1` 纯 Go 治理底座，按“**轻量本机秒跑（`verify-fast`）、重活 `verify-all` 默认走云端 CI、离线用 `verify-all-local` 兜底**”分层编排验证入口；所有动作以仓库根 `eucli-run.json` 为单一事实源（桌面端入口 `desktop/eucli-run.json` 保留发版契约并统一委托给根动作执行器）。

## 动作分层（`eucli-run` / `cmd/run-actions`）

Windows、Linux 与 macOS 统一通过跨平台纯 Go 动作执行器（`.dev-tools/cmd/run-actions`）或 `eucli-run` 调度，无需维护平台差异脚本：

```powershell
# 轻量入口（默认本机运行）
eucli-run run compute-pilot verify-static          # 并行 verify-static-readonly（Go静态/密钥/文档/SSOT/多栈Lint/超时/造数目录基线/元自检/版本检查）后再串行桌面 atom-app-lint
eucli-run run compute-pilot verify-unit            # Go 竞态单测 + .dev-tools 单测 + Rust 单测 + 桌面构建/单元/属性测试 + app-lint 自测
eucli-run run compute-pilot verify-fast            # verify-static + verify-unit 组合快检
eucli-run run compute-pilot testdata-list          # 列出确定性测试数据生成器（cmd/eucli-testdata）预设与主题

# 重型实机与全量入口（默认经 cmd/ci-route 路由到双平台云端 CI；未提交或未推送时拦截并给出指引）
eucli-run run compute-pilot verify-instances       # 默认走云端双平台 CI 实机验收（离线兜底用 verify-instances-local）
eucli-run run compute-pilot verify-all             # 默认走云端 GitHub Actions CI（低频 30 秒接管，已绿 SHA 秒级复用）

# 本机兜底入口（离线或在当前机器显式执行实机或全量验收）
eucli-run run compute-pilot verify-instances-local # 真实服务端/CLI 实机验收 + 隔离底座 + 造数验收 + 双二进制可复现构建 + 基准 + 占位提示
eucli-run run compute-pilot verify-all-local       # verify-static + verify-unit + verify-instances-local

# 跨平台直接通过纯 Go 执行器调用（无 eucli-run 时适用）
go -C .dev-tools run ./cmd/run-actions --root .. verify-fast
go -C .dev-tools run ./cmd/run-actions --root .. verify-all-local

# 只读 CI 查询与日志归档（低频友好，严禁高频轮询）
eucli-run run compute-pilot ci-status              # 查看最近 5 次云端 CI 状态
eucli-run run compute-pilot ci-watch -- <id>       # 按 30 秒间隔跟踪指定 CI Run（透传退出码）
eucli-run run compute-pilot ci-logs-sync           # 增量拉取最近 100 次云端测试与发版完整日志及耗时索引（cmd/ci-logs）
```

所有 `atom-*` 底层原子均可单独直调；`verify-instances` 与 `verify-all` 经 [`.dev-tools/cmd/ci-route`](../.dev-tools/cmd/ci-route/README.md) 路由到云端 CI，内置防递归守卫（检测到 `GITHUB_ACTIONS=true` 或 `CI=true` 立即拦截），与 `.github/workflows/ci.yml` 互不嵌套。测试数据铺设见 [`.dev-tools/cmd/eucli-testdata`](../.dev-tools/cmd/eucli-testdata/README.md)，实机隔离验收细节见 [`.dev-tools/general-verification-tools/verify-inst-server`](../.dev-tools/general-verification-tools/verify-inst-server/README.md)。

## 双平台云端 CI

[`.github/workflows/ci.yml`](../.github/workflows/ci.yml) 在 `ubuntu-latest` 与 `windows-latest` 上直接调用底层原子与本机编排入口（绝不调用默认走云端的 `verify-all`）：

- **Go & Security**：通过 `cmd/run-actions` 执行 Go 静态检查（主仓与 `.dev-tools` 独立 `.golangci.yml`）、三模式脱敏密钥扫描、`edm` 一跳文档体检、SSOT / 多栈严格 Lint（`LINT-09/10/11`） / 硬编码超时（`AP-01`）基线与体系元自检（含 `SIZE-01`、`CI-01/02`、`ISO-01/02/03`、`TPL-01`），随后运行主仓与 `.dev-tools` 竞态单测及 `verify-instances-local`（覆盖真实服务端/CLI 隔离验收、底座隔离、造数验收、双二进制逐字节可复现构建与性能基准）。
- **Doc Check**：[`.github/workflows/doc-check.yml`](../.github/workflows/doc-check.yml) 独立调用可复用工作流 `eucli-projects/eucli-doc-manager/.github/workflows/reusable-doc-check.yml@main` 执行全仓文档门禁（纯文档改动仅触发本工作流，跳过重型 CI）。
- **Desktop Verify**：版本一致性校验、TypeScript 类型检查与严格类型感知 ESLint、桌面构建/单元/属性测试、`verify-app-lint` 自测，以及 Windows 平台桌面三项静态检查与 Rust 桌面壳单测。
- **Build Go**：交叉构建并上传 `windows-x86_64`、`linux-x86_64`、`linux-aarch64` 三平台的 `compute-pilot` 与 `compute-pilotd` 二进制产物。

<!-- edm-dep: eucli-run.json @ e15dc17fd35e -->
<!-- edm-dep: .github/workflows/ci.yml @ 9f67bfafb79c -->
