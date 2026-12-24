> 归属：[Compute Pilot 总入口](../README.md)

# Compute Pilot 桌面客户端

基于 Fast Window v5 架构（Tauri v2 + React 18 / TypeScript）的**纯轻量外壳**桌面控制台：安装包**不随包夹带** `compute-pilotd` 服务端与任何具体场景插件，全部数据与托管二进制严格隔离在应用自带便携目录中，实现真正的零污染空白首装。

## 核心职责

- **纯外壳与便携隔离**：安装包仅包含桌面客户端外壳与图标资源，不读写系统全局用户目录；首次启动处于干净的「未安装服务端」引导态，支持一键从官方静态发布索引下载并启动服务端。
- **服务端在线更新与生命周期托管**：内置 `compute-pilot` 官方静态发布索引，无需手动填写即可检查新版本、强制校验字节长度与 SHA-256 并自动落盘至当前便携数据目录的 `server/` 子目录，支持启动、停止、重启与移除本地服务端。
- **本机 WebSocket 实时通信**：通过 `ws://127.0.0.1:<port>/ws?token=<sessionToken>` 进行 RPC 调用与实时事件推送（`instances.updated`、`plugins.updated`、`plugin.log`），界面零轮询定时器。
- **统一场景插件中心与内置商店**：服务端启动后默认零插件，首页支持在「已安装插件」与「场景插件商店」之间切换，一键从官方静态插件索引下载校验并热加载独立场景插件；点进任意已安装插件直接渲染其自托管独立界面。
- **Fast Window 商店分发**：客户端本体通过仓库云端工作流 [`.github/workflows/release-app.yml`](../.github/workflows/release-app.yml)（调用 `eucli-projects/release-workflows`）完成校验封装、发布至本仓 Releases 并自动更新 `eucli-projects/fast-window-plugins-download`（与 CLI / 服务端通道独立分开发布；预演 `gh workflow run release-app.yml -f dry_run=true`，正式 `gh workflow run release-app.yml`，可选本地复用 `node <release-workflows>/bin/release.mjs fw-app ...`）。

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
