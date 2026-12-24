#!/usr/bin/env node
/**
 * Compute Pilot 自动化 Playwright UI / 视觉 / 交互端到端巡检套件（零算力消耗）
 *
 * 覆盖目标：
 *   1. 启动真实编译后的 compute-pilotd 后端 + 真实构建后的 desktop/dist 前端；
 *   2. 场景 A（含真实状态 + 零费率回归边界）：
 *      - 桌面首页、插件宿主 iframe；
 *      - 固定视口与零跳动硬断言：切换 8 档算力、切换全部 5 大一级工作区及二级页签时，外层视口、顶部栏、舞台区高度 0px 跳变，算力速览卡高度恒定；
 *      - 画廊纯黑底自由缩放灯箱：点击开灯箱、滚轮无级缩放、鼠标拖拽平移、1:1 原寸、上下切图、Esc 关闭；
 *      - 算力规格三模式排序与一键选用回跳工作台、模型库真实增删往返、网盘快照、账本、日志、桌面设置页；
 *      - 零 console.error / pageerror / HTTP>=400 / 横向溢出；
 *   3. 场景 B（全新空白目录冷启动）：验证零缓存、零模型、零图片时无任何崩溃；
 *   4. 截图策略：每次运行自动清空上一批并覆写最新截图（固定 ~1 MB，位于 .gitignore 忽略目录）。
 */
import assert from 'node:assert/strict'
import { spawn } from 'node:child_process'
import fs from 'node:fs'
import http from 'node:http'
import net from 'node:net'
import os from 'node:os'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import zlib from 'node:zlib'
import { chromium } from 'playwright-core'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const DESKTOP_DIR = path.resolve(__dirname, '..')
const REPO_ROOT = path.resolve(DESKTOP_DIR, '..')
const DIST_DIR = path.join(DESKTOP_DIR, 'dist')
const SCREENSHOT_DIR = path.join(DESKTOP_DIR, '.tmp', 'ui-e2e-screenshots')

// 生成带柔和色块网格的真实大尺寸 PNG（零外部依赖），用于画廊与灯箱缩放平移实测
function createTestPngBuffer(width, height, baseRgb, accentRgb) {
  const crcTable = new Uint32Array(256)
  for (let n = 0; n < 256; n++) {
    let c = n
    for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1
    crcTable[n] = c >>> 0
  }
  const crc32 = (buf) => {
    let c = 0xffffffff
    for (let i = 0; i < buf.length; i++) c = crcTable[(c ^ buf[i]) & 0xff] ^ (c >>> 8)
    return (c ^ 0xffffffff) >>> 0
  }
  const chunk = (type, data) => {
    const t = Buffer.from(type, 'ascii')
    const len = Buffer.alloc(4)
    len.writeUInt32BE(data.length, 0)
    const crc = Buffer.alloc(4)
    crc.writeUInt32BE(crc32(Buffer.concat([t, data])), 0)
    return Buffer.concat([len, t, data, crc])
  }

  const ihdr = Buffer.alloc(13)
  ihdr.writeUInt32BE(width, 0)
  ihdr.writeUInt32BE(height, 4)
  ihdr[8] = 8 // bit depth
  ihdr[9] = 2 // RGB
  const rowBytes = 1 + width * 3
  const raw = Buffer.alloc(rowBytes * height)
  for (let y = 0; y < height; y++) {
    const rowStart = y * rowBytes
    raw[rowStart] = 0
    for (let x = 0; x < width; x++) {
      const p = rowStart + 1 + x * 3
      const grid = ((Math.floor(x / 48) + Math.floor(y / 48)) % 2) === 0
      const centerSpot = Math.hypot(x - width / 2, y - height / 2) < Math.min(width, height) * 0.24
      const col = centerSpot ? [250, 204, 21] : grid ? baseRgb : accentRgb
      raw[p] = col[0]
      raw[p + 1] = col[1]
      raw[p + 2] = col[2]
    }
  }
  const idat = zlib.deflateSync(raw, { level: 3 })
  return Buffer.concat([
    Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]),
    chunk('IHDR', ihdr),
    chunk('IDAT', idat),
    chunk('IEND', Buffer.alloc(0)),
  ])
}

function findSidecarBinary() {
  const ext = process.platform === 'win32' ? '.exe' : ''
  const candidates = [
    path.join(REPO_ROOT, `compute-pilotd${ext}`),
    path.join(DESKTOP_DIR, 'dist-app', 'v5-windows', 'package', `compute-pilotd${ext}`),
  ]
  for (const p of candidates) {
    if (fs.existsSync(p)) return p
  }
  throw new Error(`未找到 compute-pilotd 可执行文件: ${candidates.join(', ')}`)
}

function findExternalPluginPackage() {
  const envDir = process.env.COMPUTE_PILOT_E2E_PLUGIN_DIR
  const candidates = [
    envDir || '',
    path.resolve(REPO_ROOT, '..', 'runtime', 'data', 'installed-plugins', 'comfyui-colab'),
    path.resolve(REPO_ROOT, '..', '..', '..', 'runtime', 'data', 'installed-plugins', 'comfyui-colab'),
    path.resolve(REPO_ROOT, '..', '..', 'compute-pilot-plugins-dev-space', 'compute-pilot-plugins', '.tmp', 'e2e-plugin-pkg', 'comfyui-colab'),
  ].filter(Boolean)
  for (const dir of candidates) {
    if (fs.existsSync(path.join(dir, 'plugin.json'))) return dir
  }
  throw new Error(`未找到已安装的外部插件包 comfyui-colab（已检查: ${candidates.join(', ')}）`)
}

