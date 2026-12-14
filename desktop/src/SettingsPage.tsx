import * as React from 'react'
import { SettingsTabs, type SettingsTabItem } from './components/SettingsTabs'
import type {
  BackendPhase,
  DataDirStatus,
  FwLaunchInfo,
  ManagedServerStatus,
  ServerUpdateCheckResult,
} from './types'

type SettingsTab = 'server' | 'data' | 'diagnostics'

const FALLBACK_SERVER_INDEX_URL =
  'https://raw.githubusercontent.com/noelle-silva/compute-pilot/main/catalog.json'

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
  health: Record<string, unknown> | null
  recentLogs: string[]
  phase: BackendPhase
  busy: boolean
  error: string | null
  notice: string | null
  onCheckUpdate: () => Promise<void> | void
  onDownloadUpdate: () => Promise<void> | void
  onClearManagedBinary: () => Promise<void> | void
  onStartServer: () => Promise<void> | void
  onStopServer: () => Promise<void> | void
  onRestartBackend: () => Promise<void> | void
  onPickDataDir: () => Promise<void> | void
  onResetDataDir: () => Promise<void> | void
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
    health,
    recentLogs,
    phase,
    busy,
    error,
    notice,
    onCheckUpdate,
    onDownloadUpdate,
    onClearManagedBinary,
    onStartServer,
    onStopServer,
    onRestartBackend,
    onPickDataDir,
    onResetDataDir,
  } = props

  const [activeTab, setActiveTab] = React.useState<SettingsTab>(initialTab)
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

        {notice ? <div className="pilot-notice-card" role="status">{notice}</div> : null}
        {error ? <div className="reference-error-card" role="alert">{error}</div> : null}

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
              <h2>服务端在线更新</h2>
              <p className="reference-muted">
                已内置官方静态发布索引，无需任何手动填写；点击下方按钮即可检查新版本、校验字节长度与 SHA-256 并自动下载或升级至当前便携数据目录。
              </p>
              <dl className="pilot-update-dl">
                <FieldValue label="更新通道" value="官方静态索引（客户端内置）" />
                <FieldValue label="索引地址" value={<span className="pilot-mono-small">{effectiveIndexUrl}</span>} />
                {serverStatus?.config.lastKnownLatest ? (
                  <FieldValue label="最近检出" value={`v${serverStatus.config.lastKnownLatest}`} />
                ) : null}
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

              {updateCheck ? (
                <div className="pilot-update-card">
                  <div className="pilot-update-head">
                    <strong>
                      {!updateCheck.currentVersion
                        ? `可安装官方版本 v${updateCheck.latestVersion}`
                        : updateCheck.updateAvailable
                          ? `发现新版本 v${updateCheck.latestVersion}`
                          : `当前已是最新版本（v${updateCheck.latestVersion}）`}
                    </strong>
                    <span className="pilot-subtle">
                      {updateCheck.currentVersion ? `当前 v${updateCheck.currentVersion} · ` : ''}{updateCheck.platformKey}
                    </span>
                  </div>
                  {updateCheck.notes ? <p className="pilot-subtle">{updateCheck.notes}</p> : null}
                  {updateCheck.sha256 ? <p className="pilot-mono-small">SHA-256: {updateCheck.sha256}</p> : null}
                </div>
              ) : null}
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
                <FieldValue label="可写状态" value={dataStatus?.writable ? '可写' : '不可写或未知'} />
              </dl>
              {dataStatus?.error ? <p className="reference-error-text">{dataStatus.error}</p> : null}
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
