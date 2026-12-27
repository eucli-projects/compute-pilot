#!/usr/bin/env node
// verify-app-lint：compute-pilot 桌面端（TypeScript / ESLint / Rust）静态检查插槽原子。
// Go 静态门禁统一由 .dev-tools/cmd/verify-static-lint 覆盖（含主仓与 .dev-tools）。
//
// 默认模式依次执行 3 项静态检查：
//   1. TypeScript 类型检查（desktop: tsc --noEmit）
//   2. TypeScript / React 广义 Lint（desktop: eslint .）
//   3. Rust 桌面外壳广义 Lint（desktop/src-tauri: cargo clippy --all-targets -- -D warnings）
// --rust-test 模式复用同一零工作区污染保护执行 Rust 单测。

import { spawnSync } from 'node:child_process'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import process from 'node:process'
import { fileURLToPath, pathToFileURL } from 'node:url'

const SCRIPT_PATH = fileURLToPath(import.meta.url)
const SCRIPT_DIR = path.dirname(SCRIPT_PATH)
const REPO_ROOT = path.resolve(SCRIPT_DIR, '..', '..', '..')
const DESKTOP_DIR = path.join(REPO_ROOT, 'desktop')
const SCHEMA_DIR = path.join(DESKTOP_DIR, 'src-tauri', 'gen', 'schemas')
const FRONTEND_DIST_INDEX = path.join(DESKTOP_DIR, 'dist', 'index.html')
const CARGO_TARGET_DIR_OVERRIDE = path.join(os.tmpdir(), 'compute-pilot-cargo-target')
const MAX_INLINE_CARGO_TARGET_PATH = 100
const IS_WINDOWS = process.platform === 'win32'

const FRONTEND_INDEX_PLACEHOLDER = [
  '<!doctype html>',
  '<html lang="zh-CN">',
  '<head><meta charset="utf-8"><title>compute-pilot verify-app-lint placeholder</title></head>',
  '<body></body>',
  '</html>',
  '',
].join('\n')

const HELP_TEXT = `桌面端前端与 Rust 静态检查插槽（verify-app-lint）

用法：
  node .dev-tools/general-verification-tools/verify-app-lint/run.mjs [选项]

选项：
  --rust-test  只执行 Rust 单元测试（cargo test --bins），复用零污染保护
  -h, --help   显示本帮助

默认模式依次执行：
  1. pnpm --dir desktop run typecheck（tsc --noEmit）
  2. pnpm --dir desktop run lint（eslint .）
  3. cargo clippy --manifest-path desktop/src-tauri/Cargo.toml --all-targets -- -D warnings
`

class ToolError extends Error {
  constructor(message) {
    super(message)
    this.name = 'ToolError'
  }
}

export function parseArgs(argv = []) {
  const options = { rustTest: false, help: false }
  for (const arg of argv) {
    if (arg === '--rust-test') {
      options.rustTest = true
    } else if (arg === '-h' || arg === '--help') {
      options.help = true
    } else {
      throw new ToolError(`未知参数：${arg}；使用 --help 查看用法`)
    }
  }
  return options
}

function log(message) {
  process.stdout.write(`[verify-app-lint] ${message}\n`)
}

function section(index, total, title) {
  process.stdout.write(`\n===== [${index}/${total}] ${title} =====\n`)
}

function errorText(error) {
  return String(error?.message || error || '未知错误')
}

function relativePath(filePath) {
  return path.relative(REPO_ROOT, filePath).split(path.sep).join('/')
}

function runCommand(label, command, args, options = {}) {
  const cwd = options.cwd || REPO_ROOT
  const startedAt = Date.now()
  log(`执行「${label}」：${command} ${args.join(' ')}（cwd=${relativePath(cwd) || '.'}）`)

  const result = IS_WINDOWS
    ? spawnSync('cmd.exe', ['/d', '/c', [command, ...args].join(' ')], {
      cwd,
      stdio: 'inherit',
      windowsHide: true,
      env: options.env || process.env,
    })
    : spawnSync(command, args, {
      cwd,
      stdio: 'inherit',
      windowsHide: true,
      env: options.env || process.env,
    })

  const elapsedMs = Date.now() - startedAt
  if (result.error) {
    throw new ToolError(`「${label}」无法执行：${errorText(result.error)}`)
  }
  if (result.status !== 0) {
    throw new ToolError(`「${label}」失败（退出码 ${result.status ?? 'null'}，耗时 ${elapsedMs}ms）`)
  }
  log(`通过「${label}」（耗时 ${elapsedMs}ms）`)
}

function createCargoEnv() {
  const env = { ...process.env }
  const defaultTargetDir = path.join(DESKTOP_DIR, 'src-tauri', 'target')
  if (!env.CARGO_TARGET_DIR && defaultTargetDir.length > MAX_INLINE_CARGO_TARGET_PATH) {
    env.CARGO_TARGET_DIR = CARGO_TARGET_DIR_OVERRIDE
    log(`工作树过深（${defaultTargetDir.length} > ${MAX_INLINE_CARGO_TARGET_PATH}），CARGO_TARGET_DIR 改用 ${CARGO_TARGET_DIR_OVERRIDE}`)
  }
  return env
}