function installExternalPluginInto(dataDir, srcPkgDir) {
  const dstDir = path.join(dataDir, 'installed-plugins', 'comfyui-colab')
  fs.mkdirSync(dstDir, { recursive: true })
  fs.cpSync(srcPkgDir, dstDir, { recursive: true })
}

function findBrowserExecutable() {
  const envExe = process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH
  if (envExe && fs.existsSync(envExe)) return { executablePath: envExe }

  const localAppData = process.env.LOCALAPPDATA || ''
  const pwCache =
    process.platform === 'win32'
      ? path.join(localAppData, 'ms-playwright')
      : path.join(os.homedir(), '.cache', 'ms-playwright')
  if (fs.existsSync(pwCache)) {
    const entries = fs.readdirSync(pwCache).filter((d) => d.startsWith('chromium-')).sort().reverse()
    for (const dir of entries) {
      const candidates = [
        path.join(pwCache, dir, 'chrome-win', 'chrome.exe'),
        path.join(pwCache, dir, 'chrome-win64', 'chrome.exe'),
        path.join(pwCache, dir, 'chrome-linux', 'chrome'),
      ]
      for (const c of candidates) {
        if (fs.existsSync(c)) return { executablePath: c }
      }
    }
  }

  const systemPaths = [
    'C:\\Program Files (x86)\\Microsoft\\Edge\\Application\\msedge.exe',
    'C:\\Program Files\\Microsoft\\Edge\\Application\\msedge.exe',
    'C:\\Program Files\\Google\\Chrome\\Application\\chrome.exe',
    '/usr/bin/chromium',
    '/usr/bin/google-chrome',
  ]
  for (const p of systemPaths) {
    if (fs.existsSync(p)) return { executablePath: p }
  }
  return { channel: 'msedge' }
}

function getFreePort() {
  return new Promise((resolve, reject) => {
    const srv = net.createServer()
    srv.unref()
    srv.on('error', reject)
    srv.listen(0, '127.0.0.1', () => {
      const addr = srv.address()
      const port = typeof addr === 'object' && addr ? addr.port : 0
      srv.close(() => resolve(port))
    })
  })
}

const MIME = {
  '.html': 'text/html; charset=utf-8',
  '.js': 'application/javascript; charset=utf-8',
  '.css': 'text/css; charset=utf-8',
  '.json': 'application/json; charset=utf-8',
  '.svg': 'image/svg+xml',
  '.png': 'image/png',
  '.ico': 'image/x-icon',
}

function startStaticServer(rootDir) {
  return new Promise((resolve, reject) => {
    const server = http.createServer((req, res) => {
      const reqPath = decodeURIComponent((req.url || '/').split('?')[0])
      const rel = reqPath === '/' ? 'index.html' : reqPath.replace(/^\/+/, '')
      let filePath = path.join(rootDir, rel)
      if (!filePath.startsWith(rootDir)) {
        res.writeHead(403)
        res.end('Forbidden')
        return
      }
      if (!fs.existsSync(filePath) || fs.statSync(filePath).isDirectory()) {
        filePath = path.join(rootDir, 'index.html')
      }
      const ext = path.extname(filePath).toLowerCase()
      res.writeHead(200, { 'Content-Type': MIME[ext] || 'application/octet-stream' })
      fs.createReadStream(filePath).pipe(res)
    })
    server.on('error', reject)
    server.listen(0, '127.0.0.1', () => {
      const addr = server.address()
      resolve({ server, port: addr.port, url: `http://127.0.0.1:${addr.port}` })
    })
  })
}

async function startSidecar(binaryPath, dataDir, token) {
  const port = await getFreePort()
  const stderrLines = []
  const child = spawn(binaryPath, ['--listen', `127.0.0.1:${port}`], {
    env: {
      ...process.env,
      HF_TOKEN: '',
      FW_APP_SESSION_TOKEN: token,
      FW_APP_DATA_DIR: dataDir,
    },
    stdio: ['ignore', 'pipe', 'pipe'],
    windowsHide: true,
  })
  child.stderr.on('data', (chunk) => stderrLines.push(chunk.toString()))

  const baseUrl = `http://127.0.0.1:${port}`
  const deadline = Date.now() + 12_000
  let ready = false
  while (Date.now() < deadline) {
    if (child.exitCode !== null) {
      throw new Error(`compute-pilotd 提前退出 (code=${child.exitCode}): ${stderrLines.join('')}`)
    }
    try {
      const resp = await fetch(`${baseUrl}/api/health`)
      if (resp.ok) {
        const j = await resp.json()
        if (j.status === 'ok') {
          ready = true
          break
        }
      }
    } catch {}
    await new Promise((r) => setTimeout(r, 150))
  }
  if (!ready) {
    child.kill()
    throw new Error(`compute-pilotd 启动超时: ${stderrLines.join('')}`)
  }
  return {
    port,
    baseUrl,
    wsUrl: `ws://127.0.0.1:${port}/ws`,
    stop: async () => {
      if (child.exitCode === null) {
        child.kill()
        await new Promise((r) => setTimeout(r, 450))
      }
    },
  }
}

