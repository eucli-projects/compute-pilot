import type { InstanceSummary } from '../types'

export function instanceKey(inst: Pick<InstanceSummary, 'plugin_id' | 'id'>): string {
  return `${inst.plugin_id}:${inst.id}`
}

export function formatInstanceStateLabel(state: string): string {
  switch (String(state || '').trim().toLowerCase()) {
    case 'starting':
      return '启动准备中'
    case 'ready':
      return '运行中'
    case 'stopping':
      return '停止中'
    case 'stopped':
      return '已停止'
    case 'failed':
    case 'error':
      return '启动失败'
    default:
      return state || '未知'
  }
}

/**
 * 同步已知实例状态表，并返回本次刚从 starting 进入 ready 的实例列表。
 * notify=false 仅用于首次快照播种，避免刚打开应用时误弹历史已运行实例的通知。
 */
export function syncInstanceStates(
  prevStates: Map<string, string>,
  instances: InstanceSummary[],
  notify: boolean,
): InstanceSummary[] {
  const newlyReady: InstanceSummary[] = []
  const nextKeys = new Set<string>()

  for (const inst of instances) {
    const key = instanceKey(inst)
    nextKeys.add(key)
    const prev = prevStates.get(key)
    if (notify && prev === 'starting' && inst.state === 'ready') {
      newlyReady.push(inst)
    }
    prevStates.set(key, inst.state)
  }

  for (const existingKey of Array.from(prevStates.keys())) {
    if (!nextKeys.has(existingKey)) {
      prevStates.delete(existingKey)
    }
  }

  return newlyReady
}

export function formatInstanceReadyNotice(inst: InstanceSummary): { title: string; body: string } {
  const label = inst.title?.trim() || inst.id
  const title = `实例已就绪：${label}`
  const body = inst.access_url
    ? `算力实例已完成启动准备，可前往 ${inst.access_url} 开始使用。`
    : '算力实例已完成启动准备，现在可以开始使用。'
  return { title, body }
}