export function snapshotSchemaFiles(schemaDir = SCHEMA_DIR) {
  const snapshot = new Map()
  if (!fs.existsSync(schemaDir)) return snapshot
  for (const name of fs.readdirSync(schemaDir)) {
    if (!name.toLowerCase().endsWith('.json')) continue
    const filePath = path.join(schemaDir, name)
    if (!fs.statSync(filePath).isFile()) continue
    snapshot.set(name, fs.readFileSync(filePath))
  }
  return snapshot
}

export function restoreSchemaFiles(snapshot, schemaDir = SCHEMA_DIR) {
  if (!fs.existsSync(schemaDir)) {
    if (snapshot.size === 0) return []
    return [`受控 schema 目录在运行后被删除：${schemaDir}`]
  }
  const failures = []
  for (const [name, originalBytes] of snapshot) {
    const filePath = path.join(schemaDir, name)
    let currentBytes = null
    try {
      currentBytes = fs.readFileSync(filePath)
    } catch {
      currentBytes = null
    }
    if (currentBytes && currentBytes.equals(originalBytes)) continue
    try {
      fs.writeFileSync(filePath, originalBytes)
    } catch (error) {
      failures.push(`恢复 ${name} 失败：${errorText(error)}`)
    }
  }
  for (const name of fs.readdirSync(schemaDir)) {
    if (!name.toLowerCase().endsWith('.json') || snapshot.has(name)) continue
    try {
      fs.rmSync(path.join(schemaDir, name), { force: true })
    } catch (error) {
      failures.push(`删除新增 schema ${name} 失败：${errorText(error)}`)
    }
  }
  return failures
}

function createRustWorkspaceGuard() {
  const snapshot = snapshotSchemaFiles(SCHEMA_DIR)
  const created = { files: [], directories: [] }
  if (!fs.existsSync(FRONTEND_DIST_INDEX)) {
    const dir = path.dirname(FRONTEND_DIST_INDEX)
    if (!fs.existsSync(dir)) {
      fs.mkdirSync(dir, { recursive: true })
      created.directories.push(dir)
    }
    fs.writeFileSync(FRONTEND_DIST_INDEX, FRONTEND_INDEX_PLACEHOLDER)
    created.files.push(FRONTEND_DIST_INDEX)
  }
  return {
    cargoEnv: createCargoEnv(),
    restore() {
      const failures = [...restoreSchemaFiles(snapshot, SCHEMA_DIR)]
      for (const f of created.files) {
        try { fs.rmSync(f, { force: true }) } catch (e) { failures.push(errorText(e)) }
      }
      for (const d of created.directories) {
        try {
          if (fs.existsSync(d) && fs.readdirSync(d).length === 0) fs.rmdirSync(d)
        } catch (e) { failures.push(errorText(e)) }
      }
      return failures.length > 0 ? new ToolError(`Rust 零污染恢复失败：\n${failures.join('\n')}`) : null
    },
  }
}

function runRustCheck(mode) {
  const label = mode === 'test' ? 'cargo test（Rust 桌面壳单测）' : 'cargo clippy（--all-targets -- -D warnings）'
  const args = mode === 'test'
    ? ['test', '--manifest-path', 'desktop/src-tauri/Cargo.toml', '--bins']
    : ['clippy', '--manifest-path', 'desktop/src-tauri/Cargo.toml', '--all-targets', '--', '-D', 'warnings']

  const guard = createRustWorkspaceGuard()
  let runError = null
  try {
    runCommand(label, 'cargo', args, { env: guard.cargoEnv })
  } catch (error) {
    runError = error
  }
  const restoreError = guard.restore()
  if (restoreError) {
    throw runError ? new ToolError(`${errorText(runError)}\n${errorText(restoreError)}`) : restoreError
  }
  if (runError) throw runError
}

function runStaticChecks() {
  section(1, 3, 'TypeScript 类型检查（desktop: tsc --noEmit）')
  runCommand('pnpm run typecheck', 'pnpm', ['run', 'typecheck'], { cwd: DESKTOP_DIR })

  section(2, 3, 'TypeScript / React 广义 Lint（desktop: eslint .）')
  runCommand('pnpm run lint', 'pnpm', ['run', 'lint'], { cwd: DESKTOP_DIR })

  section(3, 3, 'Rust 桌面外壳广义 Lint（cargo clippy --all-targets -- -D warnings）')
  runRustCheck('clippy')

  log('PASS：3/3 项桌面端前端与 Rust 静态检查全部通过')
}

export function main(argv = process.argv.slice(2)) {
  const startedAt = Date.now()
  const options = parseArgs(argv)
  if (options.help) {
    process.stdout.write(HELP_TEXT)
    return 0
  }
  if (options.rustTest) {
    runRustCheck('test')
    log(`PASS：Rust 单测通过（耗时 ${Date.now() - startedAt}ms）`)
    return 0
  }
  runStaticChecks()
  log(`总耗时 ${Date.now() - startedAt}ms`)
  return 0
}

const isDirectRun =
  process.argv[1] !== undefined &&
  pathToFileURL(path.resolve(process.argv[1])).href === import.meta.url

if (isDirectRun) {
  try {
    process.exitCode = main()
  } catch (error) {
    process.stderr.write(`[verify-app-lint] 错误：${errorText(error)}\n`)
    process.exitCode = 1
  }
}