function seedPopulatedDataDir(dataDir) {
  const pluginDir = path.join(dataDir, 'plugins', 'comfyui-colab')
  const outputsDir = path.join(dataDir, 'outputs')
  fs.mkdirSync(pluginDir, { recursive: true })
  fs.mkdirSync(outputsDir, { recursive: true })

  fs.writeFileSync(
    path.join(pluginDir, 'usage_cache.json'),
    JSON.stringify(
      {
        raw: 'Tier: Pro\nBalance: 198.50 compute units\nUsage rate: 0.00/hr\nActive assignments: 0',
        balance: 198.5,
        has_balance: true,
        hourly_rate: 0,
        has_rate: true,
        active_count: 0,
        checked_at: new Date().toISOString(),
      },
      null,
      2,
    ),
  )

  fs.writeFileSync(
    path.join(pluginDir, 'models.json'),
    JSON.stringify(
      [
        {
          filename: 'sample_xl_base.safetensors',
          subdir: 'checkpoints',
          url: 'https://huggingface.co/example/sample-xl/resolve/main/sample_xl_base.safetensors',
          profile: 'image',
          default: true,
        },
      ],
      null,
      2,
    ),
  )

  fs.writeFileSync(
    path.join(pluginDir, 'drive_cache.json'),
    JSON.stringify(
      {
        drive_root: 'gdrive:ComfyUI_Colab',
        scanned_at: new Date().toISOString(),
        profiles: [
          {
            profile: 'image',
            latest: 'comfyui-env-v1.0.2.tar.zst',
            bundles: [
              {
                name: 'comfyui-env-v1.0.2.tar.zst',
                size_bytes: 2_340_000_000,
                modified_at: '2026-12-13T10:00:00Z',
                is_latest: true,
              },
              {
                name: 'comfyui-env-v1.0.1.tar.zst',
                size_bytes: 2_120_000_000,
                modified_at: '2026-12-10T08:30:00Z',
                is_latest: false,
              },
            ],
          },
        ],
        private_loras: [
          {
            name: 'style_sample_lora.safetensors',
            size_bytes: 156_000_000,
            modified_at: '2026-12-12T12:00:00Z',
          },
        ],
      },
      null,
      2,
    ),
  )

  fs.writeFileSync(
    path.join(pluginDir, 'ledger.json'),
    JSON.stringify(
      [
        {
          id: 'rec-e2e-1',
          instance_id: 'primary',
          session_name: 'comfy',
          profile: 'image',
          hardware: 'L4',
          high_mem: false,
          status: 'stopped',
          started_at: '2026-12-13T10:00:00Z',
          ended_at: '2026-12-13T10:19:00Z',
          duration_sec: 1140,
          start_balance: 199.36,
          end_balance: 198.5,
          estimated_cost: 0.86,
          actual_cost: 0.86,
          reason: 'user_stop',
        },
      ],
      null,
      2,
    ),
  )

  fs.writeFileSync(
    path.join(outputsDir, 'e2e_render_001.png'),
    createTestPngBuffer(640, 480, [30, 64, 175], [59, 130, 246]),
  )
  fs.writeFileSync(
    path.join(outputsDir, 'e2e_render_002.png'),
    createTestPngBuffer(512, 512, [15, 118, 110], [45, 212, 191]),
  )

  const mockCatalogPath = path.join(dataDir, 'mock-plugin-catalog.json')
  fs.writeFileSync(
    mockCatalogPath,
    JSON.stringify(
      {
        generatedAt: '2026-12-14T12:00:00Z',
        plugins: [
          {
            id: 'comfyui-colab',
            name: 'ComfyUI × Colab',
            description: '云端 Colab GPU / TPU 算力编排、模型拉取与本地画廊控制台',
            version: '0.4.0',
            tag: 'comfyui-colab-v0.4.0',
            tags: ['comfyui', 'colab', 'gpu', 'tpu'],
            platforms: {
              'windows-x86_64': {
                fileName: 'comfyui-colab-v0.4.0-windows-x86_64.zip',
                url: 'file:///' + mockCatalogPath.replace(/\\/g, '/'),
                sha256: '0000000000000000000000000000000000000000000000000000000000000000',
                sizeBytes: 1234,
              },
            },
          },
        ],
      },
      null,
      2,
    ),
  )
  fs.writeFileSync(
    path.join(dataDir, 'server-config.json'),
    JSON.stringify(
      {
        plugin_index_url: 'file:///' + mockCatalogPath.replace(/\\/g, '/'),
      },
      null,
      2,
    ),
  )
}

function attachErrorCollectors(page, label) {
  const errors = []
  page.on('pageerror', (err) => errors.push(`[${label} pageerror] ${err.message}`))
  page.on('console', (msg) => {
    if (msg.type() === 'error') {
      errors.push(`[${label} console.error] ${msg.text()}`)
    }
  })
  page.on('requestfailed', (req) => {
    if (req.url().includes('/ws?')) return
    errors.push(`[${label} requestfailed] ${req.method()} ${req.url()} -> ${req.failure()?.errorText || 'failed'}`)
  })
  page.on('response', (res) => {
    if (res.status() >= 400) {
      errors.push(`[${label} HTTP ${res.status()}] ${res.url()}`)
    }
  })
  return errors
}

