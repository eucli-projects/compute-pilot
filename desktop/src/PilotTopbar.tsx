import * as React from 'react'
import type { AppPage } from './types'

type WindowControlActions = {
  minimize: () => Promise<void> | void
  toggleMaximize: () => Promise<void> | void
  closeToTray: () => Promise<void> | void
}

type PilotTopbarProps = {
  page: AppPage
  standalone: boolean
  phase: 'starting' | 'ready' | 'stopped' | 'failed'
  serverVersion: string
  activeInstanceCount: number
  onBack: () => void
  onOpenSettings: () => void
  onReloadPlugin?: () => void
  onStartDragging: () => Promise<void> | void
  windowActions: WindowControlActions
}

function run(action: () => Promise<void> | void) {
  Promise.resolve(action()).catch(() => {})
}

function IconSettings() {
  return (
    <svg aria-hidden="true" viewBox="0 0 24 24" width="17" height="17">
      <path fill="currentColor" d="M19.4 13.5c.1-.5.1-1 .1-1.5s0-1-.1-1.5l2-1.5-2-3.5-2.4 1a8 8 0 0 0-2.6-1.5L14 2h-4l-.4 3a8 8 0 0 0-2.6 1.5l-2.4-1-2 3.5 2 1.5a9 9 0 0 0 0 3l-2 1.5 2 3.5 2.4-1a8 8 0 0 0 2.6 1.5l.4 3h4l.4-3a8 8 0 0 0 2.6-1.5l2.4 1 2-3.5-2-1.5ZM12 15.5A3.5 3.5 0 1 1 12 8a3.5 3.5 0 0 1 0 7.5Z" />
    </svg>
  )
}

function IconBack() {
  return (
    <svg aria-hidden="true" viewBox="0 0 24 24" width="18" height="18">
      <path fill="currentColor" d="M15.7 5.3a1 1 0 0 1 0 1.4L10.4 12l5.3 5.3a1 1 0 1 1-1.4 1.4l-6-6a1 1 0 0 1 0-1.4l6-6a1 1 0 0 1 1.4 0Z" />
    </svg>
  )
}

function IconRefresh() {
  return (
    <svg aria-hidden="true" viewBox="0 0 24 24" width="16" height="16">
      <path fill="currentColor" d="M17.65 6.35A7.96 7.96 0 0 0 12 4a8 8 0 1 0 7.75 10h-2.1A6 6 0 1 1 12 6c1.66 0 3.14.69 4.22 1.78L13 11h7V4l-2.35 2.35Z" />
    </svg>
  )
}

function WindowControls({ actions }: { actions: WindowControlActions }) {
  return (
    <div className="reference-window-controls" data-window-controls="true" aria-label="窗口控制">
      <button type="button" aria-label="最小化" onClick={() => run(actions.minimize)}>
        <span aria-hidden="true">-</span>
      </button>
      <button type="button" aria-label="最大化或还原" onClick={() => run(actions.toggleMaximize)}>
        <span aria-hidden="true">□</span>
      </button>
      <button type="button" className="reference-close-button" aria-label="关闭到托盘" onClick={() => run(actions.closeToTray)}>
        <span aria-hidden="true">×</span>
      </button>
    </div>
  )
}

function phaseLabel(phase: PilotTopbarProps['phase']): string {
  switch (phase) {
    case 'ready':
      return '服务端在线'
    case 'starting':
      return '服务端启动中'
    case 'stopped':
      return '服务端已停止'
    case 'failed':
      return '服务端异常'
  }
}

export function PilotTopbar(props: PilotTopbarProps) {
  const {
    page,
    standalone,
    phase,
    serverVersion,
    activeInstanceCount,
    onBack,
    onOpenSettings,
    onReloadPlugin,
    onStartDragging,
    windowActions,
  } = props

  const onPointerDown = React.useCallback((event: React.PointerEvent<HTMLElement>) => {
    if (event.button !== 0) return
    const target = event.target as HTMLElement | null
    if (target?.closest('button, a, input, textarea, select, [role="button"], [data-window-controls="true"]')) return
    run(onStartDragging)
  }, [onStartDragging])

  const title =
    page.view === 'settings'
      ? '设置与服务器管理'
      : page.view === 'plugin'
        ? (page.plugin.name || page.plugin.id)
        : 'Compute Pilot'

  return (
    <header className="reference-topbar" data-area="topbar" onPointerDown={onPointerDown}>
      {page.view !== 'home' ? (
        <button type="button" className="reference-icon-button" onClick={onBack} aria-label="返回插件中心">
          <IconBack />
        </button>
      ) : null}

      <div className="reference-topbar-title" aria-live="polite">{title}</div>

      {page.view === 'plugin' && page.plugin.version ? (
        <span className="pilot-kind-pill">v{page.plugin.version}</span>
      ) : null}

      <div className="reference-topbar-spacer" />

      <div className={`pilot-topbar-status pilot-topbar-status-${phase}`}>
        <span className="pilot-status-dot" aria-hidden="true" />
        <span>{phaseLabel(phase)}</span>
        <span className="pilot-topbar-ver">v{serverVersion}</span>
        {activeInstanceCount > 0 ? (
          <span className="pilot-topbar-count">{activeInstanceCount} 实例运行中</span>
        ) : null}
      </div>

      {page.view === 'plugin' && onReloadPlugin ? (
        <button type="button" className="reference-icon-button" onClick={onReloadPlugin} aria-label="刷新插件页面" title="刷新插件页面">
          <IconRefresh />
        </button>
      ) : null}

      {page.view !== 'settings' ? (
        <button type="button" className="reference-icon-button" onClick={onOpenSettings} aria-label="服务器与设置" title="服务器与设置">
          <IconSettings />
        </button>
      ) : null}

      {standalone ? <WindowControls actions={windowActions} /> : null}
    </header>
  )
}
