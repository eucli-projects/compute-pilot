import * as React from 'react'
import { SettingsTabs, type SettingsTabItem } from './components/SettingsTabs'
import type {
  BackendPhase,
  DataDirStatus,
  FwLaunchInfo,
  ManagedServerStatus,
  ServerAccessInfo,
  ServerUpdateCheckResult,
} from './types'

type SettingsTab = 'server' | 'data' | 'diagnostics'

const FALLBACK_SERVER_INDEX_URL =
  'https://raw.githubusercontent.com/eucli-projects/compute-pilot/main/catalog.json'

const SETTINGS_TABS: Array<SettingsTabItem<SettingsTab>> = [
  { id: 'server', label: '服务器管理与更新' },
  { id: 'data', label: '数据目录' },
  { id: 'diagnostics', label: '诊断与日志' },
]

type SettingsPageProps = {
  initialTab?: SettingsTab
  launchInfo: FwLaunchInfo
  initialCommand: string | null
  runtimeCommand: string | null
  dataStatus: DataDirStatus | null
  serverStatus: ManagedServerStatus | null
  updateCheck: ServerUpdateCheckResult | null
  serverAccess: ServerAccessInfo | null
  health: Record<string, unknown> | null
  recentLogs: string[]
  phase: BackendPhase
  busy: boolean
  onCheckUpdate: () => Promise<void> | void
  onDownloadUpdate: () => Promise<void> | void
  onClearManagedBinary: () => Promise<void> | void
  onStartServer: () => Promise<void> | void
  onStopServer: () => Promise<void> | void
  onRestartBackend: () => Promise<void> | void
  onRotateServerApiKey: () => Promise<void> | void
  onNotify: (text: string, tone?: 'success' | 'error') => void
  onPickDataDir: () => Promise<void> | void
  onResetDataDir: () => Promise<void> | void
}

function maskSecret(secret: string): string {
  const s = secret.trim()
  if (!s) return '未生成'
  if (s.length <= 10) return '••••'
  return `${s.slice(0, 6)}••••••••${s.slice(-4)}`
}

function FieldValue({ label, value }: { label: string; value: React.ReactNode }) {
  return (
    <>
      <dt>{label}</dt>
      <dd>{value}</dd>
    </>
  )
}

function sourceText(source?: ManagedServerStatus['binarySource']): string {
  if (source === 'managed') return '便携托管目录（官方在线安装）'
  if (source === 'custom') return '自定义本机路径'
  return '尚未安装'
}

