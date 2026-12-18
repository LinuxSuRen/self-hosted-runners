// Runner Deck API 层：前端唯一的 HTTP 出口，组件不直接调用 fetch。
// 契约见 docs/api.md：Base URL /api/v1，错误 envelope {error, code}，分页 {data,total,page,page_size}。
import { ERROR_FALLBACK, knownErrorText } from './utils/labels.js'

const API_BASE = '/api/v1'
// 普通读写 15s 超时；远端 SSH 批量动作（启停/重启/写 env/探测）按契约可能耗时更久，单独放宽。
const REQUEST_TIMEOUT_MS = 15000
const REMOTE_TIMEOUT_MS = 60000
// 环境变量写入默认「等待空闲后重启」，最长等待 30 分钟，请求超时放宽到 31 分钟。
const ENV_APPLY_TIMEOUT_MS = 31 * 60 * 1000
// Docker 配置同样可能需要等 Runner 空闲后再重启，超时与 env 一致。
const DOCKER_APPLY_TIMEOUT_MS = 31 * 60 * 1000
const NETWORK_MESSAGE = '无法连接后端服务，请确认服务已启动'
const TIMEOUT_MESSAGE = '操作超时，请稍后重试'

// 后端未返回 code 时，按 HTTP 状态映射到稳定 code，避免把状态码直接抛给用户。
const HTTP_STATUS_CODES = {
  400: 'invalid_argument',
  404: 'not_found',
  409: 'conflict',
  500: 'internal',
}

export class ApiError extends Error {
  constructor(message, code = '', status = 0) {
    super(message)
    this.name = 'ApiError'
    this.code = code
    this.status = status
  }
}

function buildQuery(params) {
  const search = new URLSearchParams()
  for (const [key, value] of Object.entries(params)) {
    if (value === undefined || value === null || value === '') continue
    search.set(key, String(value))
  }
  const query = search.toString()
  return query ? `?${query}` : ''
}

async function request(path, { method = 'GET', body, timeout = REQUEST_TIMEOUT_MS } = {}) {
  const controller = new AbortController()
  let timedOut = false
  const timer = setTimeout(() => {
    timedOut = true
    controller.abort()
  }, timeout)

  let response
  try {
    response = await fetch(`${API_BASE}${path}`, {
      method,
      headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
      signal: controller.signal,
    })
  } catch {
    throw new ApiError(timedOut ? TIMEOUT_MESSAGE : NETWORK_MESSAGE, timedOut ? 'timeout' : 'network')
  } finally {
    clearTimeout(timer)
  }

  if (response.status === 204) return null

  const raw = await response.text()
  let payload = null
  if (raw) {
    try {
      payload = JSON.parse(raw)
    } catch {
      payload = null
    }
  }

  if (!response.ok) {
    // 5xx 且无 JSON 响应体：多为反向代理/开发服务器连不上后端，按网络错误给出可执行提示。
    if (!payload && response.status >= 500) {
      throw new ApiError(NETWORK_MESSAGE, 'network', response.status)
    }
    const code = (payload && payload.code) || HTTP_STATUS_CODES[response.status] || ''
    const serverMessage = payload && typeof payload.error === 'string' ? payload.error.trim() : ''
    // 已知 code 一律用前端映射文案；未知 code 才回退后端可读文案；绝不透传技术原文。
    const message = knownErrorText(code) || serverMessage || ERROR_FALLBACK
    throw new ApiError(message, code, response.status)
  }
  return payload
}

export function getConfig() {
  return request('/config')
}

export function getVersion() {
  return request('/version')
}

export function getSummary() {
  return request('/summary')
}

export function getNodes({ page = 1, pageSize = 20 } = {}) {
  return request(`/nodes${buildQuery({ page, page_size: pageSize })}`)
}

export function createNode(node) {
  return request('/nodes', { method: 'POST', body: node })
}

export function updateNode(id, node) {
  return request(`/nodes/${encodeURIComponent(id)}`, { method: 'PUT', body: node })
}

export function deleteNode(id) {
  return request(`/nodes/${encodeURIComponent(id)}`, { method: 'DELETE' })
}

export function refreshNode(id) {
  return request(`/nodes/${encodeURIComponent(id)}/refresh`, { method: 'POST', timeout: REMOTE_TIMEOUT_MS })
}

// nodeIds 为空数组表示刷新全部启用节点（契约：node_ids 为空或省略即全量）。
export function refreshNodes(nodeIds = []) {
  return request('/nodes/refresh', { method: 'POST', body: { node_ids: nodeIds }, timeout: REMOTE_TIMEOUT_MS })
}

export function batchAction(nodeIds, action) {
  return request('/nodes/actions', {
    method: 'POST',
    body: { node_ids: nodeIds, action },
    timeout: REMOTE_TIMEOUT_MS,
  })
}

export function listNodeEnv(id) {
  return request(`/nodes/${encodeURIComponent(id)}/env`)
}

// force=false 时后端等待 Runner 空闲后再重启；wait_timeout_seconds 仅在该场景生效。
export function applyNodeEnv({ nodeIds, set, unset, restart, force = false, waitTimeoutSeconds = 1800 }) {
  return request('/nodes/env', {
    method: 'POST',
    body: {
      node_ids: nodeIds,
      set,
      unset,
      restart,
      force,
      wait_timeout_seconds: waitTimeoutSeconds,
    },
    timeout: ENV_APPLY_TIMEOUT_MS,
  })
}

export function getNodeLogs(id, lines = 200) {
  return request(`/nodes/${encodeURIComponent(id)}/logs${buildQuery({ lines })}`, { timeout: REMOTE_TIMEOUT_MS })
}

export function getNodeDocker(id) {
  return request(`/nodes/${encodeURIComponent(id)}/docker`, { timeout: REMOTE_TIMEOUT_MS })
}

// 省略某层 / daemonJson 表示不修改；daemonJson 传空串表示删除 daemon.json。
export function applyDocker({
  nodeIds,
  daemonProxy,
  cliProxy,
  runnerProxy,
  daemonJson,
  restartMode = 'when_idle',
  waitTimeoutSeconds = 1800,
}) {
  const body = {
    node_ids: nodeIds,
    restart_mode: restartMode,
    wait_timeout_seconds: waitTimeoutSeconds,
  }
  if (daemonProxy !== undefined) body.daemon_proxy = daemonProxy
  if (cliProxy !== undefined) body.cli_proxy = cliProxy
  if (runnerProxy !== undefined) body.runner_proxy = runnerProxy
  if (daemonJson !== undefined) body.daemon_json = daemonJson
  return request('/nodes/docker', { method: 'POST', body, timeout: DOCKER_APPLY_TIMEOUT_MS })
}

export function getOperations({ page = 1, pageSize = 20 } = {}) {
  return request(`/operations${buildQuery({ page, page_size: pageSize })}`)
}

export function discover() {
  return request('/discover', { method: 'POST', timeout: REMOTE_TIMEOUT_MS })
}
