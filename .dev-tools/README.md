> 归属：[项目总入口](../README.md)

# .dev-tools：开发工具区

本目录存放 `compute-pilot` 仓库级开发与验证工具（与产品源码物理隔离），其中 Go 子工具由独立零第三方依赖模块 `.dev-tools/go.mod` 管理。

## 目录内容

| 内容 | 职责说明 | 什么时候必读 |
| :--- | :--- | :--- |
| [ci-route](ci-route/README.md) | 零依赖重型验证云端 CI 路由器：核验分支干净且已推送后自动接管或触发 GitHub Actions CI（低频 30 秒等待），未推送时给出推送或 `verify-all-local` 指引 | 理解 `verify-all` / `verify-instances` 默认走云端 CI 与防递归/防误推守卫时 |
| [eucli-testdata](eucli-testdata/README.md) | 确定性测试数据生成器：支持 `list` / `seed` / `clean`，为隔离 `compute-pilotd` / `compute-pilot` 铺设 `baseline-ready` 与 `multi-plugin-catalog` 预设并内置受管目录安全守卫 | 铺设确定性隔离测试数据或扩展测试数据主题/预设时 |
| [general-verification-tools](general-verification-tools/README.md) | 长期验证原子：三语言静态检查（[verify-static-lint](general-verification-tools/verify-static-lint/README.md)）、全量密钥扫描（[verify-secret-scan](general-verification-tools/verify-secret-scan/README.md)）、静态文档体检（[verify-doc-check](general-verification-tools/verify-doc-check/README.md)）与服务端/CLI 实机隔离验收（[verify-inst-server](general-verification-tools/verify-inst-server/README.md)） | 排查静态门禁、密钥扫描、文档门禁、实机验证或新增验证原子时 |
| `run-action.sh` | Linux/macOS 统一动作调度器：读取仓库根 `eucli-run.json` 执行底层原子与薄封装动作 | 在 Linux/macOS 上运行 `verify-static`、`verify-unit`、`verify-instances-local`、`verify-all` 或 `verify-all-local` 时 |
| `adapter.toml` | 供 `eucli-cf` 在开分支时按模板渲染当前分支专属 `desktop/launch/launch.local.json`（不入 Git） | 调整分支隔离配置模板时 |

<!-- edm-dep: .dev-tools/adapter.toml @ 97823f5cda70 -->
