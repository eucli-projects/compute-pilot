> 归属：[项目总入口](../README.md)

# .dev-tools：开发工具区

本目录存放 `compute-pilot` 仓库级开发与验证工具（与产品源码物理隔离），其中 Go 子工具由独立零第三方依赖模块 `.dev-tools/go.mod` 管理。

## 目录内容

| 内容 | 职责说明 | 什么时候必读 |
| :--- | :--- | :--- |
| [ci-route](ci-route/README.md) | 零依赖重型验证云端 CI 路由器：核验分支干净且已推送后自动接管或触发 GitHub Actions CI（低频 30 秒等待），未推送时给出推送或 `verify-all-local` 指引 | 理解 `verify-all` 默认走云端 CI 与防递归/防误推守卫时 |
| `general-verification-tools/` | 长期验证原子：三语言静态检查（`verify-static-lint`）与全量密钥扫描（`verify-secret-scan`） | 排查静态门禁、密钥扫描或新增验证原子时 |
| `run-action.sh` | Linux/macOS 统一动作调度器：读取仓库根 `eucli-run.json` 执行底层原子与薄封装动作 | 在 Linux/macOS 上运行 `verify-static`、`verify-unit`、`verify-all` 或 `verify-all-local` 时 |
| `release-server.mjs` | 服务端本体离线交叉编译、打包自检与发布脚本（委托 `eucli-release`） | 预演或正式发布 `compute-pilotd` 服务端时 |
| `adapter.toml` | 供 `eucli-cf` 在开分支时按模板渲染当前分支专属 `desktop/launch/launch.local.json`（不入 Git） | 调整分支隔离配置模板时 |
