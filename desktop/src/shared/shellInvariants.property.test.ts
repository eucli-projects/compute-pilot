// 壳级纯函数不变量属性测试：使用 fast-check 与固定种子验证，支持 PROPERTY_SEED 覆盖复现。
import fc from 'fast-check'
import { describe, expect, it } from 'vitest'
import { clamp, snapValue } from '../components/TracklessSlider'
import { endpointUrlWithToken } from '../directClient'
import { isExternalHref } from '../externalLinkGuard'
import { formatInstanceStateLabel, syncInstanceStates } from './instanceNotify'
import type { InstanceSummary } from '../types'

const DEFAULT_SEED = 20261211
const DEFAULT_RUNS = 120

function resolvePropertySeed(): number {
  const raw = process.env.PROPERTY_SEED
  if (raw === undefined || raw.trim() === '') return DEFAULT_SEED
  const parsed = Number.parseInt(raw, 10)
  if (!Number.isSafeInteger(parsed)) {
    throw new Error(`PROPERTY_SEED 不是合法安全整数：${raw}`)
  }
  return parsed
}

const PROPERTY_OPTIONS = {
  seed: resolvePropertySeed(),
  numRuns: DEFAULT_RUNS,
}

const BASE_HREF = 'http://tauri.localhost/index.html'

describe('壳级纯函数属性不变量', () => {
  it('snapValue 始终落在 [min, max] 区间、幂等且对输入单调不减', () => {
    fc.assert(
      fc.property(
        fc.integer({ min: -500, max: 500 }),
        fc.integer({ min: 1, max: 500 }),
        fc.constantFrom(1, 2, 5, 10, 0.5, 0.25),
        fc.double({ min: -1000, max: 1000, noNaN: true, noDefaultInfinity: true }),
        fc.double({ min: -1000, max: 1000, noNaN: true, noDefaultInfinity: true }),
        (min, span, step, a, b) => {
          const max = min + span
          const snappedA = snapValue(a, min, max, step)
          expect(snappedA).toBeGreaterThanOrEqual(min)
          expect(snappedA).toBeLessThanOrEqual(max)
          expect(snapValue(snappedA, min, max, step)).toBe(snappedA)

          const low = Math.min(a, b)
          const high = Math.max(a, b)
          expect(snapValue(low, min, max, step)).toBeLessThanOrEqual(
            snapValue(high, min, max, step),
          )
        },
      ),
      PROPERTY_OPTIONS,
    )
  })

  it('clamp 对任意有限输入满足区间约束与幂等性', () => {
    fc.assert(
      fc.property(
        fc.double({ min: -1e6, max: 1e6, noNaN: true, noDefaultInfinity: true }),
        fc.double({ min: -1e6, max: 1e6, noNaN: true, noDefaultInfinity: true }),
        fc.double({ min: -1e6, max: 1e6, noNaN: true, noDefaultInfinity: true }),
        (x, bound1, bound2) => {
          const min = Math.min(bound1, bound2)
          const max = Math.max(bound1, bound2)
          const clamped = clamp(x, min, max)
          expect(clamped).toBeGreaterThanOrEqual(min)
          expect(clamped).toBeLessThanOrEqual(max)
          expect(clamp(clamped, min, max)).toBe(clamped)
        },
      ),
      PROPERTY_OPTIONS,
    )
  })

  it('endpointUrlWithToken 对任意环回端口与非空令牌均保持无损往返', () => {
    fc.assert(
      fc.property(
        fc.integer({ min: 1, max: 65535 }),
        fc.string({ minLength: 1, maxLength: 64 }),
        fc.boolean(),
        (port, token, withQuery) => {
          const baseUrl = withQuery
            ? `ws://127.0.0.1:${port}/ws?mode=direct`
            : `ws://127.0.0.1:${port}`
          const full = endpointUrlWithToken({
            mode: 'direct',
            transport: 'local-websocket',
            url: baseUrl,
            token,
            protocolVersion: 1,
          })
          const parsed = new URL(full)
          expect(parsed.hostname).toBe('127.0.0.1')
          expect(parsed.port).toBe(String(port))
          expect(parsed.searchParams.get('token')).toBe(token)
        },
      ),
      PROPERTY_OPTIONS,
    )
  })

  it('isExternalHref 永远放行锚点与同源路径，且始终拦截跨源 https URL', () => {
    fc.assert(
      fc.property(
        fc.stringMatching(/^[a-z0-9_-]{1,24}$/),
        fc.stringMatching(/^[a-z]{3,12}$/),
        (slug, domain) => {
          expect(isExternalHref(`#${slug}`, BASE_HREF)).toBe(false)
          expect(isExternalHref(`/${slug}`, BASE_HREF)).toBe(false)
          expect(isExternalHref(`https://${domain}.example/${slug}`, BASE_HREF)).toBe(true)
        },
      ),
      PROPERTY_OPTIONS,
    )
  })

  it('syncInstanceStates 在任意状态序列下仅在 starting -> ready 精确触发一次通知且绝不泄漏已移除键', () => {
    const stateArb = fc.constantFrom('starting', 'ready', 'stopping', 'stopped', 'failed')
    const idArb = fc.constantFrom('primary', 'inst-2', 'inst-3')
    const tickArb = fc.array(
      fc.record({
        id: idArb,
        plugin_id: fc.constant('demo-plugin'),
        state: stateArb,
      }),
      { minLength: 0, maxLength: 4 },
    )

    fc.assert(
      fc.property(
        fc.array(tickArb, { minLength: 1, maxLength: 12 }),
        (ticks) => {
          const states = new Map<string, string>()
          for (let i = 0; i < ticks.length; i += 1) {
            // 按实例 id 去重模拟真实服务端快照
            const dedup = new Map<string, InstanceSummary>()
            for (const item of ticks[i]) dedup.set(item.id, item)
            const snapshot = Array.from(dedup.values())

            const prevCopy = new Map(states)
            const notify = i > 0
            const fired = syncInstanceStates(states, snapshot, notify)

            // 规则 1：首次播种 (notify=false) 绝对不弹通知
            if (!notify) {
              expect(fired).toEqual([])
            } else {
              // 规则 2：触发的每个实例必须精确满足 prev === 'starting' && next === 'ready'
              for (const inst of fired) {
                expect(prevCopy.get(`${inst.plugin_id}:${inst.id}`)).toBe('starting')
                expect(inst.state).toBe('ready')
              }
              // 规则 3：反过来，凡满足 starting -> ready 的实例必定被精准捕获
              for (const inst of snapshot) {
                const wasStarting = prevCopy.get(`${inst.plugin_id}:${inst.id}`) === 'starting'
                const isReady = inst.state === 'ready'
                const inFired = fired.some((x) => x.id === inst.id)
                expect(inFired).toBe(wasStarting && isReady)
              }
            }

            // 规则 4：状态表键集合与最新快照严格一致（绝不泄漏已退卡实例键）
            expect(states.size).toBe(snapshot.length)
            for (const inst of snapshot) {
              expect(states.get(`${inst.plugin_id}:${inst.id}`)).toBe(inst.state)
              expect(formatInstanceStateLabel(inst.state).length).toBeGreaterThan(0)
            }
          }
        },
      ),
      PROPERTY_OPTIONS,
    )
  })
})
