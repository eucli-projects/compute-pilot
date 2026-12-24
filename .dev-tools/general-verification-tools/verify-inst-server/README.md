> 归属：[长期验证工具](../README.md)

# verify-inst-server：服务端与 CLI 隔离实机验证原子

零硬编码路径、零外部租约依赖的跨平台（Windows / Linux）Go 实机验证原子：在系统临时目录中现编真实 `compute-pilotd`、`compute-pilot` 与 `eucli-testdata` 二进制，使用动态空闲回环端口与哨兵主目录，端到端核验服务端冷启动、鉴权、离线目录、CLI 持久化往返、密钥轮换重启、双实例并发隔离、端口冲突拒绝与零污染停机。

## 核验闭环

1. **真实二进制与版本一致**：临时编译 `compute-pilotd`、`compute-pilot` 与 `eucli-testdata`，核对 `--version` 与 `cmd/compute-pilot/release.json` 一致。
2. **确定性数据铺设**：调用 [eucli-testdata](../../eucli-testdata/README.md) 分别向独立临时目录铺设 Alpha（`multi-plugin-catalog`）与 Beta（`baseline-ready`），断言生成独立密钥与受管清单。
3. **Alpha 冷启动与 HTTP 核验**：拉起真实 `compute-pilotd`，等待 `[compute-pilotd] READY` 并校验 `/api/health`、`401` 鉴权边界、离线 `file://` `/api/store/catalog`（零外网访问）、`/api/outputs/*` 样例下载与非法路径 `400` 拦截。
4. **真实 CLI 端到端与持久化重启**：在独立 CLI 数据目录执行 `config set` / `config show`（校验不回显明文密钥）/`ping` / `plugins` / `status` / `guide`；随后触发 `POST /api/server/access/rotate` 轮换密钥，验证旧密钥立即失效（CLI 退出码 `4`）、重启 `compute-pilotd` 后新密钥依然生效。
5. **双实例并发隔离与端口冲突拒绝**：同时拉起 Beta 实例，验证双实例端口与配置文件完全独立、跨实例密钥互相返回 `401`；再尝试占用 Alpha 端口启动第三实例，断言显式非零退出且绝不误报 `READY`。
6. **停机释放、离线语义与零污染守卫**：优雅停机并确认端口全部释放；断言停机后 CLI `ping` 返回退出码 `3`（`ExitUnavailable`，不暗中拉起服务端）；调用 `eucli-testdata clean` 回收受管目录；最后校验全部哨兵主目录（`HOME` / `USERPROFILE` / `APPDATA` / `LOCALAPPDATA` / `XDG_*`）零写入、仓库 `data/` 与 `git status` 零改动。

## 运行方式

```powershell
# 直接执行底层原子
go -C .dev-tools run ./general-verification-tools/verify-inst-server -root ..

# 通过 eucli-run 执行本机实机验收或云端路由
eucli-run run compute-pilot atom-inst-server
eucli-run run compute-pilot verify-instances-local
eucli-run run compute-pilot verify-instances
```

Linux / macOS 可使用 `./.dev-tools/run-action.sh verify-instances-local`。

## 参数

| 参数 | 说明 |
| --- | --- |
| `-root <repoRoot>` | `compute-pilot` 仓库根目录（必须包含 `go.mod` 与服务端/CLI 入口源码） |
| `-timeout <duration>` | 单次实机验证总超时（默认 `3m`） |
| `-keep-temp` | 保留临时隔离目录以便排障（默认退出时自动清理） |

## 自测

```powershell
go -C .dev-tools test -count=1 -race ./general-verification-tools/verify-inst-server/...
```

<!-- edm-dep: .dev-tools/general-verification-tools/verify-inst-server/verifier.go @ 4bc83d466c46 -->
