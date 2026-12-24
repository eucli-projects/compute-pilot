> 归属：[长期验证工具](../README.md)

# verify-secret-scan：静态密钥扫描原子

以仓库根 `.gitleaks.toml` 为唯一配置，对工作树、git 暂存区与全量提交历史执行静态密钥扫描；全部命令强制携带 `--config`、`--no-banner` 与 `--redact`，命中内容在输出中脱敏。

## 运行方式

在仓库根执行：

```powershell
node .dev-tools/general-verification-tools/verify-secret-scan/run.mjs
node .dev-tools/general-verification-tools/verify-secret-scan/run.mjs --mode staged
```

在 `eucli-run.json` 中登记为 `atom-secret-scan`（扫描执行）与 `atom-test-secret-scan`（契约与负向反证单测）。

## 参数

| 参数 | 说明 | 默认值 |
| --- | --- | --- |
| `--mode <mode>` | 扫描范围：`all`（依次执行 `dir` → `staged` → `git`）、`dir`、`staged`、`git` | `all` |
| `--root <dir>` | 目标仓库根（必须同时存在 `go.mod` 与 `.gitleaks.toml`，否则拒绝） | 脚本上溯 3 级 |
| `--gitleaks-bin <path>` | `gitleaks` 可执行路径（优先级：`--gitleaks-bin` > `GITLEAKS_BIN` > `PATH`） | 自动查找 |
| `-h` / `--help` | 打印用法并以退出码 `0` 退出 | — |

## 三大扫描模式

| 模式 | 实际命令 | 用途 |
| --- | --- | --- |
| `dir` | `gitleaks dir --config <cfg> --no-banner --redact <root>` | 扫描当前工作树文件 |
| `staged` | `gitleaks git --config <cfg> --no-banner --redact --staged <root>` | 扫描 git 暂存区变更 |
| `git` | `gitleaks git --config <cfg> --no-banner --redact --log-opts=--all <root>` | 扫描全量历史提交 |

## 自测与负向反证

```powershell
node --test ".dev-tools/general-verification-tools/verify-secret-scan/**/*.test.mjs"
```

单测校验参数解析、命令构造与仓库根断言，并在 `os.tmpdir()` 中运行期拼接合成高置信度陷阱凭据，用真实 `gitleaks` 与仓根 `.gitleaks.toml` 断言：必须以非 0 拦下，且标准输出/错误输出绝不泄露凭据明文（验证 `--redact` 生效），结束后清理临时目录。

<!-- edm-dep: .dev-tools/general-verification-tools/verify-secret-scan/run.mjs @ 1a71362fd713 -->
