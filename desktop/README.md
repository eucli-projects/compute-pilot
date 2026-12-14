> 归属：[Compute Pilot 总入口](../README.md)

# Compute Pilot 桌面客户端

基于 Fast Window v5 架构（Tauri v2 + React 18 / TypeScript + 托管 `compute-pilotd` Go 侧车）的跨平台桌面控制台，负责服务端进程托管、在线更新、全局实例总览与插件自托管界面承载。

## 核心职责

- **托管服务端生命周期**：启动客户端时自动解析并拉起 `compute-pilotd`（优先级：自定义路径 > 托管更新目录 > 客户端内置侧车），支持在设置中一键启动、停止、重启与还原内置版本。
- **服务端下载与在线更新**：支持配置静态发布索引 JSON（如 GitHub Releases 静态索引），检查远端新版本、校验 SHA-256 并自动停服替换升级。
- **本机 WebSocket 实时通信**：通过 `ws://127.0.0.1:<port>/ws?token=<sessionToken>` 进行 RPC 调用与实时事件推送（`instances.updated`、`plugin.log`），界面零轮询定时器。
- **统一场景插件中心与自托管 UI 承载**：首页汇总所有已安装场景插件当前运行中的活跃实例与插件卡片；点进任意插件直接渲染该插件自带的一站式独立页面，客户端宿主零硬编码具体业务表单。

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
