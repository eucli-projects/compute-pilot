import * as React from 'react'
import type {
  BackendPhase,
  DataDirStatus,
  InstanceSummary,
  InstancesResponse,
  ManagedServerStatus,
  PluginSummary,
  PluginsResponse,
  StoreCatalogResponse,
  StorePluginItem,
} from './types'

const FALLBACK_SERVER_INDEX_URL =
  'https://raw.githubusercontent.com/noelle-silva/compute-pilot/main/catalog.json'

type HomeTab = 'installed' | 'store'

type HomePageProps = {
  phase: BackendPhase
  busy: boolean
  error: string | null
  notice: string | null
  dataStatus: DataDirStatus | null
  serverStatus: ManagedServerStatus | null
  plugins: PluginsResponse | null
  instancesState: InstancesResponse | null
  storeCatalog: StoreCatalogResponse | null
  storeLoading: boolean
  storeError: string | null
  installingPluginId: string | null
  onOpenPlugin: (plugin: PluginSummary) => void
  onOpenExternal: (url: string) => void
  onStopInstance: (pluginId: string, instanceId: string) => void
  onInstallServer: () => void
  onStartServer: () => void
  onStopServer: () => void
  onRestartServer: () => void
  onOpenServerSettings: () => void
  onRefresh: () => void
  onLoadStoreCatalog: (force?: boolean) => void
  onInstallStorePlugin: (pluginId: string) => void
}

function sourceLabel(source?: ManagedServerStatus['binarySource']): string {
  if (source === 'managed') return '便携托管版'
  if (source === 'custom') return '自定义路径'
  return '本地模式'
}

function PluginCard({
  plugin,
  activeCount,
  onOpen,
}: {
  plugin: PluginSummary
  activeCount: number
  onOpen: (plugin: PluginSummary) => void
}) {
  return (
    <button
      type="button"
      className="pilot-plugin-card"
      onClick={() => onOpen(plugin)}
      disabled={!plugin.has_ui}
    >
      <div className="pilot-plugin-card-head">
        <div>
          <div className="pilot-plugin-name">{plugin.name || plugin.id}</div>
          <div className="pilot-plugin-type">
            {plugin.id}{plugin.version ? ` · v${plugin.version}` : ''}
          </div>
        </div>
        <div className="pilot-plugin-badges">
          {activeCount > 0 ? (
            <span className="pilot-pill pilot-pill-success">{activeCount} 运行中</span>
          ) : null}
          <span className="pilot-pill pilot-pill-accent">
            {plugin.has_ui ? '进入控制台 →' : '纯接口插件'}
          </span>
        </div>
      </div>

      {plugin.description ? (
        <p className="pilot-plugin-desc">{plugin.description}</p>
      ) : null}

      <div className="pilot-cap-row">
        {(plugin.tags || []).slice(0, 6).map(tag => (
          <span key={tag} className="pilot-cap-chip">{tag}</span>
        ))}
        {plugin.data_dir ? <span className="pilot-cap-chip pilot-cap-chip-muted">独立数据目录</span> : null}
      </div>
    </button>
  )
}

