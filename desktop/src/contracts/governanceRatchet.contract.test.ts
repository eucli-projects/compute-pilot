// 源码治理棘轮：全仓计数只允许下降，不允许因清单扩大或路径失效而静默回升。
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'
import { scanSourceContracts } from '../testing/sourceContractScan'

const DESKTOP_SRC_DIR = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')

// 模板白板基线：
//   useEffect 仅允许在受控入口壳 src/main.tsx（4 处，业务组件 0 处）；
//   原生定时器仅允许在受控通信层 src/directClient.ts（4 处，业务组件 0 处）；
//   @tauri-apps/* 仅允许在受控适配层（directClient / externalLinkGuard / main）。
const USE_EFFECT_CALL_BASELINE = 4
const TIMER_CALL_BASELINE = 4

const CONTROLLED_TAURI_FILES = new Set([
  'src/directClient.ts',
  'src/externalLinkGuard.ts',
  'src/main.tsx',
])
const CONTROLLED_USE_EFFECT_FILES = new Set(['src/main.tsx'])
const CONTROLLED_TIMER_FILES = new Set(['src/directClient.ts'])

describe('源码治理棘轮', () => {
  const scan = scanSourceContracts()

  it('扫描到的生产源码文件数大于 0（防止路径失效静默通过）', () => {
    expect(scan.sourceFileCount).toBeGreaterThan(0)
  })

  it(`全仓 useEffect 调用总数不超过基线 ${USE_EFFECT_CALL_BASELINE} 且仅位于受控入口壳`, () => {
    expect(scan.useEffectCalls.length).toBeLessThanOrEqual(
      USE_EFFECT_CALL_BASELINE,
    )
    const outside = scan.useEffectCalls.filter(
      (site) => !CONTROLLED_USE_EFFECT_FILES.has(site.file),
    )
    expect(outside).toEqual([])
  })

  it(`全仓原生定时器调用总数不超过基线 ${TIMER_CALL_BASELINE} 且仅位于受控通信层`, () => {
    expect(scan.timerCalls.length).toBeLessThanOrEqual(TIMER_CALL_BASELINE)
    const outside = scan.timerCalls.filter(
      (site) => !CONTROLLED_TIMER_FILES.has(site.file),
    )
    expect(outside).toEqual([])
  })

  it('受控适配层之外不存在 @tauri-apps/* 静态/动态导入与再导出', () => {
    const outside = scan.tauriImports.filter(
      (site) => !CONTROLLED_TAURI_FILES.has(site.file),
    )
    expect(outside).toEqual([])
  })

  it('PluginHostPage 卸载或切换页面绝不触发停机或中断服务端实例生命周期', () => {
    const src = fs.readFileSync(path.join(DESKTOP_SRC_DIR, 'PluginHostPage.tsx'), 'utf8')
    expect(src).not.toContain('pilot.stop')
    expect(src).not.toContain('/instances/stop')
    expect(src).not.toContain('AbortController')
  })

  it('HomePage 必须中文化展示实例状态并在未就绪前禁用打开按钮', () => {
    const src = fs.readFileSync(path.join(DESKTOP_SRC_DIR, 'HomePage.tsx'), 'utf8')
    expect(src).toContain('formatInstanceStateLabel')
    expect(src).toContain("disabled={inst.state !== 'ready'}")
    expect(src).not.toMatch(/>\s*\{inst\.state\}\s*</)
  })
})
