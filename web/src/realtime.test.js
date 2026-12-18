import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createStatusStream } from './realtime.js'

class FakeEventSource {
  static instances = []

  constructor(url) {
    this.url = url
    this.closed = false
    this.listeners = new Map()
    FakeEventSource.instances.push(this)
  }

  addEventListener(type, handler) {
    this.listeners.set(type, handler)
  }

  close() {
    this.closed = true
  }

  emit(type, data) {
    this.listeners.get(type)?.({ data })
  }
}

describe('SSE 实时状态流', () => {
  beforeEach(() => {
    FakeEventSource.instances = []
    vi.stubGlobal('EventSource', FakeEventSource)
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('连接 /api/v1/events，状态依次为 connecting → open → reconnecting', () => {
    const states = []
    createStatusStream({ onStateChange: (state) => states.push(state) })
    const source = FakeEventSource.instances[0]

    expect(source.url).toBe('/api/v1/events')
    expect(states).toEqual(['connecting'])

    source.onopen()
    expect(states).toEqual(['connecting', 'open'])

    source.onerror()
    expect(states).toEqual(['connecting', 'open', 'reconnecting'])
  })

  it('snapshot/node/summary 事件解析 JSON 后回调，非法数据静默忽略', () => {
    const received = { snapshot: [], node: [], summary: [] }
    createStatusStream({
      onSnapshot: (payload) => received.snapshot.push(payload),
      onNode: (payload) => received.node.push(payload),
      onSummary: (payload) => received.summary.push(payload),
    })
    const source = FakeEventSource.instances[0]

    source.emit('snapshot', JSON.stringify({ nodes: [{ id: 1 }], summary: { total: 1 } }))
    source.emit('node', JSON.stringify({ node: { id: 1, name: 'gh-runner-01' } }))
    source.emit('summary', JSON.stringify({ summary: { total: 2 } }))
    source.emit('node', 'not-json')
    source.emit('node', '')

    expect(received.snapshot).toEqual([{ nodes: [{ id: 1 }], summary: { total: 1 } }])
    expect(received.node).toEqual([{ node: { id: 1, name: 'gh-runner-01' } }])
    expect(received.summary).toEqual([{ summary: { total: 2 } }])
  })

  it('close() 显式关闭连接，之后事件与状态变化不再回调', () => {
    const states = []
    const nodes = []
    const stream = createStatusStream({
      onStateChange: (state) => states.push(state),
      onNode: (payload) => nodes.push(payload),
    })
    const source = FakeEventSource.instances[0]

    stream.close()
    expect(source.closed).toBe(true)
    expect(states).toEqual(['connecting', 'closed'])

    source.onopen()
    source.onerror()
    source.emit('node', JSON.stringify({ node: { id: 2 } }))

    expect(states).toEqual(['connecting', 'closed'])
    expect(nodes).toEqual([])
  })
})