function StorePluginCard({
  item,
  installedPlugin,
  installing,
  disabled,
  onInstall,
  onOpen,
}: {
  item: StorePluginItem
  installedPlugin?: PluginSummary
  installing: boolean
  disabled: boolean
  onInstall: (pluginId: string) => void
  onOpen: (plugin: PluginSummary) => void
}) {
  const isInstalled = item.installed || Boolean(installedPlugin)
  const installedVer = item.installed_version || installedPlugin?.version || ''
  const actionLabel = installing
    ? '正在下载并热加载...'
    : !item.platform_ready
      ? '暂不支持当前平台'
      : !isInstalled
        ? `一键安装 v${item.version}`
        : item.update_available
          ? `升级至 v${item.version}`
          : '重新安装'

  return (
    <article className="pilot-store-card">
      <div className="pilot-plugin-card-head">
        <div>
          <div className="pilot-plugin-name">{item.name || item.id}</div>
          <div className="pilot-plugin-type">
            {item.id} · {installedVer && installedVer !== item.version
              ? `v${installedVer} → v${item.version}`
              : `v${item.version}`}
          </div>
        </div>
        <div className="pilot-plugin-badges">
          {!item.platform_ready ? (
            <span className="pilot-pill pilot-pill-muted">未适配 {item.platform_key}</span>
          ) : item.update_available ? (
            <span className="pilot-pill pilot-pill-warn">发现新版</span>
          ) : isInstalled ? (
            <span className="pilot-pill pilot-pill-success">已安装最新</span>
          ) : (
            <span className="pilot-pill pilot-pill-accent">可一键安装</span>
          )}
        </div>
      </div>

      {item.description ? (
        <p className="pilot-plugin-desc">{item.description}</p>
      ) : null}

      <div className="pilot-cap-row">
        {(item.tags || []).slice(0, 6).map(tag => (
          <span key={tag} className="pilot-cap-chip">{tag}</span>
        ))}
        <span className="pilot-cap-chip pilot-cap-chip-muted">{item.platform_key}</span>
      </div>

      <div className="pilot-store-actions">
        <button
          type="button"
          className={`pilot-btn ${!isInstalled || item.update_available ? 'pilot-btn-primary' : 'pilot-btn-soft'}`}
          disabled={disabled || installing || !item.platform_ready}
          onClick={() => onInstall(item.id)}
        >
          {actionLabel}
        </button>
        {installedPlugin?.has_ui ? (
          <button
            type="button"
            className="pilot-btn pilot-btn-soft"
            disabled={installing}
            onClick={() => onOpen(installedPlugin)}
          >
            进入控制台 →
          </button>
        ) : null}
      </div>
    </article>
  )
}

function InstanceCard({
  inst,
  busy,
  onOpenExternal,
  onStop,
}: {
  inst: InstanceSummary
  busy: boolean
  onOpenExternal: (url: string) => void
  onStop: (pluginId: string, instanceId: string) => void
}) {
  return (
    <article className="pilot-instance-card">
      <div className="pilot-instance-top">
        <div>
          <div className="pilot-instance-title">
            <span>{inst.title || inst.id}</span>
            <span className={`pilot-pill ${inst.state === 'ready' ? 'pilot-pill-success' : 'pilot-pill-warn'}`}>
              {inst.state}
            </span>
            {(inst.tags || []).map(tag => (
              <span key={tag} className="pilot-pill pilot-pill-muted">{tag}</span>
            ))}
          </div>
          <div className="pilot-instance-meta">
            插件：{inst.plugin_id} · 实例：{inst.id}
            {inst.access_url ? ` · ${inst.access_url}` : ''}
          </div>
        </div>

        <div className="pilot-instance-actions">
          {inst.access_url ? (
            <button
              type="button"
              className="pilot-btn pilot-btn-primary"
              onClick={() => onOpenExternal(inst.access_url!)}
            >
              打开应用
            </button>
          ) : null}
          <button
            type="button"
            className="pilot-btn pilot-btn-danger"
            disabled={busy}
            onClick={() => onStop(inst.plugin_id, inst.id)}
          >
            停止实例
          </button>
        </div>
      </div>

      {inst.metrics && inst.metrics.length > 0 ? (
        <div className="pilot-instance-metrics">
          {inst.metrics.map(m => (
            <div key={m.label} className="pilot-metric">
              <span>{m.label}</span>
              <strong>{m.value}</strong>
            </div>
          ))}
        </div>
      ) : null}
    </article>
  )
}

