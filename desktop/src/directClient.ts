import { invoke } from '@tauri-apps/api/core'
import type {
  DataDirStatus,
  DirectClient,
  ManagedServerStatus,
  PilotEndpointInfo,
  ServerPushEvent,
  ServerUpdateCheckResult,
} from './types'

export type BackendEndpoint = {
  mode: 'direct'
  transport: 'local-websocket'
  url: string
  httpUrl?: string
  token: string
  protocolVersion: number
  serverVersion?: string
}

export type DevEndpoint = {
  url: string
  httpUrl?: string
  serverVersion?: string
  token: string
  dataDir: string
}

type PendingRequest = {
  resolve: (value: unknown) => void
  reject: (error: Error) => void
  timer: ReturnType<typeof setTimeout>
}

const OPEN_TIMEOUT_MS = 15_000
const REQUEST_TIMEOUT_MS = 120_000
const RECONNECT_DELAY_MS = 300
const RESUME_GAP_MS = 45_000
const RESUME_CHECK_INTERVAL_MS = 10_000

/** 判断当前渲染环境是否由 Tauri 宿主托管；浏览器开发模式返回 false。 */
export function isTauriRuntime(): boolean {
  return typeof window !== 'undefined' && '__TAURI_INTERNALS__' in window
}

/** 读取 Vite 开发服务器提供的只读桥接信息；仅在浏览器开发模式调用。 */
export async function readDevEndpoint(): Promise<DevEndpoint> {
  const response = await fetch('/__compute_pilot_desktop_dev_endpoint', { cache: 'no-store' })
  if (!response.ok) throw new Error(`开发桥接端点不可用（HTTP ${response.status}）`)
  const payload = (await response.json()) as Partial<DevEndpoint>
  if (typeof payload.url !== 'string' || !payload.url.startsWith('ws://127.0.0.1:')) {
    throw new Error('开发桥接端点返回的 url 不合法')
  }
  if (typeof payload.token !== 'string' || !payload.token) {
    throw new Error('开发桥接端点返回的 token 缺失')
  }
  if (typeof payload.dataDir !== 'string' || !payload.dataDir) {
    throw new Error('开发桥接端点返回的 dataDir 缺失')
  }
  return {
    url: payload.url,
    httpUrl: payload.httpUrl,
    serverVersion: payload.serverVersion,
    token: payload.token,
    dataDir: payload.dataDir,
  }
}

export function deriveHttpUrl(wsUrl: string): string {
  return wsUrl.replace(/^ws:/, 'http:').replace(/\/ws(?:\?.*)?$/, '')
}

function isBrowserDevMode(): boolean {
  return import.meta.env.DEV && !isTauriRuntime()
}

async function resolveBackendEndpoint(): Promise<BackendEndpoint> {
  if (!isBrowserDevMode()) return invoke<BackendEndpoint>('backend_endpoint')
  const endpoint = await readDevEndpoint()
  return {
    mode: 'direct',
    transport: 'local-websocket',
    url: endpoint.url,
    httpUrl: endpoint.httpUrl || deriveHttpUrl(endpoint.url),
    serverVersion: endpoint.serverVersion || '0.4.0',
    token: endpoint.token,
    protocolVersion: 1,
  }
}

export function endpointUrlWithToken(endpoint: BackendEndpoint): string {
  if (endpoint.mode !== 'direct') throw new Error('后台 endpoint mode 必须是 direct')
  if (endpoint.transport !== 'local-websocket') throw new Error('后台 endpoint transport 必须是 local-websocket')
  if (endpoint.protocolVersion !== 1) throw new Error('后台 endpoint protocolVersion 必须是 1')
  if (!endpoint.url.startsWith('ws://127.0.0.1:')) throw new Error('后台 endpoint 必须绑定 127.0.0.1')
  if (!endpoint.token) throw new Error('后台 endpoint token 缺失')
  const sep = endpoint.url.includes('?') ? '&' : '?'
  return `${endpoint.url}${sep}token=${encodeURIComponent(endpoint.token)}`
}

export async function openExternalUrl(url: string): Promise<void> {
  const target = url.trim()
  if (!target) return
  if (isTauriRuntime()) {
    await invoke('open_external_url', { url: target })
    return
  }
  window.open(target, '_blank', 'noopener,noreferrer')
}

export async function sendSystemNotification(title: string, body: string): Promise<void> {
  const cleanTitle = title.trim() || 'Compute Pilot'
  const cleanBody = body.trim()
  if (!cleanBody) return
  if (isTauriRuntime()) {
    await invoke('send_system_notification', { title: cleanTitle, body: cleanBody })
    return
  }
  if (typeof Notification !== 'undefined' && Notification.permission === 'granted') {
    new Notification(cleanTitle, { body: cleanBody })
  }
}

