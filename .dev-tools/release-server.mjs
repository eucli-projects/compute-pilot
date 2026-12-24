#!/usr/bin/env node
/**
 * compute-pilot 本体服务端发布包装脚本（遵循三层解耦发布体系规范）
 *
 * 职责边界：
 *   - 源码树纯只读：所有编译产物与临时模板均输出到系统临时目录，绝不污染仓库；
 *   - 先离线自检：校验三段式正式 SemVer、编译 compute-pilotd / compute-pilot、执行 --version 实机探测并生成 SHA256SUMS.txt；
 *   - 零 GitHub API / 零密钥：全部远端索引预检、Release 上传、静态索引写回与失败回滚交由本机 `eucli-release` 事务引擎执行。
 */
import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import crypto from 'node:crypto'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const REPO_ROOT = path.resolve(__dirname, '..')
const SEMVER_STRICT = /^\d+\.\d+\.\d+$/

const DEFAULT_RELEASE_REPO = 'eucli-projects/compute-pilot'
const DEFAULT_INDEX_REPO = 'eucli-projects/compute-pilot'

function parseArgs(argv) {
  const opts = {
    releaseRepo: DEFAULT_RELEASE_REPO,
    indexRepo: DEFAULT_INDEX_REPO,
    dryRun: false,
    offlineOnly: false,
    force: false,
    platform: 'windows-x86_64',
    outDir: '',
  }
  for (let i = 0; i < argv.length; i++) {
    const a = argv[i]
    if (a === '--dry-run') opts.dryRun = true
    else if (a === '--offline-only') opts.offlineOnly = true
    else if (a === '--force') opts.force = true
    else if (a === '--release-repo') {
      const value = argv[++i]
      if (!value) throw new Error('--release-repo 需要参数 <owner/repo>')
      opts.releaseRepo = value
    } else if (a === '--index-repo') {
      const value = argv[++i]
      if (!value) throw new Error('--index-repo 需要参数 <owner/repo>')
      opts.indexRepo = value
    } else if (a === '--out-dir') {
      const value = argv[++i]
      if (!value) throw new Error('--out-dir 需要参数 <dir>')
      opts.outDir = path.resolve(value)
    } else if (a === '--help' || a === '-h') {
      console.log(
        `Usage: node .dev-tools/release-server.mjs [--release-repo ${DEFAULT_RELEASE_REPO}] [--index-repo ${DEFAULT_INDEX_REPO}] [--dry-run] [--offline-only] [--force] [--out-dir <dir>]`
      )
      process.exit(0)
    } else {
      throw new Error(`未知参数: ${a}`)
    }
  }
  return opts
}

function readServerVersion() {
  const typesPath = path.join(REPO_ROOT, 'internal', 'protocol', 'types.go')
  const raw = fs.readFileSync(typesPath, 'utf8')
  const m = raw.match(/ServerVersion\s*=\s*"([^"]+)"/)
  if (!m) throw new Error(`未能在 ${typesPath} 中解析 ServerVersion`)
  const version = m[1].trim()
  if (!SEMVER_STRICT.test(version)) {
    throw new Error(`正式发布仅允许三段式 SemVer（x.y.z），当前为: ${version}`)
  }
  return version
}

function runCmd(cmd, args, cwd, extraEnv = {}) {
  const res = spawnSync(cmd, args, {
    cwd,
    env: { ...process.env, ...extraEnv },
    encoding: 'utf8',
    windowsHide: true,
  })
  if (res.error) throw new Error(`执行 ${cmd} 失败: ${res.error.message}`)
  if (res.status !== 0) {
    throw new Error(`${cmd} ${args.join(' ')} 失败 (exit=${res.status}):\n${res.stdout || ''}\n${res.stderr || ''}`)
  }
  return String(res.stdout || '')
}

function sha256File(filePath) {
  const h = crypto.createHash('sha256')
  h.update(fs.readFileSync(filePath))
  return h.digest('hex')
}

