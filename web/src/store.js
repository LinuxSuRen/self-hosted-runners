// 管理台共享数据：配置、概览、节点列表与加载状态。
// 无状态库：模块级 reactive 单例 + 具名 action，组件直接读取 deck。
import { reactive } from 'vue'
import * as api from './api.js'

export const deck = reactive({
  config: null,
  configError: '',
  summary: null,
  nodes: [],
  nodesLoading: false,
  nodesError: '',
  loadedAt: '',
  liveState: 'closed', // connecting | open | reconnecting | closed
  liveUpdatedAt: '',
})

// 请求序号：只采纳最后一次节点列表请求的结果，避免慢响应覆盖新数据。
let nodesRequest = 0

const sortById = (nodes) => [...nodes].sort((left, right) => Number(left.id) - Number(right.id))

function touchLive() {
  deck.liveUpdatedAt = new Date().toISOString()
}

export function setLiveState(state) {
  deck.liveState = state
}

// SSE snapshot：连接建立时的全量节点与概览，用于首屏对齐。
export function applySnapshot({ nodes, summary } = {}) {
  if (Array.isArray(nodes)) deck.nodes = sortById(nodes)
  if (summary && typeof summary === 'object') deck.summary = summary
  deck.nodesError = ''
  touchLive()
}

// SSE node：按 id upsert，保持按 id 升序；新数组赋值以触发列表与勾选恢复逻辑。
export function applyNode(node) {
  if (!node || node.id === undefined || node.id === null) return
  const exists = deck.nodes.some((item) => item.id === node.id)
  const next = exists
    ? deck.nodes.map((item) => (item.id === node.id ? { ...item, ...node } : item))
    : [...deck.nodes, node]
  deck.nodes = sortById(next)
  deck.nodesError = ''
  touchLive()
}

export function applySummary(summary) {
  if (!summary || typeof summary !== 'object') return
  deck.summary = summary
  touchLive()
}

export async function loadConfig() {
  try {
    deck.config = await api.getConfig()
    deck.configError = ''
  } catch (err) {
    deck.config = null
    deck.configError = err.message
  }
}

export async function loadSummary() {
  try {
    deck.summary = await api.getSummary()
  } catch {
    // 概览失败不阻断列表；保持占位符，不做假数据兜底。
    deck.summary = null
  }
}

export async function loadNodes() {
  const current = ++nodesRequest
  deck.nodesLoading = true
  try {
    const page = await api.getNodes({ page: 1, pageSize: 200 })
    if (current !== nodesRequest) return
    deck.nodes = Array.isArray(page?.data) ? page.data : []
    deck.nodesError = ''
  } catch (err) {
    if (current !== nodesRequest) return
    deck.nodesError = err.message
  } finally {
    if (current === nodesRequest) deck.nodesLoading = false
  }
}

export async function loadDashboard() {
  await Promise.all([loadNodes(), loadSummary(), loadConfig()])
  deck.loadedAt = new Date().toISOString()
}
