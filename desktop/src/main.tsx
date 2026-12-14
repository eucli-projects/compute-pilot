import * as React from 'react'
import { createRoot } from 'react-dom/client'
import { invoke } from '@tauri-apps/api/core'
import { listen } from '@tauri-apps/api/event'
import { getCurrentWindow } from '@tauri-apps/api/window'
import {
  checkServerUpdate,
  clearManagedServerBinary,
  createDirectClient,
  downloadServerUpdate,
  fetchServerStatus,
  isTauriRuntime,
  openExternalUrl,
  readDevEndpoint,
  resetConfiguredDataDir,
  startManagedServer,
  stopManagedServer,
} from './directClient'
import { HomePage } from './HomePage'
import { PilotTopbar } from './PilotTopbar'
import { PluginHostPage } from './PluginHostPage'
import { SettingsPage } from './SettingsPage'
import type {
  AppPage,
  BackendPhase,
  DataDirStatus,
  DirectClient,
  FwLaunchInfo,
  InstancesResponse,
  ManagedServerStatus,
  PluginSummary,
  PluginsResponse,
  ServerUpdateCheckResult,
  StoreCatalogResponse,
} from './types'
import { DEFAULT_LAUNCH_INFO } from './types'
import { installExternalLinkGuard } from './externalLinkGuard'
import './styles.css'

function currentAppWindow() {
  return isTauriRuntime() ? getCurrentWindow() : null
}

function errorMessage(error: unknown, fallback: string): string {
  return String((error as { message?: string })?.message || error || fallback)
}

type ToastNotice = {
  id: number
  text: string
}

