> 归属：[Compute Pilot 总入口](../README.md)

# Compute Pilot 桌面客户端

基于 Fast Window v5 架构（Tauri v2 + React 18 / TypeScript）的**纯轻量外壳**桌面控制台：安装包**不随包夹带** `compute-pilotd` 服务端与任何具体场景插件，全部数据与托管二进制严格隔离在应用自带便携目录中，实现真正的零污染空白首装。

## 核心职责

- **纯外壳与便携隔离**：安装包仅包含桌面客户端外壳与图标资源，不读写系统全局用户目录；首次启动处于干净的「未安装服务端」引导态，支持一键从官方静态发布索引下载并启动服务端。
- **服务端在线更新与生命周期托管**：内置 `compute-pilot` 官方静态发布索引（根目录 `catalog.json`，由 [`.github/workflows/release-server.yml`](../.github/workflows/release-server.yml) 自动更新），无需手动填写即可检查新版本、强制校验字节长度与 SHA-256 并自动落盘至当前便携数据目录的 `server/` 子目录，支持启动、停止、重启与移除本地服务端。
- **本机 WebSocket 实时通信**：通过 `ws://127.0.0.1:<port>/ws?token=<sessionToken>` 进行 RPC 调用与实时事件推送（`instances.updated`、`plugins.updated`、`plugin.log`），界面零轮询定时器。
- **统一场景插件中心与内置商店**：服务端启动后默认零插件，首页支持在「已安装插件」与「场景插件商店」之间切换，一键从官方静态目录索引仓（`eucli-projects/compute-pilot-plugins`，纯静态 `catalog.json`）拉取各独立插件仓（如 `eucli-projects/colab-comfyui-cp-plugin`）发布的插件包并校验热加载；点进任意已安装插件直接渲染其自托管独立界面。
- **独立发布通道（3 条解耦流水线）**：
  - **桌面客户端（`compute-pilot-desktop`）**：使用 `pnpm --dir desktop run apps:bump` 同步升版，默认云端手动触发 [`.github/workflows/release-app.yml`](../.github/workflows/release-app.yml)（调用 `eucli-projects/fast-window-release-workflows/.github/workflows/release-fw-app.yml@main`），发布至本仓 Releases 并自动更新 `eucli-projects/fast-window-plugins-download` 的 `catalog.json`（预演 `gh workflow run release-app.yml -f dry_run=true`，正式 `gh workflow run release-app.yml`）。
  - **微内核服务端（`compute-pilotd`）**：版本源 `internal/protocol/types.go`（`ServerVersion`），默认云端手动触发 [`.github/workflows/release-server.yml`](../.github/workflows/release-server.yml)（调用 `eucli-projects/compute-pilot-release-workflows/.github/workflows/release-cp-server.yml@main`），发至本仓 Release（tag `compute-pilotd-v<version>`）并自动原子更新本仓根目录 `catalog.json`（预演 `gh workflow run release-server.yml -f dry_run=true`，正式 `gh workflow run release-server.yml`）。
  - **薄客户端命令行（`compute-pilot`）**：版本源 `internal/protocol/types.go`（`ServerVersion`）与 `cmd/compute-pilot/release.json`（须同步一致），默认云端手动触发 [`.github/workflows/release-cli.yml`](../.github/workflows/release-cli.yml)（调用 `eucli-projects/eucli-cli-release-workflows/.github/workflows/release-cli.yml@main`），发至本仓 Release 并更新 `eucli-projects/eucli-cli-release` 的 `catalog.json`（预演 `gh workflow run release-cli.yml -f dry_run=true`，正式 `gh workflow run release-cli.yml`）。
  - **可选本地发布**：分别复用对应领域发布仓 CLI 并通过 `--core <release-workflows>` 指向通用内核（`bin/cp-release.mjs server` / `bin/cli-release.mjs` / `bin/fw-release.mjs app`；正式发布需提供对应 `GITHUB_TOKEN`，跨仓更新索引时另需 `INDEX_REPO_TOKEN`）。

## 常用开发命令

```powershell
pnpm install
pnpm run build:backend
pnpm run typecheck
pnpm run lint
pnpm run test
pnpm run build:ui
pnpm run build:app
```

## 本地配置说明

- [dev/README.md](dev/README.md)：本机编译输出与打包目录重定向配置。
- [launch/README.md](launch/README.md)：多实例与开发端口本地启动配置。