function buildTauriShimScript() {
  return ({ wsUrl, httpUrl, token, dataDir, serverVersion, initiallyInstalled = true }) => {
    const callbacks = new Map()
    let cbSeq = 1
    let installed = Boolean(initiallyInstalled)
    const makeServerStatus = () => ({
      running: installed,
      serverInstalled: installed,
      phase: installed ? 'ready' : 'not_installed',
      binaryPath: installed ? `${dataDir}\\server\\compute-pilotd.exe` : null,
      binarySource: installed ? 'managed' : null,
      managedBinaryInstalled: installed,
      runningVersion: installed ? serverVersion : '',
      platformKey: 'windows-x86_64',
      httpUrl: installed ? httpUrl : null,
      wsUrl: installed ? wsUrl : null,
      runtimeError: null,
      defaultReleaseIndexUrl: 'https://raw.githubusercontent.com/eucli-projects/compute-pilot/main/catalog.json',
      config: { releaseIndexUrl: '', customBinaryPath: '' },
    })
    const dataDirStatus = {
      dataDir,
      defaultDataDir: dataDir,
      configuredDataDir: null,
      writable: true,
      error: null,
    }
    window.__TAURI_INTERNALS__ = {
      metadata: {
        currentWindow: { label: 'main' },
        currentWebview: { windowLabel: 'main', label: 'main' },
      },
      transformCallback(fn) {
        const id = cbSeq++
        callbacks.set(id, fn)
        return id
      },
      unregisterCallback(id) {
        callbacks.delete(id)
      },
      async invoke(cmd) {
        switch (cmd) {
          case 'backend_endpoint':
            if (!installed) throw new Error('尚未安装 Compute Pilot 服务端')
            return {
              mode: 'direct',
              transport: 'local-websocket',
              url: wsUrl,
              httpUrl,
              token,
              protocolVersion: 1,
              serverVersion,
            }
          case 'server_status':
          case 'start_server':
          case 'stop_server':
            return makeServerStatus()
          case 'server_download_update':
            installed = true
            return makeServerStatus()
          case 'server_clear_managed_binary':
            installed = false
            return makeServerStatus()
          case 'server_check_update':
            return {
              currentVersion: installed ? serverVersion : '',
              latestVersion: serverVersion,
              updateAvailable: !installed,
              platformKey: 'windows-x86_64',
              downloadUrl: 'https://github.com/eucli-projects/compute-pilot/releases/download/compute-pilotd-v0.4.1/compute-pilotd-windows-x86_64.exe',
              sha256: '05542bf300d32171d619a60562d4a6c4b1d8f2c9f985e8105b6a297e3270380e',
              sizeBytes: 8276992,
              notes: null,
              checkedAt: 'unix:1797250000',
            }
          case 'data_dir_status':
          case 'reset_data_dir':
            return dataDirStatus
          case 'fw_launch_info':
            return { standalone: true, mode: 'standalone', hostApp: null }
          case 'fw_initial_command':
            return null
          case 'app_ready':
          case 'open_external_url':
          case 'plugin:event|listen':
          case 'plugin:event|unlisten':
          case 'plugin:window|is_maximized':
            return cmd === 'plugin:window|is_maximized' ? false : null
          default:
            return null
        }
      },
    }
  }
}

async function measureLayoutGeometry(frame) {
  return frame.evaluate(() => {
    const doc = document.documentElement
    const topBar = document.querySelector('.top-bar')?.getBoundingClientRect()
    const stage = document.querySelector('.stage')?.getBoundingClientRect()
    const hwCard = document.getElementById('hwSpecCard')?.getBoundingClientRect()
    return {
      docClientH: doc.clientHeight,
      docScrollH: doc.scrollHeight,
      docOverflowX: doc.scrollWidth - doc.clientWidth,
      topBarH: topBar ? Math.round(topBar.height) : 0,
      stageTop: stage ? Math.round(stage.top) : 0,
      stageH: stage ? Math.round(stage.height) : 0,
      hwCardH: hwCard ? Math.round(hwCard.height) : 0,
    }
  })
}

async function runScenarioZeroCleanFirstRun(browser, binaryPath, staticSrv) {
  console.log('\n=== Scenario 0: Pure Thin-Shell Clean Blank First-Run Onboarding ===')
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'cp-e2e-clean-'))
  const token = 'e2e-session-token-clean'
  const mockCatalogPath = path.join(tmpDir, 'mock-plugin-catalog.json')
  fs.writeFileSync(
    mockCatalogPath,
    JSON.stringify(
      {
        generatedAt: '2026-12-14T12:00:00Z',
        plugins: [
          {
            id: 'comfyui-colab',
            name: 'ComfyUI × Colab',
            description: '云端 Colab GPU / TPU 算力编排、模型拉取与本地画廊控制台',
            version: '0.4.0',
            tags: ['comfyui', 'colab', 'gpu'],
            platforms: {
              'windows-x86_64': {
                fileName: 'comfyui-colab-v0.4.0-windows-x86_64.zip',
                url: 'file:///' + mockCatalogPath.replace(/\\/g, '/'),
                sha256: '0000000000000000000000000000000000000000000000000000000000000000',
                sizeBytes: 1234,
              },
            },
          },
        ],
      },
      null,
      2,
    ),
  )
  fs.writeFileSync(
    path.join(tmpDir, 'server-config.json'),
    JSON.stringify({ plugin_index_url: 'file:///' + mockCatalogPath.replace(/\\/g, '/') }, null, 2),
  )
  const sidecar = await startSidecar(binaryPath, tmpDir, token)

  const context = await browser.newContext({ viewport: { width: 1280, height: 860 } })
  const page = await context.newPage()
  const errors = attachErrorCollectors(page, 'Scenario0')

  await page.addInitScript(buildTauriShimScript(), {
    wsUrl: sidecar.wsUrl,
    httpUrl: sidecar.baseUrl,
    token,
    dataDir: tmpDir,
    serverVersion: '0.4.1',
    initiallyInstalled: false,
  })

  try {
    // 1. Brand-new blank install: ZERO server installed, ZERO errors, calm onboarding card
    await page.goto(staticSrv.url, { waitUntil: 'networkidle' })
    await page.waitForSelector('text=未安装服务端', { timeout: 10_000 })
    await page.waitForSelector('text=安装 Compute Pilot 服务端', { timeout: 10_000 })
    assert.equal(await page.locator('[role="alert"]').count(), 0, '全新安装未装服务端时不应显示红色错误横幅')
    await page.screenshot({ path: path.join(SCREENSHOT_DIR, '00-clean-first-run-no-server.png') })
    console.log('  [PASS] 00-clean-first-run-no-server.png verified (calm blank onboarding, 0 errors)')

    // 2. Click one-click server download & start -> transitions to 0-plugin blank Plugin Center with floating auto-dismiss Toast
    await page.click('button:has-text("一键下载并启动服务端")')
    await page.waitForSelector('text=服务端在线', { timeout: 10_000 })
    await page.waitForSelector('text=已安装插件 (0)', { timeout: 10_000 })
    await page.waitForSelector('text=前往场景插件商店', { timeout: 10_000 })
    await page.waitForSelector('.pilot-toast[role="status"]', { timeout: 5_000 })
    const toastPos = await page.evaluate(() => getComputedStyle(document.querySelector('.pilot-toast')).position)
    assert.equal(toastPos, 'fixed', '成功提示应为悬浮 Toast（position: fixed），不得占位撑开页面')
    await page.screenshot({ path: path.join(SCREENSHOT_DIR, '00b-server-ready-zero-plugins.png') })
    await page.waitForFunction(() => document.querySelectorAll('.pilot-toast').length === 0, { timeout: 6_000 })
    console.log('  [PASS] 00b-server-ready-zero-plugins.png verified (floating Toast shown & auto-dismissed cleanly)')

    // 3. Open Plugin Store -> shows remote plugin ready for one-click install
    await page.click('button:has-text("前往场景插件商店")')
    await page.waitForSelector('text=官方场景插件商店', { timeout: 10_000 })
    await page.waitForSelector('button:has-text("一键安装 v0.4.0")', { timeout: 10_000 })
    await page.screenshot({ path: path.join(SCREENSHOT_DIR, '00c-store-ready-to-install.png') })
    console.log('  [PASS] 00c-store-ready-to-install.png verified (one-click install ready)')

    assert.deepEqual(errors, [], `Scenario 0 捕获到运行时/网络错误:\n${errors.join('\n')}`)
  } finally {
    await context.close()
    await sidecar.stop()
    fs.rmSync(tmpDir, { recursive: true, force: true })
  }
}

