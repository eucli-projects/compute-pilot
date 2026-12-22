#!/usr/bin/env node
// verify-static-lint：compute-pilot 三语言统一静态检查原子（对齐 HYP 20261208063549456 / 20261210184440988）。
//
// 默认模式依次执行 4 项静态检查：
//   1. TypeScript 类型检查（desktop: tsc --noEmit）
//   2. TypeScript / React 广义 Lint（desktop: eslint .）
//   3. Go 服务端与薄 CLI 广义 Lint（golangci-lint config verify + run）
//   4. Rust 桌面外壳广义 Lint（desktop/src-tauri: cargo clippy --all-targets -- -D warnings）
// --rust-test 模式复用同一零工作区污染保护执行 Rust 单测。

import { spawnSync } from 'node:child_process'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import process from 'node:process'
import { fileURLToPath } from 'node:url'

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
  '<head><meta charset="utf-8"><title>compute-pilot static-lint placeholder</title></head>',
  '<body></body>',
  '</html>',
  '',
].join('\n')

class ToolError extends Error {
  constructor(message) {
    super(message)
    this.name = 'ToolError'
  }
}

function log(message) {
  process.stdout.write(`[verify-static-lint] ${message}\n`)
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

function snapshotSchemaFiles() {
  const snapshot = new Map()
  if (!fs.existsSync(SCHEMA_DIR)) return snapshot
  for (const name of fs.readdirSync(SCHEMA_DIR)) {
    if (!name.toLowerCase().endsWith('.json')) continue
    snapshot.set(name, fs.readFileSync(path.join(SCHEMA_DIR, name)))
  }
  return snapshot
}

function restoreSchemaFiles(snapshot) {
  if (!fs.existsSync(SCHEMA_DIR)) {
    if (snapshot.size === 0) return []
    return [`受控 schema 目录在运行后被删除：${SCHEMA_DIR}`]
  }
  const failures = []
  for (const [name, originalBytes] of snapshot) {
    const filePath = path.join(SCHEMA_DIR, name)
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
  for (const name of fs.readdirSync(SCHEMA_DIR)) {
    if (!name.toLowerCase().endsWith('.json') || snapshot.has(name)) continue
    try {
      fs.rmSync(path.join(SCHEMA_DIR, name), { force: true })
    } catch (error) {
      failures.push(`删除新增 schema ${name} 失败：${errorText(error)}`)
    }
  }
  return failures
}

function createRustWorkspaceGuard() {
  const snapshot = snapshotSchemaFiles()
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
      const failures = [...restoreSchemaFiles(snapshot)]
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
  section(1, 4, 'TypeScript 类型检查（desktop: tsc --noEmit）')
  runCommand('pnpm run typecheck', 'pnpm', ['run', 'typecheck'], { cwd: DESKTOP_DIR })

  section(2, 4, 'TypeScript / React 广义 Lint（desktop: eslint .）')
  runCommand('pnpm run lint', 'pnpm', ['run', 'lint'], { cwd: DESKTOP_DIR })

  section(3, 4, 'Go 服务端与 CLI 广义 Lint（golangci-lint）')
  runCommand('golangci-lint config verify', 'golangci-lint', ['config', 'verify', '--config', '.golangci.yml'])
  runCommand('golangci-lint run', 'golangci-lint', ['run', '--config', '.golangci.yml', '--max-issues-per-linter=0', '--max-same-issues=0', './...'])
  runCommand('golangci-lint run (.dev-tools)', 'golangci-lint', ['run', '--config', path.join('..', '.golangci.yml'), '--max-issues-per-linter=0', '--max-same-issues=0', './...'], { cwd: path.join(REPO_ROOT, '.dev-tools') })

  section(4, 4, 'Rust 桌面外壳广义 Lint（cargo clippy --all-targets -- -D warnings）')
  runRustCheck('clippy')

  log('PASS：4/4 项三语言静态检查全部通过')
}

function main() {
  const startedAt = Date.now()
  const args = process.argv.slice(2)
  let mode = 'clippy'
  for (const arg of args) {
    if (arg === '--rust-test') mode = 'test'
    else if (arg === '-h' || arg === '--help') {
      process.stdout.write('用法：node .dev-tools/general-verification-tools/verify-static-lint/run.mjs [--rust-test]\n')
      return
    } else {
      throw new ToolError(`未知参数：${arg}`)
    }
  }
  if (mode === 'test') {
    runRustCheck('test')
    log(`PASS：Rust 单测通过（耗时 ${Date.now() - startedAt}ms）`)
    return
  }
  runStaticChecks()
  log(`总耗时 ${Date.now() - startedAt}ms`)
}

try {
  main()
} catch (error) {
  process.stderr.write(`[verify-static-lint] 错误：${errorText(error)}\n`)
  process.exitCode = 1
}
