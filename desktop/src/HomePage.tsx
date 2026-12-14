import * as React from 'react'
import type {
  InstanceSummary,
  InstancesResponse,
  ManagedServerStatus,
  PluginSummary,
  PluginsResponse,
} from './types'

type HomePageProps = {
  phase: 'starting' | 'ready' | 'stopped' | 'failed'
  busy: boolean
  error: string | null
  serverStatus: ManagedServerStatus | null
  plugins: PluginsResponse | null
  instancesState: InstancesResponse | null
  onOpenPlugin: (plugin: PluginSummary) => void
  onOpenExternal: (url: string) => void
  onStopInstance: (pluginId: string, instanceId: string) => void
  onStartServer: () => void
  onStopServer: () => void
  onRestartServer: () => void
  onOpenServerSettings: () => void
  onRefresh: () => void
}

function sourceLabel(source?: ManagedServerStatus['binarySource']): string {
  if (source === 'managed') return '已下载更新版'
  if (source === 'custom') return '自定义路径'
  if (source === 'bundled') return '内置版本'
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
    serverStatus,
    plugins,
    instancesState,
    onOpenPlugin,
    onOpenExternal,
    onStopInstance,
    onStartServer,
    onStopServer: _onStopServer,
    onRestartServer: _onRestartServer,
    onOpenServerSettings,
    onRefresh,
  } = props

  const instances = instancesState?.instances || []
  const pluginList = plugins?.plugins || []

  const countForPlugin = (id: string) =>
    instances.filter(inst => inst.plugin_id === id && inst.state !== 'stopped').length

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

        {error ? <div className="reference-error-card" role="alert">{error}</div> : null}

        <section className="pilot-section">
          <div className="pilot-section-head">
            <h2>已安装场景插件</h2>
            <span className="pilot-subtle">点击进入对应场景的一站式工作台</span>
          </div>
          {pluginList.length === 0 ? (
            <div className="pilot-empty-surface">暂无已安装的场景插件</div>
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
      </div>
    </section>
  )
}
