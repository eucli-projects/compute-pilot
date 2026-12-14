import * as React from 'react'
import type { PilotEndpointInfo, PluginSummary } from './types'

type PluginHostPageProps = {
  plugin: PluginSummary
  endpoint: PilotEndpointInfo | null
  reloadNonce: number
  onBack: () => void
}

export function buildPluginFrameSrc(
  plugin: PluginSummary,
  endpoint: PilotEndpointInfo,
  reloadNonce: number,
): string {
  const base = endpoint.httpUrl.replace(/\/+$/, '')
  const path = plugin.ui_url || `/plugins/${encodeURIComponent(plugin.id)}/ui/`
  const url = new URL(path.startsWith('http') ? path : `${base}${path.startsWith('/') ? '' : '/'}${path}`)
  url.searchParams.set('token', endpoint.token)
  url.searchParams.set('pluginId', plugin.id)
  url.searchParams.set('host', 'desktop')
  if (reloadNonce > 0) {
    url.searchParams.set('v', String(reloadNonce))
  }
  return url.toString()
}

export function PluginHostPage({ plugin, endpoint, reloadNonce, onBack }: PluginHostPageProps) {
  if (!endpoint) {
    return (
      <section className="pilot-plugin-fallback">
        <div className="pilot-empty-surface">
          <p>服务端尚未就绪，暂时无法加载插件「{plugin.name || plugin.id}」的页面。</p>
          <button type="button" className="pilot-btn pilot-btn-soft" onClick={onBack}>
            返回插件中心
          </button>
        </div>
      </section>
    )
  }

  if (!plugin.has_ui || !plugin.ui_url) {
    return (
      <section className="pilot-plugin-fallback">
        <div className="pilot-empty-surface">
          <p>插件「{plugin.name || plugin.id}」当前未提供自托管界面。</p>
          <button type="button" className="pilot-btn pilot-btn-soft" onClick={onBack}>
            返回插件中心
          </button>
        </div>
      </section>
    )
  }

  const src = buildPluginFrameSrc(plugin, endpoint, reloadNonce)

  return (
    <section className="pilot-plugin-host" aria-label={`插件页面 ${plugin.id}`}>
      <iframe
        key={`${plugin.id}:${reloadNonce}`}
        className="pilot-plugin-frame"
        title={`插件页面 - ${plugin.name || plugin.id}`}
        src={src}
        sandbox="allow-scripts allow-same-origin allow-forms allow-popups"
      />
    </section>
  )
}