async function runScenarioA(browser, binaryPath, pluginPkgDir, staticSrv) {
  console.log('\n=== Scenario A: Partitioned Fixed-Viewport UI + Dark Zoomable Lightbox ===')
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'cp-e2e-a-'))
  const token = 'e2e-session-token-a'
  installExternalPluginInto(tmpDir, pluginPkgDir)
  seedPopulatedDataDir(tmpDir)
  const sidecar = await startSidecar(binaryPath, tmpDir, token)

  const context = await browser.newContext({ viewport: { width: 1280, height: 860 } })
  const page = await context.newPage()
  const errors = attachErrorCollectors(page, 'ScenarioA')

  await page.addInitScript(buildTauriShimScript(), {
    wsUrl: sidecar.wsUrl,
    httpUrl: sidecar.baseUrl,
    token,
    dataDir: tmpDir,
    serverVersion: '0.4.1',
    initiallyInstalled: true,
  })

  try {
    // 1. Desktop Home Page
    await page.goto(staticSrv.url, { waitUntil: 'networkidle' })
    await page.waitForSelector('text=ComfyUI × Colab', { timeout: 10_000 })
    await page.waitForSelector('text=服务端在线', { timeout: 10_000 })
    const homeOverflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
    assert.ok(homeOverflow <= 2, `Desktop Home 存在横向溢出: ${homeOverflow}px`)
    await page.screenshot({ path: path.join(SCREENSHOT_DIR, '01-desktop-home.png') })
    console.log('  [PASS] 01-desktop-home.png rendered cleanly')

    // 1b. Switch to Scenario Plugin Store tab & verify catalog rendering
    await page.click('button[role="tab"]:has-text("场景插件商店")')
    await page.waitForSelector('text=官方场景插件商店', { timeout: 10_000 })
    await page.waitForSelector('text=已安装最新', { timeout: 10_000 })
    await page.screenshot({ path: path.join(SCREENSHOT_DIR, '01b-desktop-plugin-store.png') })
    await page.click('button[role="tab"]:has-text("已安装插件")')
    console.log('  [PASS] 01b-desktop-plugin-store.png rendered cleanly')

    // 2. Enter Plugin Workbench
    await page.click('text=ComfyUI × Colab')
    const iframeEl = await page.waitForSelector('iframe', { timeout: 10_000 })
    const frame = await iframeEl.contentFrame()
    assert.ok(frame, '未找到插件 iframe')
    await frame.waitForFunction(
      () => document.querySelectorAll('#selHardware option').length === 8,
      { timeout: 10_000 },
    )

    // Verify ZERO error toast and accurate telemetry
    const errToastText = await frame.evaluate(() => {
      const el = document.getElementById('toast')
      return el && el.classList.contains('show') && el.classList.contains('err') ? el.textContent : ''
    })
    assert.equal(errToastText, '', `插件页面出现错误提示: ${errToastText}`)

    const stats = await frame.evaluate(() => ({
      balance: document.getElementById('statBalance')?.textContent?.trim(),
      rate: document.getElementById('statRate')?.textContent?.trim(),
      active: document.getElementById('statActive')?.textContent?.trim(),
      totalCU: document.getElementById('statTotalCU')?.textContent?.trim(),
      galCount: document.getElementById('navGalleryCount')?.textContent?.trim(),
    }))
    assert.equal(stats.balance, '198.50 CU')
    assert.equal(stats.rate, '0.00 /hr')
    assert.equal(stats.active, '0')
    assert.equal(stats.totalCU, '0.86 CU')
    assert.equal(stats.galCount, '2')

    // Record baseline fixed-viewport geometry!
    const baseGeo = await measureLayoutGeometry(frame)
    assert.equal(baseGeo.docScrollH, baseGeo.docClientH, '外层页面应为恒定 100vh 固定视口，不允许外层纵向滚动条')
    assert.ok(baseGeo.docOverflowX <= 2, `插件页面存在横向溢出: ${baseGeo.docOverflowX}px`)

    await page.screenshot({ path: path.join(SCREENSHOT_DIR, '02-workbench-l4.png') })
    console.log('  [PASS] 02-workbench-l4.png verified (fixed 100vh + telemetry + L4 spec)')

    // 3. Hardware switching ZERO-JUMP verification across ALL 8 accelerators!
    for (const hwId of ['H100', 'G4', 'A100', 'L4', 'T4', 'V6E1', 'V5E1', 'CPU']) {
      await frame.selectOption('#selHardware', hwId)
      const geo = await measureLayoutGeometry(frame)
      assert.equal(geo.stageH, baseGeo.stageH, `切换 ${hwId} 后舞台区高度发生跳变`)
      assert.ok(
        Math.abs(geo.hwCardH - baseGeo.hwCardH) <= 1,
        `切换 ${hwId} 导致速览卡高度跳变: L4=${baseGeo.hwCardH} vs ${hwId}=${geo.hwCardH}`,
      )
    }
    await frame.selectOption('#selHardware', 'G4')
    await frame.check('#chkHighMem')
    await page.screenshot({ path: path.join(SCREENSHOT_DIR, '03-workbench-g4-highmem.png') })
    await frame.selectOption('#selHardware', 'V6E1')
    assert.equal(await frame.evaluate(() => document.getElementById('chkHighMem').checked), false)
    console.log('  [PASS] 03-workbench-g4-highmem.png & 0px jump across ALL 8 accelerators verified')

    // Test collapsible advanced options
    await frame.click('#btnToggleAdv')
    assert.equal(await frame.locator('#inpInstance').isVisible(), true)
    await frame.click('#btnToggleAdv')
    assert.equal(await frame.locator('#inpInstance').isVisible(), false)

    // 4. Switch across ALL 5 workspaces & verify ZERO viewport/header/stage height jump!
    for (const viewId of ['gallery', 'hardware', 'assets', 'activity', 'workbench']) {
      await frame.click(`#navBar button[data-view="${viewId}"]`)
      const geo = await measureLayoutGeometry(frame)
      assert.equal(geo.docScrollH, baseGeo.docClientH, `切换到 ${viewId} 后出现外层高度变化`)
      assert.equal(geo.topBarH, baseGeo.topBarH, `切换到 ${viewId} 后顶部导航高度跳变`)
      assert.equal(geo.stageTop, baseGeo.stageTop, `切换到 ${viewId} 后舞台顶部位置跳变`)
      assert.equal(geo.stageH, baseGeo.stageH, `切换到 ${viewId} 后舞台高度跳变`)
    }
    console.log('  [PASS] All 5 partitioned workspaces keep 0px height/position jump')

    // 5. Gallery Workspace + Pure-Black Free-Zoom & Pan Lightbox E2E!
    await frame.click('#navBar button[data-view="gallery"]')
    await frame.waitForFunction(() => {
      const imgs = Array.from(document.querySelectorAll('#galleryContainer img'))
      return imgs.length === 2 && imgs.every((i) => i.complete && i.naturalWidth >= 512)
    }, { timeout: 5_000 })
    await page.screenshot({ path: path.join(SCREENSHOT_DIR, '04-gallery-grid.png') })
    console.log('  [PASS] 04-gallery-grid.png verified (2 real 640x480/512x512 PNGs)')

    // Click first image -> opens pure-black Lightbox!
    await frame.locator('#galleryContainer .thumb').first().click()
    await frame.waitForSelector('#lightbox.open', { timeout: 5_000 })
    const lbInit = await frame.evaluate(() => {
      const lbEl = document.getElementById('lightbox')
      const bg = getComputedStyle(lbEl).backgroundColor
      return {
        bg,
        counter: document.getElementById('lbCounter').textContent.trim(),
        meta: document.getElementById('lbMeta').textContent.trim(),
        zoomText: document.getElementById('lbZoomLabel').textContent.trim(),
        transform: document.getElementById('lbImg').style.transform,
      }
    })
    assert.equal(lbInit.bg, 'rgb(5, 6, 8)', `灯箱背景应为纯黑 #050608，实际为 ${lbInit.bg}`)
    assert.equal(lbInit.counter, '1 / 2')
    assert.ok(lbInit.meta.includes('×'), `灯箱应显示图像像素分辨率: ${lbInit.meta}`)
    await page.screenshot({ path: path.join(SCREENSHOT_DIR, '05-lightbox-black-fit.png') })
    console.log('  [PASS] 05-lightbox-black-fit.png verified (pure black lightbox opened)')

    // Free zoom in via mouse wheel + "+" button, then free drag pan across stage!
    const iframeBox = await iframeEl.boundingBox()
    const cx = iframeBox.x + iframeBox.width / 2
    const cy = iframeBox.y + iframeBox.height / 2
    await page.mouse.move(cx, cy)
    await page.mouse.wheel(0, -360)
    await frame.click('#lbBtnZoomIn')
    await frame.click('#lbBtnZoomIn')

    // Drag image by (+110, +65)
    await page.mouse.move(cx, cy)
    await page.mouse.down()
    await page.mouse.move(cx + 110, cy + 65, { steps: 6 })
    await page.mouse.up()

    const lbAfterZoomPan = await frame.evaluate(() => ({
      stillOpen: document.getElementById('lightbox').classList.contains('open'),
      zoomText: document.getElementById('lbZoomLabel').textContent.trim(),
      transform: document.getElementById('lbImg').style.transform,
    }))
    assert.equal(lbAfterZoomPan.stillOpen, true, '拖拽平移后灯箱不应意外关闭')
    const zoomPct = parseInt(lbAfterZoomPan.zoomText, 10)
    assert.ok(zoomPct > 130, `滚轮与按钮放大后比例应大于 130%，实际为 ${lbAfterZoomPan.zoomText}`)
    assert.ok(!lbAfterZoomPan.transform.includes('translate3d(0px, 0px'), `拖拽后应产生平移偏移: ${lbAfterZoomPan.transform}`)
    await page.screenshot({ path: path.join(SCREENSHOT_DIR, '06-lightbox-zoomed-panned.png') })
    console.log(`  [PASS] 06-lightbox-zoomed-panned.png verified (zoom=${lbAfterZoomPan.zoomText}, transform=${lbAfterZoomPan.transform})`)

    // Test 1:1 Actual Size, Next Image, and Escape close!
    await frame.click('#lbBtnActual')
    assert.equal(await frame.locator('#lbZoomLabel').textContent(), '100%')
    await frame.click('#lbBtnNext')
    assert.equal(await frame.locator('#lbCounter').textContent(), '2 / 2')
    await page.keyboard.press('Escape')
    assert.equal(await frame.evaluate(() => document.getElementById('lightbox').classList.contains('open')), false)
    console.log('  [PASS] Lightbox 1:1 reset, next image switch, and Escape close verified')

    // 6. Hardware Comparison Workspace (sort + pick H100 jumps back to Workbench!)
    await frame.click('#navBar button[data-view="hardware"]')
    assert.equal(await frame.locator('#hwTableContainer tbody tr').count(), 8)
    await page.screenshot({ path: path.join(SCREENSHOT_DIR, '07-hardware-comparison.png') })
    await frame.click('#hwSortBar button[data-sort="value"]')
    assert.ok((await frame.locator('#hwTableContainer tbody tr').first().textContent()).includes('NVIDIA L4'))
    await frame.click('#hwSortBar button[data-sort="perf"]')
    await frame.click('button[data-pick-hw="H100"]')
    assert.equal(await frame.evaluate(() => document.getElementById('view-workbench').classList.contains('active')), true)
    assert.equal(await frame.evaluate(() => document.getElementById('selHardware').value), 'H100')
    console.log('  [PASS] 07-hardware-comparison.png & pick-to-workbench verified')

    // 7. Assets Workspace (Portable HF Token CRUD + Models CRUD + Drive Bundles)
    await frame.click('#navBar button[data-view="assets"]')
    // Verify portable HF token save, masking (zero plaintext in DOM!), and clear
    const demoSecret = 'hf_e2ePortableToken987654'
    await frame.fill('#inpHFToken', demoSecret)
    await frame.click('#btnSaveHFToken')
    await frame.waitForFunction(
      () => document.getElementById('hfStatusBadge')?.textContent?.includes('已存插件数据'),
      { timeout: 5_000 },
    )
    const credCheck = await frame.evaluate((raw) => ({
      badge: document.getElementById('hfStatusBadge')?.textContent?.trim(),
      leakedRaw: document.body.textContent.includes(raw),
      clearVisible: getComputedStyle(document.getElementById('btnClearHFToken')).display !== 'none',
    }), demoSecret)
    assert.ok(credCheck.badge.includes('hf_e2eP••••7654'), `令牌脱敏显示异常: ${credCheck.badge}`)
    assert.equal(credCheck.leakedRaw, false, '明文 HF Token 不得暴露在前端 DOM 中')
    assert.equal(credCheck.clearVisible, true)

    await frame.fill('#mFilename', 'e2e_smoke_model.safetensors')
    await frame.selectOption('#mSubdir', 'loras')
    await frame.fill('#mUrl', 'https://huggingface.co/example/repo/resolve/main/e2e_smoke_model.safetensors')
    await frame.click('#btnAddModel')
    await frame.waitForSelector('#modelsTable >> text=e2e_smoke_model.safetensors', { timeout: 5_000 })
    await page.screenshot({ path: path.join(SCREENSHOT_DIR, '08-assets-models.png') })
    await frame.click('button[data-del-model="e2e_smoke_model.safetensors"]')
    await frame.waitForFunction(
      () => !document.getElementById('modelsTable').textContent.includes('e2e_smoke_model.safetensors'),
      { timeout: 5_000 },
    )
    await frame.click('#btnClearHFToken')
    await frame.waitForFunction(
      () => document.getElementById('hfStatusBadge')?.textContent?.includes('未配置'),
      { timeout: 5_000 },
    )
    await frame.click('#assetSubBar button[data-asset-tab="drive"]')
    assert.ok((await frame.locator('#driveContainer').textContent()).includes('comfyui-env-v1.0.2.tar.zst'))
    await page.screenshot({ path: path.join(SCREENSHOT_DIR, '09-assets-drive.png') })
    console.log('  [PASS] 08-assets-models.png (HF token CRUD + mask + models CRUD) & 09-assets-drive.png verified')

    // 8. Activity Workspace (Ledger + Dark Live Logs)
    await frame.click('#navBar button[data-view="activity"]')
    assert.ok((await frame.locator('#ledgerContainer').textContent()).includes('0.86 (实测)'))
    await page.screenshot({ path: path.join(SCREENSHOT_DIR, '10-activity-ledger.png') })
    await frame.click('#activitySubBar button[data-act-tab="logs"]')
    assert.equal(await frame.locator('#logBox').isVisible(), true)
    console.log('  [PASS] 10-activity-ledger.png & live logs pane verified')

    // 9. Desktop Settings Page (zero inputs, zero layout-shifting banners on check update!)
    await page.click('button[aria-label="服务器与设置"]')
    await page.waitForSelector('text=数据目录', { timeout: 5_000 })
    await page.waitForSelector('text=https://raw.githubusercontent.com/eucli-projects/compute-pilot/main/catalog.json', { timeout: 5_000 })
    const inputCount = await page.locator('.reference-settings-panel input').count()
    assert.equal(inputCount, 0, '服务端在线更新应完全内置，不应在主设置页暴露冗余输入框')
    const dlDisabled = await page.locator('button:has-text("下载并更新服务端")').isDisabled()
    assert.equal(dlDisabled, false, '下载并更新服务端按钮应直接可用')
    const beforePanelRect = await page.locator('.reference-settings-panel').first().boundingBox()
    await page.click('button:has-text("检查更新")')
    await page.waitForSelector('.pilot-toast[role="status"]', { timeout: 5_000 })
    const afterPanelRect = await page.locator('.reference-settings-panel').first().boundingBox()
    assert.equal(Math.round(afterPanelRect.y), Math.round(beforePanelRect.y), '点击检查更新弹出 Toast 时设置面板纵向位置不得下移跳动')
    assert.equal(Math.round(afterPanelRect.height), Math.round(beforePanelRect.height), '点击检查更新后设置面板高度不得撑开跳动')
    assert.equal(await page.locator('.reference-error-card, .pilot-notice-card').count(), 0, '全站禁止残留顶栏内联占位提示块')
    await page.screenshot({ path: path.join(SCREENSHOT_DIR, '11-desktop-settings.png') })
    console.log('  [PASS] 11-desktop-settings.png verified (0px shift on check-update + floating Toast + zero inline banners)')

    assert.deepEqual(errors, [], `Scenario A 捕获到运行时/网络错误:\n${errors.join('\n')}`)
  } catch (err) {
    if (errors.length > 0) {
      console.error('Captured browser errors before failure:\n' + errors.join('\n'))
    }
    throw err
  } finally {
    await context.close()
    await sidecar.stop()
    fs.rmSync(tmpDir, { recursive: true, force: true })
  }
}

