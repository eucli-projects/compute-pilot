export type FwLaunchInfo = {
  launched: boolean
  standalone: boolean
  mode: string
}

export type DataDirStatus = {
  dataDir: string
  defaultDataDir: string
  configuredDataDir?: string | null
  writable: boolean
  error?: string | null
}

export type ServerManagerConfig = {
  releaseIndexUrl: string
  customBinaryPath: string
  installedVersion?: string | null
  lastCheckedAt?: string | null
  lastKnownLatest?: string | null
}

export type BackendPhase = 'starting' | 'ready' | 'stopped' | 'not_installed' | 'failed'

export type ManagedServerStatus = {
  running: boolean
  serverInstalled: boolean
  phase: BackendPhase
  binaryPath?: string | null
  binarySource?: 'custom' | 'managed' | null
  managedBinaryInstalled: boolean
  runningVersion: string
  wsUrl?: string | null
  httpUrl?: string | null
  runtimeError?: string | null
  platformKey: string
  defaultReleaseIndexUrl?: string
  config: ServerManagerConfig
}

export type ServerUpdateCheckResult = {
  currentVersion: string
  latestVersion: string
  updateAvailable: boolean
  platformKey: string
  downloadUrl: string
  sha256?: string | null
  sizeBytes?: number | null
  notes?: string | null
  checkedAt: string
}

export type MetricItem = {
  label: string
  value: string
}

export type PluginSummary = {
  id: string
  name: string
  type: string
  version?: string
  description?: string
  tags?: string[]
  actions?: string[]
  has_ui: boolean
  ui_url?: string
  api_base?: string
  data_dir?: string
}

export type PluginsResponse = {
  default_plugin: string
  plugins: PluginSummary[]
}

export type StorePluginItem = {
  id: string
  name: string
  description?: string
  version: string
  tag?: string
  tags?: string[]
  updatedAt?: string
  installed_version?: string
  installed: boolean
  update_available: boolean
  platform_key: string
  platform_ready: boolean
}

export type StoreCatalogResponse = {
  index_url: string
  generated_at?: string
  platform_key: string
  plugins: StorePluginItem[]
}

export type InstanceSummary = {
  id: string
  plugin_id: string
  title?: string
  state: string
  access_url?: string
  started_at?: string
  tags?: string[]
  metrics?: MetricItem[]
  last_error?: string
}

export type InstancesResponse = {
  server_version: string
  active_count: number
  instances: InstanceSummary[]
}

export type ServerAccessInfo = {
  server_url: string
  listen_addr: string
  api_key: string
  api_key_set: boolean
  config_file?: string
}

export type ServerPushEvent = {
  type: 'event'
  event: string
  payload: unknown
}

export type PilotEndpointInfo = {
  url: string
  httpUrl: string
  token: string
  serverVersion: string
}

export type DirectClient = {
  endpoint(): PilotEndpointInfo | null
  request<T>(method: string, params?: unknown): Promise<T>
  subscribe(listener: (event: ServerPushEvent) => void): () => void
  close(): void
}

export type AppPage =
  | { view: 'home' }
  | { view: 'plugin'; plugin: PluginSummary }
  | { view: 'settings'; initialTab?: 'server' | 'data' | 'diagnostics' }

export const DEFAULT_LAUNCH_INFO: FwLaunchInfo = {
  launched: false,
  standalone: true,
  mode: 'standalone',
}
