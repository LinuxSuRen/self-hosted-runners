import { beforeEach, describe, expect, it } from 'vitest'
import { applyNode, applySnapshot, applySummary, deck, setLiveState } from './store.js'

describe('SSE 增量应用到 store', () => {
  beforeEach(() => {
    deck.nodes = []
    deck.summary = null
    deck.nodesError = ''
    deck.liveState = 'closed'
    deck.liveUpdatedAt = ''
  })

  it('applySnapshot 全量覆盖、按 id 升序并记录更新时间', () => {
    applySnapshot({
      nodes: [
        { id: 2, name: 'gh-runner-02' },
        { id: 1, name: 'gh-runner-01' },
      ],
      summary: { total: 2 },
    })

    expect(deck.nodes.map((node) => node.id)).toEqual([1, 2])
    expect(deck.summary).toEqual({ total: 2 })
    expect(deck.liveUpdatedAt).not.toBe('')
  })

  it('applyNode 按 id upsert：已存在则合并，缺失则插入并保持排序', () => {
    applySnapshot({
      nodes: [
        { id: 1, name: 'gh-runner-01', status: { service_state: 'active' } },
        { id: 3, name: 'gh-runner-03' },
      ],
    })

    applyNode({ id: 3, name: 'gh-runner-03-renamed' })
    expect(deck.nodes.map((node) => node.name)).toEqual(['gh-runner-01', 'gh-runner-03-renamed'])

    applyNode({ id: 2, name: 'gh-runner-02' })
    expect(deck.nodes.map((node) => node.id)).toEqual([1, 2, 3])

    // 增量载荷只带 status 时，保留原有 name 等字段
    applyNode({ id: 1, status: { service_state: 'failed' } })
    expect(deck.nodes[0].name).toBe('gh-runner-01')
    expect(deck.nodes[0].status.service_state).toBe('failed')
  })

  it('applyNode 忽略无效载荷，applySummary 覆盖概览且忽略空值', () => {
    applySnapshot({ nodes: [{ id: 1 }] })

    applyNode(null)
    applyNode({})
    expect(deck.nodes).toHaveLength(1)

    applySummary({ total: 9 })
    expect(deck.summary).toEqual({ total: 9 })

    applySummary(null)
    expect(deck.summary).toEqual({ total: 9 })
  })

  it('setLiveState 更新连接状态', () => {
    setLiveState('open')
    expect(deck.liveState).toBe('open')
    setLiveState('reconnecting')
    expect(deck.liveState).toBe('reconnecting')
  })
})