export async function fetchServerStatus(): Promise<ManagedServerStatus | null> {
  if (!isTauriRuntime()) return null
  return invoke<ManagedServerStatus>('server_status')
}

export async function startManagedServer(): Promise<ManagedServerStatus | null> {
  if (!isTauriRuntime()) return null
  return invoke<ManagedServerStatus>('start_server')
}

export async function stopManagedServer(): Promise<ManagedServerStatus | null> {
  if (!isTauriRuntime()) return null
  return invoke<ManagedServerStatus>('stop_server')
}

export async function saveServerUpdateConfig(
  releaseIndexUrl: string,
  customBinaryPath: string,
): Promise<ManagedServerStatus | null> {
  if (!isTauriRuntime()) return null
  return invoke<ManagedServerStatus>('server_update_config_save', {
    releaseIndexUrl,
    customBinaryPath,
  })
}

export async function checkServerUpdate(): Promise<ServerUpdateCheckResult> {
  if (!isTauriRuntime()) {
    throw new Error('仅桌面托管模式支持在线检查服务端更新')
  }
  return invoke<ServerUpdateCheckResult>('server_check_update')
}

export async function downloadServerUpdate(): Promise<ManagedServerStatus> {
  if (!isTauriRuntime()) {
    throw new Error('仅桌面托管模式支持下载并替换服务端')
  }
  return invoke<ManagedServerStatus>('server_download_update')
}

export async function clearManagedServerBinary(): Promise<ManagedServerStatus> {
  if (!isTauriRuntime()) {
    throw new Error('仅桌面托管模式支持还原内置服务端')
  }
  return invoke<ManagedServerStatus>('server_clear_managed_binary')
}

export async function resetConfiguredDataDir(): Promise<DataDirStatus | null> {
  if (!isTauriRuntime()) return null
  return invoke<DataDirStatus>('reset_data_dir')
}

function waitForOpen(ws: WebSocket) {
  return new Promise<void>((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error('服务端连接超时')), OPEN_TIMEOUT_MS)
    ws.addEventListener('open', () => {
      clearTimeout(timer)
      resolve()
    }, { once: true })
    ws.addEventListener('error', () => {
      clearTimeout(timer)
      reject(new Error('服务端连接失败'))
    }, { once: true })
  })
}

function installResumeTriggers(onResume: () => void) {
  let lastTick = Date.now()
  const checkResume = () => {
    const now = Date.now()
    if (now - lastTick > RESUME_GAP_MS) onResume()
    lastTick = now
  }
  const timer = window.setInterval(checkResume, RESUME_CHECK_INTERVAL_MS)
  const onVisible = () => {
    if (document.visibilityState === 'visible') checkResume()
  }
  const onFocus = () => checkResume()
  const onOnline = () => onResume()
  document.addEventListener('visibilitychange', onVisible)
  window.addEventListener('focus', onFocus)
  window.addEventListener('online', onOnline)
  return () => {
    window.clearInterval(timer)
    document.removeEventListener('visibilitychange', onVisible)
    window.removeEventListener('focus', onFocus)
    window.removeEventListener('online', onOnline)
  }
}

class PilotDirectClient implements DirectClient {
  private ws: WebSocket | null = null
  private activeEndpoint: PilotEndpointInfo | null = null
  private connectPromise: Promise<void> | null = null
  private reconnectTimer: number | null = null
  private seq = 0
  private closed = false
  private readonly pending = new Map<string, PendingRequest>()
  private readonly listeners = new Set<(event: ServerPushEvent) => void>()
  private readonly cleanupResumeTriggers: () => void

  constructor() {
    this.cleanupResumeTriggers = installResumeTriggers(() => this.scheduleReconnect(true))
  }

  endpoint = (): PilotEndpointInfo | null => this.activeEndpoint

  open = async (): Promise<void> => {
    await this.ensureConnected()
  }

  subscribe = (listener: (event: ServerPushEvent) => void): (() => void) => {
    this.listeners.add(listener)
    return () => {
      this.listeners.delete(listener)
    }
  }

