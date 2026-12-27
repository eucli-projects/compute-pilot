> 归属：[开发工具总索引](../../README.md)

# `cmd/eucli-testdata`：确定性测试数据生成器

基于 `.dev-tools/common/testdatagen` 引擎构建的 `compute-pilot` 确定性测试数据生成器，向仓库外的显式隔离目录铺设真实可用的 `server-config.json`、`cli-config.json`（匹配 `cp_<48-hex>` 密钥）、离线多插件静态索引 `store/catalog.json`、工作流模板与可下载样例输出产物，并强制执行路径边界与标记清单（`.eucli-testdata.json`）安全守卫。

## 子命令

- `list [--json]`：列出全部已注册预设与主题原子。
- `generate --out <DIR> [--repo-root <DIR>] [--preset <NAME>] [--topic <NAME>...] [--seed <N>] [--scale <N>] [--listen <ADDR>] [--append|--reset] [--json]`：生成、防重增量追加或重置确定性便携测试数据目录。
- `seed --dir <DIR> [--root <DIR>] [--preset <NAME>] [--topics <a,b>] [--seed <N>] [--listen <ADDR>] [--reset] [--json]`：面向真实 `compute-pilotd` / `compute-pilot` 实机验收（[`verify-inst-server`](../../general-verification-tools/verify-inst-server/README.md)）的便捷入口，自动绑定本机 `file://` 离线目录路径并返回结构化连接摘要。
- `clean --out <DIR> [--repo-root <DIR>] [--json]`（兼容 `--dir` / `--root`）：仅清理含合法 `.eucli-testdata.json` 且位于安全外部边界内的受管目录。

## 内置预设与主题

| 预设 | 主题组合 | 产出内容 |
| --- | --- | --- |
| `baseline-ready` / `minimal` | `base` | `server-config.json`、`cli-config.json` 与标准便携子目录骨架 |
| `multi-plugin-catalog` / `showcase` | `base`, `plugin-catalog`, `sample-outputs` | 在基线上补充 3 插件 × 5 平台离线静态目录 `store/catalog.json`、工作流样例与 `outputs/` 样例文件 |
| `stress` | `base`, `stress` | 基底 + 受控固定种子批量随机样本（支持 `--append` 防重追加） |
| `frozen-corrupt` | `frozen-corrupt-v1` | 冻结截断损坏配置故障样本（独立运行，禁止混用与追加） |

## 常用示例

```powershell
go -C .dev-tools run ./cmd/eucli-testdata list --json
go -C .dev-tools run ./cmd/eucli-testdata generate --out "$env:TEMP\cp-td-demo" --repo-root . --preset showcase --json
go -C .dev-tools run ./cmd/eucli-testdata seed --dir "$env:TEMP\cp-td-live" --root . --preset multi-plugin-catalog --json
go -C .dev-tools run ./cmd/eucli-testdata clean --out "$env:TEMP\cp-td-demo" --repo-root .
```