function main() {
  const opts = parseArgs(process.argv.slice(2))
  const version = readServerVersion()
  const tmpBase = opts.outDir || fs.mkdtempSync(path.join(os.tmpdir(), 'cp-server-release-'))
  fs.mkdirSync(tmpBase, { recursive: true })
  const shouldClean = !opts.outDir

  try {
    console.log(
      `[release-server] version=${version} releaseRepo=${opts.releaseRepo} indexRepo=${opts.indexRepo} stage=${tmpBase}`
    )

    const daemonName = `compute-pilotd-${opts.platform}.exe`
    const cliName = `compute-pilot-${opts.platform}.exe`
    const daemonPath = path.join(tmpBase, daemonName)
    const cliPath = path.join(tmpBase, cliName)

    // 1. 在仓外临时目录静态编译双二进制（源码树零污染）
    runCmd('go', ['build', '-trimpath', '-ldflags=-s -w', '-o', daemonPath, './cmd/compute-pilotd'], REPO_ROOT, {
      GOOS: 'windows',
      GOARCH: 'amd64',
    })
    runCmd('go', ['build', '-trimpath', '-ldflags=-s -w', '-o', cliPath, './cmd/compute-pilot'], REPO_ROOT, {
      GOOS: 'windows',
      GOARCH: 'amd64',
    })

    // 2. 离线自检：非空校验 + 版本实机探测 + SHA-256 清单
    for (const [label, binPath, probeArgs, expectedPrefix] of [
      ['daemon', daemonPath, ['--version'], `compute-pilotd ${version}`],
      ['cli', cliPath, ['version'], `compute-pilot ${version}`],
    ]) {
      const stat = fs.statSync(binPath)
      assert.ok(stat.size > 100_000, `${label} 二进制体积异常: ${stat.size}`)
      const probe = runCmd(binPath, probeArgs, tmpBase).trim()
      assert.ok(probe.startsWith(expectedPrefix), `${label} 版本探测不匹配: got="${probe}" wantPrefix="${expectedPrefix}"`)
      console.log(`[offline-check] PASS ${path.basename(binPath)} (${stat.size} B, version="${probe}")`)
    }

    const sumsLines = [
      `${sha256File(daemonPath)}  ${daemonName}`,
      `${sha256File(cliPath)}  ${cliName}`,
    ]
    const sumsPath = path.join(tmpBase, 'SHA256SUMS.txt')
    fs.writeFileSync(sumsPath, sumsLines.join('\n') + '\n', 'utf8')

    // 3. 构造 eucli-release 静态索引条目模板
    const entryTemplate = {
      id: '{{id}}',
      name: 'Compute Pilot Server',
      version: '{{version}}',
      tag: '{{tag}}',
      description: 'Compute Pilot 领域无关微内核服务端（compute-pilotd）与独立薄客户端命令行（compute-pilot）',
      releaseUrl: '{{releaseUrl}}',
      updatedAt: '{{generatedAt}}',
      platforms: {
        [opts.platform]: {
          fileName: '{{assets[0].fileName}}',
          url: '{{assets[0].downloadUrl}}',
          sha256: '{{assets[0].sha256}}',
          sizeBytes: '{{assets[0].sizeBytes}}',
        },
      },
      assets: '{{assets}}',
    }
    const entryPath = path.join(tmpBase, 'entry.template.json')
    fs.writeFileSync(entryPath, JSON.stringify(entryTemplate, null, 2) + '\n', 'utf8')

    if (opts.offlineOnly) {
      console.log('[release-server] --offline-only completed cleanly.')
      return
    }

    // 4. 转调 eucli-release 事务引擎（先预检远端索引 -> 先传资产 -> 后写回 catalog.json）
    const relArgs = [
      'publish',
      '--release-repo',
      opts.releaseRepo,
      '--tag-template',
      '{id}-v{version}',
      '--id',
      'compute-pilotd',
      '--version',
      version,
      '--name',
      `Compute Pilot Server v${version}`,
      '--description',
      `Compute Pilot standalone microkernel server & CLI v${version}`,
      '--asset',
      daemonPath,
      '--asset',
      cliPath,
      '--asset',
      sumsPath,
      '--entry',
      entryPath,
      '--index-repo',
      opts.indexRepo,
      '--index-branch',
      'main',
      '--index-mode',
      'aggregate-array',
      '--index-file',
      'catalog.json',
      '--array-field',
      'releases',
      '--id-field',
      'id',
      '--version-field',
      'version',
      '--sort-by',
      'id',
      '--timestamp-field',
      'generatedAt',
      '--require-existing-index',
      '--history-field',
      'versions',
    ]
    if (opts.dryRun) relArgs.push('--dry-run')
    if (opts.force) relArgs.push('--force')
    relArgs.push('--json')

    console.log(`[release-server] invoking eucli-release (${opts.dryRun ? 'dry-run' : 'live'})...`)
    const out = runCmd('eucli-release', relArgs, REPO_ROOT)
    console.log(out.trim())
  } finally {
    if (shouldClean) {
      fs.rmSync(tmpBase, { recursive: true, force: true })
    }
  }
}

main()