function App() {
  const [page, setPage] = React.useState<AppPage>({ view: 'home' })
  const [pluginReloadNonce, setPluginReloadNonce] = React.useState(0)
  const [launchInfo, setLaunchInfo] = React.useState<FwLaunchInfo>(DEFAULT_LAUNCH_INFO)
  const [initialCommand, setInitialCommand] = React.useState<string | null>(null)
  const [runtimeCommand, setRuntimeCommand] = React.useState<string | null>(null)
  const [dataStatus, setDataStatus] = React.useState<DataDirStatus | null>(null)
  const [serverStatus, setServerStatus] = React.useState<ManagedServerStatus | null>(null)
  const [updateCheck, setUpdateCheck] = React.useState<ServerUpdateCheckResult | null>(null)
  const [plugins, setPlugins] = React.useState<PluginsResponse | null>(null)
  const [instancesState, setInstancesState] = React.useState<InstancesResponse | null>(null)
  const [storeCatalog, setStoreCatalog] = React.useState<StoreCatalogResponse | null>(null)
  const [storeLoading, setStoreLoading] = React.useState(false)
  const [storeError, setStoreError] = React.useState<string | null>(null)
  const [installingPluginId, setInstallingPluginId] = React.useState<string | null>(null)
  const [health, setHealth] = React.useState<Record<string, unknown> | null>(null)
  const [recentLogs, setRecentLogs] = React.useState<string[]>([])
  const [client, setClient] = React.useState<DirectClient | null>(null)
  const [phase, setPhase] = React.useState<BackendPhase>('starting')
  const [busy, setBusy] = React.useState(false)
  const [error, setError] = React.useState<string | null>(null)
  const [toast, setToast] = React.useState<ToastNotice | null>(null)
  const toastSeqRef = React.useRef(0)
  const readyRef = React.useRef(false)

  const setNotice = React.useCallback((text: string | null) => {
    if (!text) {
      setToast(null)
      return
    }
    toastSeqRef.current += 1
    setToast({ id: toastSeqRef.current, text })
  }, [])

  const markAppReady = React.useCallback(() => {
    if (readyRef.current) return
    readyRef.current = true
    if (!isTauriRuntime()) return
    void invoke('app_ready').catch(() => {})
  }, [])

  const syncServerStatus = React.useCallback((next: ManagedServerStatus | null) => {
    if (!next) return
    setServerStatus(next)
  }, [])

  const refreshHostState = React.useCallback(async (): Promise<{
    data: DataDirStatus | null
    server: ManagedServerStatus | null
  }> => {
    if (!isTauriRuntime()) {
      const endpoint = await readDevEndpoint().catch(() => null)
      const next: DataDirStatus | null = endpoint
        ? {
            dataDir: endpoint.dataDir,
            defaultDataDir: endpoint.dataDir,
            configuredDataDir: endpoint.dataDir,
            writable: true,
            error: null,
          }
        : null
      setDataStatus(next)
      return { data: next, server: null }
    }
    const [nextData, nextServer] = await Promise.all([
      invoke<DataDirStatus>('data_dir_status').catch(() => null),
      fetchServerStatus().catch(() => null),
    ])
    setDataStatus(nextData)
    syncServerStatus(nextServer)
    return { data: nextData, server: nextServer }
  }, [syncServerStatus])

  const loadSnapshot = React.useCallback(async (activeClient: DirectClient) => {
    const [nextPlugins, nextInstances, nextHealth, nextLogs] = await Promise.all([
      activeClient.request<PluginsResponse>('pilot.plugins'),
      activeClient.request<InstancesResponse>('pilot.instances'),
      activeClient.request<Record<string, unknown>>('pilot.health'),
      activeClient.request<{ lines?: string[] }>('pilot.logs.recent').catch(() => ({ lines: [] })),
    ])
    setPlugins(nextPlugins)
    setInstancesState(nextInstances)
    setHealth(nextHealth)
    if (Array.isArray(nextLogs?.lines)) {
      setRecentLogs(nextLogs.lines)
    }
  }, [])

  const connect = React.useCallback(async (options?: { restartBackend?: boolean }) => {
    setBusy(true)
    setError(null)
    setNotice(null)
    setPhase('starting')
    client?.close()
    setClient(null)
    try {
      if (options?.restartBackend && isTauriRuntime()) await invoke('restart_backend')
      const nextClient = await createDirectClient()
      await loadSnapshot(nextClient)
      setClient(nextClient)
      setPhase('ready')
      await refreshHostState()
    } catch (e) {
      setPhase('failed')
      setError(errorMessage(e, '连接 compute-pilotd 服务端失败'))
      await refreshHostState()
    } finally {
      setBusy(false)
    }
  }, [client, loadSnapshot, refreshHostState])

  // Effect 1: 通知宿主应用就绪 + 监听插件 iframe 发起的安全外链请求
  React.useEffect(() => {
    markAppReady()
    const onPluginMessage = (event: MessageEvent) => {
      const data = event.data as { type?: string; url?: string } | null
      if (!data || data.type !== 'pilot:open-url' || typeof data.url !== 'string') return
      void openExternalUrl(data.url).catch(() => {})
    }
    window.addEventListener('message', onPluginMessage)
    return () => {
      window.removeEventListener('message', onPluginMessage)
    }
  }, [markAppReady])

  // Effect 2: 启动时读取宿主信息并建立本地 WebSocket 直连
  React.useEffect(() => {
    let cancelled = false
    void (async () => {
      const [nextLaunchInfo, nextInitialCommand] = isTauriRuntime()
        ? await Promise.all([
            invoke<FwLaunchInfo>('fw_launch_info').catch(() => DEFAULT_LAUNCH_INFO),
            invoke<string | null>('fw_initial_command').catch(() => null),
          ])
        : [DEFAULT_LAUNCH_INFO, null]
      if (cancelled) return
      setLaunchInfo(nextLaunchInfo)
      setInitialCommand(nextInitialCommand)
      if (nextInitialCommand === 'open-settings') {
        setPage({ view: 'settings', initialTab: 'server' })
      }
      const hostState = await refreshHostState()
      if (cancelled) return
      if (isTauriRuntime() && hostState.server && !hostState.server.serverInstalled) {
        setPlugins(null)
        setInstancesState(null)
        setStoreCatalog(null)
        setError(null)
        setPhase('not_installed')
        return
      }
      await connect()
    })()
    return () => {
      cancelled = true
    }
  }, [])

  // Effect 3: 监听 Fast Window 宿主命令跳转
  React.useEffect(() => {
    if (!isTauriRuntime()) return
    let unlisten: (() => void) | null = null
    let cancelled = false
    void listen<{ command?: string }>('fw-app-command', event => {
      const command = String(event.payload?.command || '').trim()
      if (!command) return
      setRuntimeCommand(command)
      if (command === 'open-settings') setPage({ view: 'settings', initialTab: 'server' })
      else if (command === 'open-home') setPage({ view: 'home' })
    })
      .then(nextUnlisten => {
        if (cancelled) nextUnlisten()
        else unlisten = nextUnlisten
      })
      .catch(() => {})
    return () => {
      cancelled = true
      unlisten?.()
    }
  }, [])

  // Effect 4: 订阅服务端 WebSocket 实时事件推送并在卸载/重连时关闭旧连接
  React.useEffect(() => {
    if (!client) return
    const unsubscribe = client.subscribe(event => {
      if (event.event === 'instances.updated' && event.payload && typeof event.payload === 'object') {
        setInstancesState(event.payload as InstancesResponse)
      } else if (event.event === 'plugins.updated' && event.payload && typeof event.payload === 'object') {
        setPlugins(event.payload as PluginsResponse)
      } else if (event.event === 'plugin.log' && event.payload && typeof event.payload === 'object') {
        const p = event.payload as { time?: string; plugin_id?: string; line?: string }
        const formatted = p.line ? `[${p.time || ''}] [${p.plugin_id || 'host'}] ${p.line}` : ''
        if (formatted) {
          setRecentLogs(prev => [...prev.slice(-249), formatted])
        }
      }
    })
    return () => {
      unsubscribe()
      client.close()
    }
  }, [client])

  const handleStopInstance = React.useCallback(async (pluginId: string, instanceId: string) => {
    if (!client) return
    setBusy(true)
    setError(null)
    try {
      const next = await client.request<InstancesResponse>('pilot.stop', {
        plugin_id: pluginId,
        instance_id: instanceId,
        reason: 'desktop-user-stop',
      })
      setInstancesState(next)
    } catch (e) {
      setError(errorMessage(e, '停止实例失败'))
    } finally {
      setBusy(false)
    }
  }, [client])

  const handleStartServer = React.useCallback(async () => {
    setBusy(true)
    setError(null)
    setNotice(null)
    try {
      const next = await startManagedServer()
      syncServerStatus(next)
      await connect()
      setNotice('服务端已启动并重新连接。')
    } catch (e) {
      setPhase('failed')
      setError(errorMessage(e, '启动服务端失败'))
    } finally {
      setBusy(false)
    }
  }, [connect, setNotice, syncServerStatus])

  const handleStopServer = React.useCallback(async () => {
    setBusy(true)
    setError(null)
    setNotice(null)
    client?.close()
    setClient(null)
    try {
      const next = await stopManagedServer()
      syncServerStatus(next)
      setInstancesState(null)
      setPhase('stopped')
      setNotice('托管服务端已停止。')
    } catch (e) {
      setError(errorMessage(e, '停止服务端失败'))
    } finally {
      setBusy(false)
    }
  }, [client, setNotice, syncServerStatus])

  const handleCheckUpdate = React.useCallback(async () => {
    setBusy(true)
    setError(null)
    setNotice(null)
    try {
      const result = await checkServerUpdate()
      setUpdateCheck(result)
      setNotice(
        !result.currentVersion
          ? `检测到官方可安装版本 v${result.latestVersion}`
          : result.updateAvailable
            ? `检测到新版本 v${result.latestVersion}`
            : '当前已是最新服务端版本。',
      )
      await refreshHostState()
    } catch (e) {
      setError(errorMessage(e, '检查服务端更新失败'))
    } finally {
      setBusy(false)
    }
  }, [refreshHostState, setNotice])

  const handleDownloadUpdate = React.useCallback(async () => {
    setBusy(true)
    setError(null)
    setNotice(null)
    client?.close()
    setClient(null)
    try {
      const next = await downloadServerUpdate()
      syncServerStatus(next)
      await connect()
      setNotice(`已下载并切换到服务端 v${next.runningVersion}。`)
    } catch (e) {
      setError(errorMessage(e, '下载并更新服务端失败'))
      await refreshHostState()
    } finally {
      setBusy(false)
    }
  }, [client, connect, refreshHostState, setNotice, syncServerStatus])

  const handleClearManagedBinary = React.useCallback(async () => {
    setBusy(true)
    setError(null)
    setNotice(null)
    client?.close()
    setClient(null)
    try {
      const next = await clearManagedServerBinary()
      syncServerStatus(next)
      setPlugins(null)
      setInstancesState(null)
      setStoreCatalog(null)
      setPhase('not_installed')
      setNotice('已移除本地服务端；可随时从官方静态索引重新一键下载。')
    } catch (e) {
      setError(errorMessage(e, '移除本地服务端失败'))
      await refreshHostState()
    } finally {
      setBusy(false)
    }
  }, [client, refreshHostState, setNotice, syncServerStatus])

  const handlePickDataDir = React.useCallback(async () => {
    if (!isTauriRuntime()) return
    setBusy(true)
    setError(null)
    setNotice(null)
    client?.close()
    setClient(null)
    try {
      const next = await invoke<DataDirStatus | null>('pick_data_dir')
      if (next) {
        setDataStatus(next)
        const hostState = await refreshHostState()
        if (hostState.server && !hostState.server.serverInstalled) {
          setPlugins(null)
          setInstancesState(null)
          setStoreCatalog(null)
          setPhase('not_installed')
          setNotice('已切换数据目录（该目录尚未安装服务端，请一键下载并启动）。')
        } else {
          await connect()
          setNotice('已切换共享数据目录并重启服务端。')
        }
      }
    } catch (e) {
      setPhase('failed')
      setError(errorMessage(e, '切换数据目录失败'))
      await refreshHostState()
    } finally {
      setBusy(false)
    }
  }, [client, connect, refreshHostState, setNotice])

  const handleResetDataDir = React.useCallback(async () => {
    setBusy(true)
    setError(null)
    setNotice(null)
    client?.close()
    setClient(null)
    try {
      const next = await resetConfiguredDataDir()
      if (next) setDataStatus(next)
      const hostState = await refreshHostState()
      if (hostState.server && !hostState.server.serverInstalled) {
        setPlugins(null)
        setInstancesState(null)
        setStoreCatalog(null)
        setPhase('not_installed')
        setNotice('已恢复默认便携数据目录（尚未安装服务端，请一键下载并启动）。')
      } else {
        await connect()
        setNotice('已恢复默认便携数据目录并重启服务端。')
      }
    } catch (e) {
      setError(errorMessage(e, '恢复默认数据目录失败'))
      await refreshHostState()
    } finally {
      setBusy(false)
    }
  }, [client, connect, refreshHostState, setNotice])

  const requestStoreCatalog = React.useCallback(async (activeClient: DirectClient): Promise<StoreCatalogResponse> => {
    try {
      return await activeClient.request<StoreCatalogResponse>('pilot.store.catalog')
    } catch (e) {
      const msg = errorMessage(e, '')
      const ep = activeClient.endpoint()
      if (!msg.includes('unknown rpc method') || !ep?.httpUrl) throw e
      const resp = await fetch(`${ep.httpUrl}/api/store/catalog`, {
        headers: ep.token ? { Authorization: `Bearer ${ep.token}` } : {},
      })
      const body = await resp.json().catch(() => null)
      if (!resp.ok) throw new Error(body?.message || `HTTP ${resp.status}`)
      return body as StoreCatalogResponse
    }
  }, [])

  const requestStoreInstall = React.useCallback(async (activeClient: DirectClient, pluginId: string): Promise<PluginsResponse> => {
    try {
      return await activeClient.request<PluginsResponse>('pilot.store.install', { id: pluginId })
    } catch (e) {
      const msg = errorMessage(e, '')
      const ep = activeClient.endpoint()
      if (!msg.includes('unknown rpc method') || !ep?.httpUrl) throw e
      const resp = await fetch(`${ep.httpUrl}/api/store/install`, {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          ...(ep.token ? { Authorization: `Bearer ${ep.token}` } : {}),
        },
        body: JSON.stringify({ id: pluginId }),
      })
      const body = await resp.json().catch(() => null)
      if (!resp.ok) throw new Error(body?.message || `HTTP ${resp.status}`)
      return body as PluginsResponse
    }
  }, [])

  const handleLoadStoreCatalog = React.useCallback(async () => {
    if (!client) return
    setStoreLoading(true)
    setStoreError(null)
    try {
      const next = await requestStoreCatalog(client)
      setStoreCatalog(next)
    } catch (e) {
      setStoreError(errorMessage(e, '读取场景插件商店静态索引失败'))
    } finally {
      setStoreLoading(false)
    }
  }, [client, requestStoreCatalog])

  const handleInstallStorePlugin = React.useCallback(async (pluginId: string) => {
    if (!client) return
    setInstallingPluginId(pluginId)
    setStoreError(null)
    setError(null)
    setNotice(null)
    try {
      const nextPlugins = await requestStoreInstall(client, pluginId)
      setPlugins(nextPlugins)
      const installed = (nextPlugins.plugins || []).find(p => p.id === pluginId)
      setNotice(`已安装并热加载场景插件「${installed?.name || pluginId}」${installed?.version ? ` v${installed.version}` : ''}。`)
      const refreshed = await requestStoreCatalog(client).catch(() => null)
      if (refreshed) setStoreCatalog(refreshed)
    } catch (e) {
      setStoreError(errorMessage(e, `安装场景插件 ${pluginId} 失败`))
    } finally {
      setInstallingPluginId(null)
    }
  }, [client, requestStoreCatalog, requestStoreInstall, setNotice])

  const handleRefresh = React.useCallback(async () => {
    if (!client) {
      await connect()
      return
    }
    setBusy(true)
    setError(null)
    try {
      await loadSnapshot(client)
      await refreshHostState()
    } catch (e) {
      setError(errorMessage(e, '刷新状态失败'))
    } finally {
      setBusy(false)
    }
  }, [client, connect, loadSnapshot, refreshHostState])

  const openPlugin = React.useCallback((plugin: PluginSummary) => {
    setPluginReloadNonce(0)
    setPage({ view: 'plugin', plugin })
  }, [])

  const serverVersion =
    instancesState?.server_version ||
    serverStatus?.runningVersion ||
    client?.endpoint()?.serverVersion ||
    ''

  return (
    <main className="reference-app" data-backend-phase={phase}>
      <PilotTopbar
        page={page}
        standalone={launchInfo.standalone}
        phase={phase}
        serverVersion={serverVersion}
        activeInstanceCount={instancesState?.active_count || 0}
        onBack={() => setPage({ view: 'home' })}
        onOpenSettings={() => setPage({ view: 'settings', initialTab: 'server' })}
        onReloadPlugin={page.view === 'plugin' ? () => setPluginReloadNonce(n => n + 1) : undefined}
        onStartDragging={() => currentAppWindow()?.startDragging()}
        windowActions={{
          minimize: () => currentAppWindow()?.minimize(),
          toggleMaximize: () => currentAppWindow()?.toggleMaximize(),
          closeToTray: () => (isTauriRuntime() ? invoke('hide_to_tray') : undefined),
        }}
      />

      <div className="reference-content" data-area="content">
        {page.view === 'home' ? (
          <HomePage
            phase={phase}
            busy={busy}
            error={error}
            dataStatus={dataStatus}
            serverStatus={serverStatus}
            plugins={plugins}
            instancesState={instancesState}
            storeCatalog={storeCatalog}
            storeLoading={storeLoading}
            storeError={storeError}
            installingPluginId={installingPluginId}
            onOpenPlugin={openPlugin}
            onOpenExternal={url => void openExternalUrl(url).catch(() => {})}
            onStopInstance={(pid, id) => void handleStopInstance(pid, id)}
            onInstallServer={() => void handleDownloadUpdate()}
            onStartServer={() => void handleStartServer()}
            onStopServer={() => void handleStopServer()}
            onRestartServer={() => void connect({ restartBackend: true })}
            onOpenServerSettings={() => setPage({ view: 'settings', initialTab: 'server' })}
            onRefresh={() => void handleRefresh()}
            onLoadStoreCatalog={() => void handleLoadStoreCatalog()}
            onInstallStorePlugin={id => void handleInstallStorePlugin(id)}
          />
        ) : page.view === 'plugin' ? (
          <PluginHostPage
            plugin={page.plugin}
            endpoint={client?.endpoint() || null}
            reloadNonce={pluginReloadNonce}
            onBack={() => setPage({ view: 'home' })}
          />
        ) : (
          <SettingsPage
            key={page.initialTab || 'server'}
            initialTab={page.initialTab}
            launchInfo={launchInfo}
            initialCommand={initialCommand}
            runtimeCommand={runtimeCommand}
            dataStatus={dataStatus}
            serverStatus={serverStatus}
            updateCheck={updateCheck}
            health={health}
            recentLogs={recentLogs}
            phase={phase}
            busy={busy}
            error={error}
            onCheckUpdate={handleCheckUpdate}
            onDownloadUpdate={handleDownloadUpdate}
            onClearManagedBinary={handleClearManagedBinary}
            onStartServer={handleStartServer}
            onStopServer={handleStopServer}
            onRestartBackend={() => connect({ restartBackend: true })}
            onPickDataDir={handlePickDataDir}
            onResetDataDir={handleResetDataDir}
          />
        )}
      </div>

      {toast ? (
        <div
          key={toast.id}
          className="pilot-toast"
          role="status"
          aria-live="polite"
          onAnimationEnd={event => {
            if (event.animationName === 'pilot-toast-life') setToast(null)
          }}
        >
          <span className="pilot-toast-dot" aria-hidden="true" />
          <span className="pilot-toast-text">{toast.text}</span>
          <button
            type="button"
            className="pilot-toast-close"
            aria-label="关闭提示"
            onClick={() => setToast(null)}
          >
            ×
          </button>
        </div>
      ) : null}
    </main>
  )
}

const host = document.getElementById('app')
if (host) {
  installExternalLinkGuard()
  createRoot(host).render(<App />)
}
