import { describe, expect, it } from 'vitest'
import type { InstanceSummary } from '../types'
import {
  formatInstanceReadyNotice,
  formatInstanceStateLabel,
  syncInstanceStates,
} from './instanceNotify'

function makeInstance(overrides: Partial<InstanceSummary> = {}): InstanceSummary {
  return {
    id: 'primary',
    plugin_id: 'demo-plugin',
    title: '演示算力节点',
    state: 'starting',
    access_url: 'http://127.0.0.1:18188',
    ...overrides,
  }
}

describe('instanceNotify', () => {
  it('首次快照播种不触发系统通知', () => {
    const states = new Map<string, string>()
    const ready = syncInstanceStates(states, [makeInstance({ state: 'ready' })], false)
    expect(ready).toEqual([])
    expect(states.get('demo-plugin:primary')).toBe('ready')
  })

  it('仅在 starting -> ready 跃迁时触发一次，不重复刷屏', () => {
    const states = new Map<string, string>()
    expect(syncInstanceStates(states, [makeInstance({ state: 'starting' })], true)).toEqual([])

    const firstReady = syncInstanceStates(states, [makeInstance({ state: 'ready' })], true)
    expect(firstReady).toHaveLength(1)
    expect(firstReady[0].id).toBe('primary')

    // 后续保持 ready 的心跳更新不再重复通知
    expect(syncInstanceStates(states, [makeInstance({ state: 'ready' })], true)).toEqual([])

    // 停机移除后重新开机，可再次触发通知
    expect(syncInstanceStates(states, [], true)).toEqual([])
    expect(syncInstanceStates(states, [makeInstance({ state: 'starting' })], true)).toEqual([])
    expect(syncInstanceStates(states, [makeInstance({ state: 'ready' })], true)).toHaveLength(1)
  })

  it('生成清晰的中文状态标签与就绪通知文案', () => {
    expect(formatInstanceStateLabel('starting')).toBe('启动准备中')
    expect(formatInstanceStateLabel('ready')).toBe('运行中')
    expect(formatInstanceStateLabel('stopping')).toBe('停止中')
    expect(formatInstanceStateLabel('stopped')).toBe('已停止')

    const notice = formatInstanceReadyNotice(makeInstance({ state: 'ready' }))
    expect(notice.title).toBe('实例已就绪：演示算力节点')
    expect(notice.body).toContain('http://127.0.0.1:18188')
  })
})
