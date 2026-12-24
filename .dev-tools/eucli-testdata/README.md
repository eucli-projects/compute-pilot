> 归属：[开发工具区](../README.md)

# eucli-testdata：compute-pilot 确定性测试数据生成器

向仓库外的独立隔离目录确定性铺设真实可用的 `compute-pilotd` 与 `compute-pilot` 配置、离线静态插件目录、工作流模板与样例输出产物。同一 `--seed` 在任何平台、任何时间均产出可复现的结果（绝不依赖系统时钟或全局随机源）。

## 快速开始

```powershell
# 查看全部已注册预设与主题
go -C .dev-tools run ./eucli-testdata list --json

# 铺设最小可启动基线态（baseline-ready）
go -C .dev-tools run ./eucli-testdata seed --dir "$env:TEMP\cp-testdata-base" --preset baseline-ready --json

# 铺设多插件离线目录全景（multi-plugin-catalog）
go -C .dev-tools run ./eucli-testdata seed --dir "$env:TEMP\cp-testdata-catalog" --preset multi-plugin-catalog --json

# 安全清理（仅删除含合法 .testdata-manifest.json 的受管目录）
go -C .dev-tools run ./eucli-testdata clean --dir "$env:TEMP\cp-testdata-catalog" --json
```

在 `eucli-run.json` 中已登记 `testdata-list` 快捷入口（`go -C .dev-tools run ./eucli-testdata list`）。

## 子命令

### `list`

列出全部已注册预设（presets）与主题（topics）；支持 `--json` 输出结构化清单。

### `seed`

| 参数 | 说明 |
| --- | --- |
| `--dir <path>` | 目标隔离数据目录（必填；禁止指向仓库根目录、仓库内/上级路径、主目录、当前工作目录或文件系统根） |
| `--preset <name>` | 预设名称；未同时指定 `--topics` 时默认 `baseline-ready` |
| `--topics <a,b>` | 逗号分隔的额外主题名，可与 `--preset` 叠加去重（引擎自动前置 `base`） |
| `--seed <int64>` | 确定性随机种子，默认 `20261211` |
| `--listen <addr>` | 写入配置的默认监听地址，默认 `127.0.0.1:8189` |
| `--root <path>` | `compute-pilot` 仓库根（默认向上自动定位含 `go.mod` 与 `cmd/compute-pilot/release.json` 的目录） |
| `--reset` | 若目标目录已存在且含合法 `.testdata-manifest.json`，清空后重建；非受管目录显式拒绝 |
| `--json` | 输出稳定结构化 JSON（含 `apiKey`、配置路径与主题报告） |

### `clean`

| 参数 | 说明 |
| --- | --- |
| `--dir <path>` | 要清理的受管测试数据目录（必填） |
| `--root <path>` | `compute-pilot` 仓库根（默认向上自动定位） |
| `--json` | 输出稳定结构化 JSON |

安全守卫：`clean` 与 `seed --reset` 均会先做符号链接归一化与路径边界校验，并要求目标目录内存在 `tool == "eucli-testdata"` 且 `target == "compute-pilot"` 的合法 `.testdata-manifest.json`，否则立即拒绝，绝不误删仓库目录或用户目录。

## 预设（presets）与主题（topics）

| 预设 | 主题组合（自动前置 `base`） | 产出内容 |
| --- | --- | --- |
| `baseline-ready` | 仅 `base` | 合法 `server-config.json`、`cli-config.json`（匹配 `cp_<48-hex>` 密钥）与标准便携子目录骨架 |
| `multi-plugin-catalog` | `plugin-catalog`、`sample-outputs` | 在基线上补充本地离线 `store/catalog.json`（将 `plugin_index_url` 指向 `file://`）、工作流样例与可下载样例输出产物 |

| 主题 | 类别 | 职责 |
| --- | --- | --- |
| `base` | `base` | 必备基底：生成 `server-config.json`、`cli-config.json` 与 `installed-plugins/`、`plugins/`、`outputs/`、`logs/`、`workflows/` |
| `plugin-catalog` | `curated` | 生成离线多插件静态索引 `store/catalog.json`（覆盖 `windows-x86_64`、`linux-x86_64`、`linux-aarch64` 等平台）与工作流样例 |
| `sample-outputs` | `curated` | 生成 `outputs/sample-report.txt`、`outputs/sample-metadata.json` 与 `outputs/rescued/sample-rescued.txt` 供 `/api/outputs/*` 真实下载验证 |

## 目录结构

```text
eucli-testdata/
  main.go                   CLI 入口（list / seed / clean）
  main_test.go              CLI 确定性与安全守卫测试
  engine/                   核心引擎：路径守卫、版本读取、清单管理、确定性 PRNG、注册表与编排
  presets/                  预设注册（baseline-ready / multi-plugin-catalog）
  topics/base/              必备基底主题
  topics/plugincatalog/     离线多插件目录与工作流主题
  topics/outputs/           样例输出产物主题
```

真机端到端验收由 [verify-inst-server](../general-verification-tools/verify-inst-server/README.md) 全自动编排调用。

<!-- edm-dep: .dev-tools/eucli-testdata/main.go @ 4bc83d466c46 -->
