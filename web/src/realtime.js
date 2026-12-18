// SSE 实时状态流：替代定时轮询 /nodes 与 /summary。
// 契约见 docs/api.md §9：事件 snapshot / node / summary；断线后由浏览器按服务端 retry 自动重连。
const EVENTS_URL = '/api/v1/events'

export function createStatusStream({ onSnapshot, onNode, onSummary, onStateChange } = {}) {
  const source = new EventSource(EVENTS_URL)
  let closed = false

  function emitState(state) {
    if (closed) return
    if (typeof onStateChange === 'function') onStateChange(state)
  }

  // 心跳/半包等非 JSON data 静默忽略，不打断连接。
  const handle = (callback) => (event) => {
    if (closed) return
    if (typeof callback !== 'function' || !event.data) return
    let payload
    try {
      payload = JSON.parse(event.data)
    } catch {
      return
    }
    callback(payload)
  }

  source.addEventListener('snapshot', handle(onSnapshot))
  source.addEventListener('node', handle(onNode))
  source.addEventListener('summary', handle(onSummary))
  source.onopen = () => emitState('open')
  source.onerror = () => emitState('reconnecting')
  emitState('connecting')

  return {
    close() {
      if (closed) return
      closed = true
      source.close()
      if (typeof onStateChange === 'function') onStateChange('closed')
    },
  }
}
