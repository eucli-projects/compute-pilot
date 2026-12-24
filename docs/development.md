> 归属：[文档总索引](README.md)

# 开发、验证与云端 CI

`compute-pilot` 按“**轻量本机秒跑、重活 `verify-all` 默认走云端 CI、离线用 `verify-all-local` 兜底**”分层编排验证入口，所有动作以仓库根 `eucli-run.json` 为单一事实源（桌面端入口同步登记在 `desktop/eucli-run.json`）。

## 动作分层（eucli-run）

```powershell
# 轻量入口（默认本机运行）
eucli-run run compute-pilot verify-static          # atom-static-lint + atom-secret-scan + atom-doc-check + atom-version-check
eucli-run run compute-pilot verify-unit            # Go 竞态单测 + .dev-tools 单测 + Rust 单测 + 桌面构建/单元/属性测试 + 密钥扫描与文档体检自测
eucli-run run compute-pilot testdata-list          # 列出确定性测试数据生成器（eucli-testdata）的预设与主题

# 重型实机与全量入口（默认通过 ci-route 路由到双平台云端 CI；未提交或未推送时拦截并给出指引）
eucli-run run compute-pilot verify-instances       # 默认走云端双平台 CI 实机验收（离线/本机兜底用 verify-instances-local）
eucli-run run compute-pilot verify-all             # 默认走云端 GitHub Actions CI（低频 30 秒接管，已绿 SHA 秒级复用）

# 本机兜底入口（离线或在当前机器显式执行实机或全量验收）
eucli-run run compute-pilot verify-instances-local # atom-inst-server（真实 compute-pilotd + compute-pilot 跨平台隔离实机验证）
eucli-run run compute-pilot verify-all-local       # verify-static + verify-unit + verify-instances-local

# 只读 CI 查询（低频友好，严禁 3 秒高频轮询）
eucli-run run compute-pilot ci-status              # 查看最近 5 次云端 CI 状态
eucli-run run compute-pilot ci-watch -- <id>       # 按 30 秒间隔跟踪指定 CI Run（透传退出码）
```

所有 `atom-*` 底层原子均可单独直调；`verify-instances` 与 `verify-all` 经 [`.dev-tools/ci-route`](../.dev-tools/ci-route/README.md) 路由到云端 CI，内置防递归守卫（检测到 `GITHUB_ACTIONS=true` 或 `CI=true` 立即以退出码 `2` 拦截），与 `.github/workflows/ci.yml` 互不嵌套。测试数据铺设见 [`.dev-tools/eucli-testdata`](../.dev-tools/eucli-testdata/README.md)，实机隔离验收细节见 [`.dev-tools/general-verification-tools/verify-inst-server`](../.dev-tools/general-verification-tools/verify-inst-server/README.md)。

## Linux / macOS 动作调度

在 Linux / macOS 下可直接通过 `.dev-tools/run-action.sh` 调度同等动作：

```bash
./.dev-tools/run-action.sh --list
./.dev-tools/run-action.sh testdata-list
./.dev-tools/run-action.sh verify-static
./.dev-tools/run-action.sh verify-unit
./.dev-tools/run-action.sh verify-instances        # 默认走云端 CI
./.dev-tools/run-action.sh verify-instances-local  # 本机实机验收
./.dev-tools/run-action.sh verify-all              # 默认走云端 CI
./.dev-tools/run-action.sh verify-all-local        # 纯本机兜底全量
```

## 双平台云端 CI

[`.github/workflows/ci.yml`](../.github/workflows/ci.yml) 在 `ubuntu-latest` 与 `windows-latest` 上直接调用底层原子（从不调用默认走云端的 `verify-all`）：

- **Go & Security**：主模块与 `.dev-tools` 模块的 `golangci-lint`（共享仓根 `.golangci.yml`）、`gitleaks` 密钥扫描与自测、`edm` 文档体检与自测、主模块与 `.dev-tools` 竞态单测（`go test -count=1 -race ./...`），以及跨平台真实服务端/CLI 隔离验收（`verify-inst-server`，在 `ubuntu-latest` 与 `windows-latest` 双平台执行）。
- **Doc Check**：[`.github/workflows/doc-check.yml`](../.github/workflows/doc-check.yml) 独立调用可复用工作流 `eucli-projects/eucli-doc-manager/.github/workflows/reusable-doc-check.yml@main` 执行全仓文档门禁（纯文档改动仅触发本工作流，跳过重型 CI）。
- **Desktop Verify**：版本一致性校验、TypeScript 类型检查与 ESLint、桌面构建/单元/属性测试，以及 Windows 全量三语言静态检查与 Rust 桌面壳单测。
- **Build Go**：交叉构建并上传 `windows-x86_64`、`linux-x86_64`、`linux-aarch64` 三平台的 `compute-pilot` 与 `compute-pilotd` 二进制产物。

<!-- edm-dep: eucli-run.json @ 4bc83d466c46 -->
<!-- edm-dep: .github/workflows/ci.yml @ 4bc83d466c46 -->