export function SettingsPage(props: SettingsPageProps) {
  const {
    initialTab = 'server',
    launchInfo,
    initialCommand,
    runtimeCommand,
    dataStatus,
    serverStatus,
    updateCheck,
    serverAccess,
    health,
    recentLogs,
    phase,
    busy,
    onCheckUpdate,
    onDownloadUpdate,
    onClearManagedBinary,
    onStartServer,
    onStopServer,
    onRestartBackend,
    onRotateServerApiKey,
    onNotify,
    onPickDataDir,
    onResetDataDir,
  } = props

  const [activeTab, setActiveTab] = React.useState<SettingsTab>(initialTab)
  const [revealKey, setRevealKey] = React.useState(false)

  const copyText = React.useCallback(async (text: string, okMsg: string) => {
    try {
      await navigator.clipboard.writeText(text)
      onNotify(okMsg, 'success')
    } catch {
      onNotify('剪贴板写入受限，请手动展开后复制。', 'error')
    }
  }, [onNotify])
  const effectiveIndexUrl =
    serverStatus?.config.releaseIndexUrl?.trim() ||
    serverStatus?.defaultReleaseIndexUrl ||
    FALLBACK_SERVER_INDEX_URL

  const renderPanel = (tab: SettingsTab, content: React.ReactNode) => (
    <div
      role="tabpanel"
      hidden={activeTab !== tab}
      id={`reference-settings-panel-${tab}`}
      aria-labelledby={`reference-settings-tab-${tab}`}
      className="reference-settings-panel"
    >
      {activeTab === tab ? content : null}
    </div>
  )

  return (
    <section className="reference-settings-page" aria-label="服务器与客户端设置">
      <div className="pilot-shell-container">
        <SettingsTabs items={SETTINGS_TABS} value={activeTab} onChange={setActiveTab} ariaLabel="设置分类" />

        {renderPanel('server', (
          <div className="reference-settings-stack">
            <article className="reference-panel">
              <div className="pilot-panel-header">
                <h2>服务端进程管理（compute-pilotd）</h2>
                <span className={`reference-status-badge reference-status-${phase}`}>
                  {phase === 'ready'
                    ? '运行中'
                    : phase === 'starting'
                      ? '启动中'
                      : phase === 'not_installed'
                        ? '未安装'
                        : phase === 'stopped'
                          ? '已停止'
                          : '异常'}
                </span>
              </div>
              <dl>
                <FieldValue label="当前版本" value={serverStatus?.runningVersion ? `v${serverStatus.runningVersion}` : '未安装'} />
                <FieldValue label="程序来源" value={sourceText(serverStatus?.binarySource)} />
                <FieldValue label="运行路径" value={serverStatus?.binaryPath || '尚未安装'} />
                <FieldValue label="本地接口" value={serverStatus?.httpUrl || '未启动'} />
                <FieldValue label="当前平台" value={serverStatus?.platformKey || 'unknown'} />
              </dl>
              <div className="reference-actions">
                <button type="button" onClick={onStartServer} disabled={busy || phase === 'ready' || !serverStatus?.serverInstalled}>启动服务端</button>
                <button type="button" onClick={onStopServer} disabled={busy || phase === 'stopped' || phase === 'not_installed'}>停止服务端</button>
                <button type="button" onClick={onRestartBackend} disabled={busy || !serverStatus?.serverInstalled}>重启服务端</button>
                {serverStatus?.managedBinaryInstalled ? (
                  <button type="button" onClick={onClearManagedBinary} disabled={busy}>移除本地服务端</button>
                ) : null}
              </div>
            </article>

            <article className="reference-panel">
              <div className="pilot-panel-header">
                <h2>服务端直连接口与长期密钥（供 CLI 直连）</h2>
                <span className={`reference-status-badge ${serverAccess?.api_key_set ? 'reference-status-ready' : 'reference-status-stopped'}`}>
                  {serverAccess?.api_key_set ? '已就绪' : '待启动/升级'}
                </span>
              </div>
              <p className="reference-muted">
                独立命令行工具直接对接运行中的服务端端口（不经过桌面端）。服务端首次启动会自动在自身配置中持久化长期 API 密钥，复制到命令行配置一次即可随时直连遥控与透传任意插件接口。
              </p>
              {serverAccess ? (
                <>
                  <dl className="pilot-update-dl">
                    <FieldValue label="服务端地址" value={<span className="pilot-mono-small">{serverAccess.server_url}</span>} />
                    <FieldValue
                      label="长期 API 密钥"
                      value={
                        <span className="pilot-mono-small">
                          {revealKey ? serverAccess.api_key : maskSecret(serverAccess.api_key)}
                        </span>
                      }
                    />
                    {serverAccess.config_file ? (
                      <FieldValue label="服务端配置" value={<span className="pilot-mono-small">{serverAccess.config_file}</span>} />
                    ) : null}
                  </dl>
                  <div className="reference-actions">
                    <button type="button" onClick={() => setRevealKey(v => !v)} disabled={busy}>
                      {revealKey ? '隐藏密钥' : '显示密钥'}
                    </button>
                    <button
                      type="button"
                      onClick={() => void copyText(serverAccess.server_url, '已复制服务端地址。')}
                      disabled={busy || !serverAccess.server_url}
                    >
                      复制地址
                    </button>
                    <button
                      type="button"
                      onClick={() => void copyText(serverAccess.api_key, '已复制服务端长期 API 密钥。')}
                      disabled={busy || !serverAccess.api_key}
                    >
                      复制密钥
                    </button>
                    <button
                      type="button"
                      className="pilot-btn-accent-inline"
                      onClick={() =>
                        void copyText(
                          `compute-pilot config set --server ${serverAccess.server_url} --api-key ${serverAccess.api_key}`,
                          '已复制 CLI 一键配置命令，粘贴到终端执行即可完成对接。'
                        )
                      }
                      disabled={busy || !serverAccess.api_key}
                    >
                      复制 CLI 配置命令
                    </button>
                    <button type="button" onClick={onRotateServerApiKey} disabled={busy}>
                      重新生成密钥
                    </button>
                  </div>
                </>
              ) : (
                <p className="reference-muted">
                  当前服务端尚未连接或版本早于 v0.4.2；更新并启动服务端后即可在此一键查看、复制或重置长期密钥。
                </p>
              )}
            </article>

            <article className="reference-panel">
              <h2>服务端在线更新</h2>
              <p className="reference-muted">
                已内置官方静态发布索引，无需任何手动填写；点击下方按钮即可检查新版本、校验字节长度与 SHA-256 并自动下载或升级至当前便携数据目录。
              </p>
              <dl className="pilot-update-dl">
                <FieldValue label="更新通道" value="官方静态索引（客户端内置）" />
                <FieldValue label="索引地址" value={<span className="pilot-mono-small">{effectiveIndexUrl}</span>} />
                <FieldValue
                  label="远端版本"
                  value={
                    updateCheck
                      ? !updateCheck.currentVersion
                        ? `v${updateCheck.latestVersion}（可一键安装）`
                        : updateCheck.updateAvailable
                          ? `v${updateCheck.latestVersion}（发现新版）`
                          : `v${updateCheck.latestVersion}（已是最新）`
                      : serverStatus?.config.lastKnownLatest
                        ? `v${serverStatus.config.lastKnownLatest}`
                        : '尚未检查'
                  }
                />
              </dl>

              <div className="reference-actions">
                <button type="button" onClick={onCheckUpdate} disabled={busy}>检查更新</button>
                <button
                  type="button"
                  className="pilot-btn-accent-inline"
                  onClick={onDownloadUpdate}
                  disabled={busy}
                >
                  {serverStatus?.serverInstalled ? '下载并更新服务端' : '一键下载并安装服务端'}
                </button>
              </div>
            </article>
          </div>
        ))}

        {renderPanel('data', (
          <div className="reference-settings-stack">
            <article className="reference-panel">
              <h2>共享数据目录</h2>
              <p className="reference-muted">
                此目录存放服务端配置、各插件私有数据（如余额账本、模型清单）及远程回拉产物；切换后自动重启服务端生效。
              </p>
              <dl>
                <FieldValue label="当前目录" value={dataStatus?.dataDir || '读取中'} />
                <FieldValue label="默认目录" value={dataStatus?.defaultDataDir || '读取中'} />
                <FieldValue
                  label="可写状态"
                  value={
                    dataStatus?.writable
                      ? '可写'
                      : dataStatus?.error
                        ? `不可写（${dataStatus.error}）`
                        : '不可写或未知'
                  }
                />
              </dl>
              <div className="reference-actions">
                <button type="button" onClick={onPickDataDir} disabled={busy}>选择数据目录</button>
                {dataStatus?.configuredDataDir ? (
                  <button type="button" onClick={onResetDataDir} disabled={busy}>恢复默认目录</button>
                ) : null}
              </div>
            </article>
          </div>
        ))}

        {renderPanel('diagnostics', (
          <div className="reference-settings-stack">
            <article className="reference-panel">
              <h2>运行环境与健康快照</h2>
              <dl>
                <FieldValue label="启动来源" value={launchInfo.launched ? 'FW launched' : 'Standalone'} />
                <FieldValue label="窗口模式" value={launchInfo.mode} />
                <FieldValue label="初始命令" value={initialCommand || '无'} />
                <FieldValue label="运行中命令" value={runtimeCommand || '无'} />
              </dl>
              <pre>{JSON.stringify(health, null, 2) || '服务端未连接'}</pre>
            </article>

            <article className="reference-panel">
              <h2>实时服务端日志</h2>
              <pre className="pilot-log-box">
                {recentLogs.length > 0 ? recentLogs.join('\n') : '暂无近期日志'}
              </pre>
            </article>
          </div>
        ))}
      </div>
    </section>
  )
}
