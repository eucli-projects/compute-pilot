import { describe, expect, it } from 'vitest'
import { clamp, decimalPlaces, snapValue } from '../components/TracklessSlider'
import { deriveHttpUrl, endpointUrlWithToken, type BackendEndpoint } from '../directClient'
import { isExternalHref } from '../externalLinkGuard'
import { buildPluginFrameSrc } from '../PluginHostPage'

const BASE_HREF = 'http://tauri.localhost/index.html'

describe('isExternalHref', () => {
  it('拦截外部 http/https 与 mailto/tel 链接', () => {
    expect(isExternalHref('https://example.com/docs', BASE_HREF)).toBe(true)
    expect(isExternalHref('http://127.0.0.1:8080/page', BASE_HREF)).toBe(true)
    expect(isExternalHref('mailto:dev@example.com', BASE_HREF)).toBe(true)
    expect(isExternalHref('tel:+8613800138000', BASE_HREF)).toBe(true)
  })

  it('放行锚点、同源地址与非外链协议', () => {
    expect(isExternalHref('', BASE_HREF)).toBe(false)
    expect(isExternalHref('#section-1', BASE_HREF)).toBe(false)
    expect(isExternalHref('/settings', BASE_HREF)).toBe(false)
    expect(isExternalHref('http://tauri.localhost/about', BASE_HREF)).toBe(false)
    expect(isExternalHref('javascript:void(0)', BASE_HREF)).toBe(false)
  })
})

describe('endpointUrlWithToken 与 deriveHttpUrl', () => {
  const valid: BackendEndpoint = {
    mode: 'direct',
    transport: 'local-websocket',
    url: 'ws://127.0.0.1:41234/ws',
    token: 'tok+1/2=3',
    protocolVersion: 1,
  }

  it('正确拼接并编码 token 参数', () => {
    const built = new URL(endpointUrlWithToken(valid))
    expect(built.protocol).toBe('ws:')
    expect(built.hostname).toBe('127.0.0.1')
    expect(built.searchParams.get('token')).toBe('tok+1/2=3')
  })

  it('正确从 WebSocket 地址推导 HTTP 基址', () => {
    expect(deriveHttpUrl('ws://127.0.0.1:8189/ws')).toBe('http://127.0.0.1:8189')
    expect(deriveHttpUrl('ws://127.0.0.1:41234/ws?foo=1')).toBe('http://127.0.0.1:41234')
  })

  it('拒绝非法协议、非环回地址或缺失令牌', () => {
    expect(() => endpointUrlWithToken({ ...valid, url: 'ws://0.0.0.0:41234' })).toThrow(/127\.0\.0\.1/)
    expect(() => endpointUrlWithToken({ ...valid, token: '' })).toThrow(/token/)
    expect(() => endpointUrlWithToken({ ...valid, protocolVersion: 2 })).toThrow(/protocolVersion/)
  })
})

describe('buildPluginFrameSrc', () => {
  it('按插件自托管 ui_url 拼接本机认证上下文与重载标记', () => {
    const src = buildPluginFrameSrc(
      {
        id: 'comfyui-colab',
        name: 'ComfyUI × Colab',
        type: 'comfyui-colab',
        has_ui: true,
        ui_url: '/plugins/comfyui-colab/ui/',
      },
      {
        url: 'ws://127.0.0.1:8189/ws',
        httpUrl: 'http://127.0.0.1:8189',
        token: 'secret+tok',
        serverVersion: '0.4.0',
      },
      2,
    )
    const parsed = new URL(src)
    expect(parsed.origin).toBe('http://127.0.0.1:8189')
    expect(parsed.pathname).toBe('/plugins/comfyui-colab/ui/')
    expect(parsed.searchParams.get('token')).toBe('secret+tok')
    expect(parsed.searchParams.get('pluginId')).toBe('comfyui-colab')
    expect(parsed.searchParams.get('host')).toBe('desktop')
    expect(parsed.searchParams.get('v')).toBe('2')
  })
})

describe('TracklessSlider 数值原语', () => {
  it('clamp 与 decimalPlaces 处理边界值', () => {
    expect(clamp(150, 0, 100)).toBe(100)
    expect(clamp(-5, 0, 100)).toBe(0)
    expect(decimalPlaces(1)).toBe(0)
    expect(decimalPlaces(0.25)).toBe(2)
  })

  it('snapValue 按步进对齐并夹紧到范围', () => {
    expect(snapValue(63.6, 0, 100, 1)).toBe(64)
    expect(snapValue(0.37, 0, 1, 0.25)).toBe(0.25)
    expect(snapValue(0.38, 0, 1, 0.25)).toBe(0.5)
    expect(snapValue(999, 0, 100, 5)).toBe(100)
  })
})
