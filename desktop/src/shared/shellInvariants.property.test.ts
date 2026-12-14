// 壳级纯函数不变量属性测试：使用 fast-check 与固定种子验证，支持 PROPERTY_SEED 覆盖复现。
import fc from 'fast-check'
import { describe, expect, it } from 'vitest'
import { clamp, snapValue } from '../components/TracklessSlider'
import { endpointUrlWithToken } from '../directClient'
import { isExternalHref } from '../externalLinkGuard'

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
})