export function HomePage(props: HomePageProps) {
  const {
    phase,
    busy,
    error,
    notice,
    dataStatus,
    serverStatus,
    plugins,
    instancesState,
    storeCatalog,
    storeLoading,
    storeError,
    installingPluginId,
    onOpenPlugin,
    onOpenExternal,
    onStopInstance,
    onInstallServer,
    onStartServer,
    onStopServer: _onStopServer,
    onRestartServer: _onRestartServer,
    onOpenServerSettings,
    onRefresh,
    onLoadStoreCatalog,
    onInstallStorePlugin,
  } = props

  const [homeTab, setHomeTab] = React.useState<HomeTab>('installed')

  const instances = instancesState?.instances || []
  const pluginList = plugins?.plugins || []
  const pluginById = new Map(pluginList.map(p => [p.id, p]))
  const storeItems = storeCatalog?.plugins || []

  const countForPlugin = (id: string) =>
    instances.filter(inst => inst.plugin_id === id && inst.state !== 'stopped').length

  const openStoreTab = (forceRefresh = false) => {
    setHomeTab('store')
    if (phase === 'ready' && (forceRefresh || (!storeCatalog && !storeLoading))) {
      onLoadStoreCatalog(forceRefresh)
    }
  }

  if (phase === 'not_installed') {
    const indexUrl = serverStatus?.defaultReleaseIndexUrl || FALLBACK_SERVER_INDEX_URL
    return (
      <section className="pilot-home-page" aria-label="首次初始化向导">
        <div className="pilot-shell-container">
          {notice ? <div className="pilot-notice-card" role="status">{notice}</div> : null}
          {error ? <div className="reference-error-card" role="alert">{error}</div> : null}

          <article className="pilot-onboarding-card">
            <span className="pilot-onboarding-kicker">全新空白安装 · 第 1 步 / 共 2 步</span>
            <h1>安装 Compute Pilot 服务端</h1>
            <p className="pilot-subtle">
              Compute Pilot 客户端是纯轻量外壳，不随包内置服务端。点击下方按钮将直接从官方静态发布索引下载服务端、校验字节大小与 SHA-256 完整性，并落盘到本应用独立的便携数据目录后自动启动。
            </p>

            <dl className="pilot-onboarding-dl">
              <dt>官方通道</dt>
              <dd><span className="pilot-mono-small">{indexUrl}</span></dd>
              <dt>当前平台</dt>
              <dd>{serverStatus?.platformKey || 'windows-x86_64'}</dd>
              <dt>便携落点</dt>
              <dd>{dataStatus?.dataDir ? `${dataStatus.dataDir}` : '当前应用便携数据目录'}</dd>
            </dl>

            <div className="pilot-onboarding-actions">
              <button
                type="button"
                className="pilot-btn pilot-btn-primary"
                disabled={busy}
                onClick={onInstallServer}
              >
                {busy ? '正在从官方索引下载并校验服务端...' : '一键下载并启动服务端'}
              </button>
              <button
                type="button"
                className="pilot-btn pilot-btn-soft"
                disabled={busy}
                onClick={onOpenServerSettings}
              >
                数据目录与设置
              </button>
            </div>

            <p className="pilot-onboarding-foot">
              第 2 步：服务端就绪后，首页默认保持零插件状态，你可以前往「场景插件商店」按需一键安装并热加载所需场景插件。
            </p>
          </article>
        </div>
      </section>
    )
  }

  return (
    <section className="pilot-home-page" aria-label="插件中心与实例总览">
      <div className="pilot-shell-container">
        <header className="pilot-hero-strip">
          <div className="pilot-hero-info">
            <h1>场景插件中心</h1>
            <p className="pilot-subtle">
              托管服务端 {serverStatus?.runningVersion ? `v${serverStatus.runningVersion}` : ''} · {sourceLabel(serverStatus?.binarySource)}
              {serverStatus?.httpUrl ? ` · ${serverStatus.httpUrl}` : ''}
            </p>
          </div>

          <div className="pilot-hero-actions">
            {phase === 'stopped' || phase === 'failed' ? (
              <button type="button" className="pilot-btn pilot-btn-primary" disabled={busy} onClick={onStartServer}>
                启动服务端
              </button>
            ) : (
              <button type="button" className="pilot-btn pilot-btn-soft" disabled={busy} onClick={onRefresh}>
                刷新状态
              </button>
            )}
            <button type="button" className="pilot-btn pilot-btn-soft" onClick={onOpenServerSettings}>
              服务端管理与更新
            </button>
          </div>
        </header>

        <div className="pilot-home-tabs-row">
          <div className="reference-settings-toolbar" role="tablist" aria-label="插件视图切换">
            <div className="reference-settings-tabs">
              <button
                type="button"
                role="tab"
                className="reference-settings-tab"
                aria-selected={homeTab === 'installed'}
                onClick={() => setHomeTab('installed')}
              >
                已安装插件 ({pluginList.length})
              </button>
              <button
                type="button"
                role="tab"
                className="reference-settings-tab"
                aria-selected={homeTab === 'store'}
                onClick={() => openStoreTab(false)}
              >
                场景插件商店{storeItems.length > 0 ? ` (${storeItems.length})` : ''}
              </button>
            </div>
          </div>

          {homeTab === 'store' ? (
            <button
              type="button"
              className="pilot-btn pilot-btn-soft"
              disabled={busy || storeLoading || phase !== 'ready'}
              onClick={() => openStoreTab(true)}
            >
              {storeLoading ? '正在拉取静态目录...' : '刷新商店目录'}
            </button>
          ) : null}
        </div>

        {notice ? <div className="pilot-notice-card" role="status">{notice}</div> : null}
        {error ? <div className="reference-error-card" role="alert">{error}</div> : null}

        {homeTab === 'installed' ? (
          <>
            <section className="pilot-section">
              <div className="pilot-section-head">
                <h2>已安装场景插件</h2>
                <span className="pilot-subtle">点击进入对应场景的一站式工作台</span>
              </div>
              {pluginList.length === 0 ? (
                <div className="pilot-empty-surface pilot-empty-cta">
                  <span>暂无已安装的场景插件，可从官方静态索引仓一键下载并热加载。</span>
                  <button
                    type="button"
                    className="pilot-btn pilot-btn-primary"
                    disabled={phase !== 'ready'}
                    onClick={() => openStoreTab(true)}
                  >
                    前往场景插件商店
                  </button>
                </div>
              ) : (
                <div className="pilot-plugin-grid">
                  {pluginList.map(plugin => (
                    <PluginCard
                      key={plugin.id}
                      plugin={plugin}
                      activeCount={countForPlugin(plugin.id)}
                      onOpen={onOpenPlugin}
                    />
                  ))}
                </div>
              )}
            </section>

            {(instances.length > 0 || phase !== 'ready') ? (
              <section className="pilot-section">
                <div className="pilot-section-head">
                  <h2>活跃实例总览</h2>
                  <span className="pilot-subtle">跨插件汇总当前正在运行的远端算力实例</span>
                </div>

                {instances.length === 0 ? (
                  <div className="pilot-empty-surface">
                    {phase === 'stopped'
                      ? 'compute-pilotd 服务端当前已停止，请先点击右上角「启动服务端」。'
                      : '正在连接托管服务端 compute-pilotd...'}
                  </div>
                ) : (
                  <div className="pilot-instance-list">
                    {instances.map(inst => (
                      <InstanceCard
                        key={`${inst.plugin_id}:${inst.id}`}
                        inst={inst}
                        busy={busy}
                        onOpenExternal={onOpenExternal}
                        onStop={onStopInstance}
                      />
                    ))}
                  </div>
                )}
              </section>
            ) : null}
          </>
        ) : (
          <section className="pilot-section">
            <div className="pilot-section-head">
              <h2>官方场景插件商店</h2>
              <span className="pilot-subtle">
                {storeCatalog?.index_url
                  ? `索引源：${storeCatalog.index_url}`
                  : '由 compute-pilotd 直读静态索引，校验字节数与 SHA-256 后自动热加载'}
              </span>
            </div>

            {storeError ? <div className="reference-error-card" role="alert">{storeError}</div> : null}

            {phase !== 'ready' ? (
              <div className="pilot-empty-surface">请先启动 compute-pilotd 服务端，再浏览或安装场景插件。</div>
            ) : storeLoading && storeItems.length === 0 ? (
              <div className="pilot-empty-surface">正在读取官方插件静态索引...</div>
            ) : storeItems.length === 0 ? (
              <div className="pilot-empty-surface">当前静态索引中暂无可用插件，可点击右上角「刷新商店目录」重试。</div>
            ) : (
              <div className="pilot-plugin-grid">
                {storeItems.map(item => (
                  <StorePluginCard
                    key={item.id}
                    item={item}
                    installedPlugin={pluginById.get(item.id)}
                    installing={installingPluginId === item.id}
                    disabled={busy || Boolean(installingPluginId)}
                    onInstall={onInstallStorePlugin}
                    onOpen={onOpenPlugin}
                  />
                ))}
              </div>
            )}
          </section>
        )}
      </div>
    </section>
  )
}