async function runScenarioB(browser, binaryPath, pluginPkgDir) {
  console.log('\n=== Scenario B: Brand-New Cold-Start Empty Data Dir ===')
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'cp-e2e-b-'))
  const token = 'e2e-session-token-b'
  installExternalPluginInto(tmpDir, pluginPkgDir)
  const sidecar = await startSidecar(binaryPath, tmpDir, token)

  const context = await browser.newContext({ viewport: { width: 1280, height: 860 } })
  const page = await context.newPage()
  const errors = attachErrorCollectors(page, 'ScenarioB')

  try {
    const pluginUrl = `${sidecar.baseUrl}/plugins/comfyui-colab/ui/?token=${encodeURIComponent(token)}&pluginId=comfyui-colab`
    await page.goto(pluginUrl, { waitUntil: 'networkidle' })
    await page.waitForFunction(
      () => document.querySelectorAll('#selHardware option').length === 8,
      { timeout: 10_000 },
    )
    const state = await page.evaluate(() => ({
      balance: document.getElementById('statBalance')?.textContent?.trim(),
      rate: document.getElementById('statRate')?.textContent?.trim(),
      errToast: document.getElementById('toast')?.classList.contains('err') && document.getElementById('toast')?.classList.contains('show'),
    }))
    assert.equal(state.balance, '待刷新')
    assert.equal(state.rate, '0.00 /hr')
    assert.equal(state.errToast, false)
    await page.screenshot({ path: path.join(SCREENSHOT_DIR, '12-cold-start.png') })
    assert.deepEqual(errors, [], `Scenario B 捕获到运行时/网络错误:\n${errors.join('\n')}`)
    console.log('  [PASS] 12-cold-start.png verified (zero errors on empty data dir)')
  } finally {
    await context.close()
    await sidecar.stop()
    fs.rmSync(tmpDir, { recursive: true, force: true })
  }
}