  request = async <T,>(method: string, params?: unknown): Promise<T> => {
    await this.ensureConnected()
    const ws = this.ws
    if (!ws || ws.readyState !== WebSocket.OPEN) {
      this.markDisconnected(ws, new Error('服务端连接已关闭'))
      await this.ensureConnected()
    }

    const active = this.ws
    if (!active || active.readyState !== WebSocket.OPEN) throw new Error('服务端未连接')
    const id = `pilot-${Date.now()}-${++this.seq}`
    return new Promise<T>((resolve, reject) => {
      const timer = setTimeout(() => {
        this.pending.delete(id)
        reject(new Error('服务端请求超时'))
      }, REQUEST_TIMEOUT_MS)
      this.pending.set(id, { resolve: resolve as (value: unknown) => void, reject, timer })
      try {
        active.send(JSON.stringify({ id, type: 'request', method, params: params ?? {} }))
      } catch {
        this.pending.delete(id)
        clearTimeout(timer)
        this.markDisconnected(active, new Error('服务端连接已关闭'))
        reject(new Error('服务端连接已关闭'))
      }
    })
  }

  close = () => {
    this.closed = true
    if (this.reconnectTimer) window.clearTimeout(this.reconnectTimer)
    this.cleanupResumeTriggers()
    this.listeners.clear()
    this.rejectPending(new Error('服务端连接已关闭'))
    const ws = this.ws
    this.ws = null
    if (ws && ws.readyState !== WebSocket.CLOSED) ws.close()
  }

  private async ensureConnected(): Promise<void> {
    if (this.closed) throw new Error('服务端连接已关闭')
    if (this.ws?.readyState === WebSocket.OPEN) return
    if (this.connectPromise) return this.connectPromise
    this.connectPromise = this.connect()
    try {
      await this.connectPromise
    } finally {
      this.connectPromise = null
    }
  }

  private async connect(): Promise<void> {
    const endpoint = await resolveBackendEndpoint()
    const ws = new WebSocket(endpointUrlWithToken(endpoint))
    this.ws = ws
    this.activeEndpoint = {
      url: endpoint.url,
      httpUrl: endpoint.httpUrl || deriveHttpUrl(endpoint.url),
      token: endpoint.token,
      serverVersion: endpoint.serverVersion || '0.4.0',
    }
    ws.addEventListener('message', event => this.handleMessage(event))
    ws.addEventListener('close', () => this.markDisconnected(ws, new Error('服务端连接已关闭')))
    ws.addEventListener('error', () => this.markDisconnected(ws, new Error('服务端连接异常')))
    try {
      await waitForOpen(ws)
    } catch (error) {
      if (this.ws === ws) this.ws = null
      if (ws.readyState !== WebSocket.CLOSED) ws.close()
      throw error
    }
    if (this.closed || this.ws !== ws) {
      ws.close()
      throw new Error('服务端连接已关闭')
    }
  }

  private handleMessage(event: MessageEvent) {
    let frame: any = null
    try {
      frame = JSON.parse(String(event.data))
    } catch {
      return
    }
    if (!frame) return
    if (frame.type === 'event') {
      const pushEvent: ServerPushEvent = {
        type: 'event',
        event: String(frame.event || ''),
        payload: frame.payload,
      }
      for (const listener of this.listeners) {
        try {
          listener(pushEvent)
        } catch {
          // 单个监听器异常不影响其它订阅方。
        }
      }
      return
    }
    if (frame.type !== 'response') return
    const id = String(frame.id || '')
    const entry = this.pending.get(id)
    if (!entry) return
    this.pending.delete(id)
    clearTimeout(entry.timer)
    if (frame.ok) entry.resolve(frame.result)
    else entry.reject(new Error(String(frame.error?.message || '服务端请求失败')))
  }

  private markDisconnected(ws: WebSocket | null, error: Error) {
    if (ws && this.ws !== ws) return
    this.ws = null
    this.rejectPending(error)
    if (ws && ws.readyState !== WebSocket.CLOSED) ws.close()
    if (!this.closed) this.scheduleReconnect(false)
  }

  private scheduleReconnect(force: boolean) {
    if (this.closed || this.reconnectTimer) return
    this.reconnectTimer = window.setTimeout(() => {
      this.reconnectTimer = null
      void this.reconnect(force).catch(() => {})
    }, RECONNECT_DELAY_MS)
  }

  private async reconnect(force: boolean) {
    if (this.closed) return
    if (force && this.ws) {
      const ws = this.ws
      this.ws = null
      this.rejectPending(new Error('服务端连接刷新中'))
      if (ws.readyState !== WebSocket.CLOSED) ws.close()
    }
    await this.ensureConnected()
  }

  private rejectPending(error: Error) {
    for (const entry of this.pending.values()) {
      clearTimeout(entry.timer)
      entry.reject(error)
    }
    this.pending.clear()
  }
}

export async function createDirectClient(): Promise<DirectClient> {
  const client = new PilotDirectClient()
  try {
    await client.open()
    return client
  } catch (error) {
    client.close()
    throw error
  }
}