async function main() {
  assert.ok(fs.existsSync(DIST_DIR), `desktop/dist 未构建，请先执行 pnpm run build:ui`)
  const binaryPath = findSidecarBinary()
  const pluginPkgDir = findExternalPluginPackage()
  const launchOpts = { headless: true, ...findBrowserExecutable() }

  // 每次运行先清空上一批截图，恒定只保留最新一批（约 1 MB），零堆积
  fs.rmSync(SCREENSHOT_DIR, { recursive: true, force: true })
  fs.mkdirSync(SCREENSHOT_DIR, { recursive: true })

  console.log(`Sidecar: ${binaryPath}`)
  console.log(`External Plugin: ${pluginPkgDir}`)
  console.log(`Browser: ${launchOpts.executablePath || launchOpts.channel}`)
  console.log(`Screenshots: ${SCREENSHOT_DIR}`)

  const staticSrv = await startStaticServer(DIST_DIR)
  const browser = await chromium.launch(launchOpts)
  try {
    await runScenarioZeroCleanFirstRun(browser, binaryPath, staticSrv)
    await runScenarioA(browser, binaryPath, pluginPkgDir, staticSrv)
    await runScenarioB(browser, binaryPath, pluginPkgDir)
    console.log('\nALL PLAYWRIGHT UI E2E CHECKS PASSED (0 errors, 0px jump, 0.00 CU)')
  } finally {
    await browser.close()
    staticSrv.server.close()
  }
}

main().catch((err) => {
  console.error('\nPLAYWRIGHT UI E2E FAILED:', err)
  process.exit(1)
})
