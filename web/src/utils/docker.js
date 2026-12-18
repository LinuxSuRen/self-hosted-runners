// Docker 配置相关的纯函数：代理校验、daemon.json 校验/格式化、结果文案映射。
// 契约见 docs/api.md §10：代理值 ^https?://\S+$、no_proxy ≤2048、daemon.json 合法 JSON 对象且 ≤64KB。

export const PROXY_FIELDS = ['http_proxy', 'https_proxy', 'no_proxy']
export const PROXY_URL_PATTERN = /^https?:\/\/\S+$/
export const MAX_NO_PROXY_LENGTH = 2048
export const MAX_DAEMON_JSON_BYTES = 64 * 1024

export const DAEMON_JSON_SAMPLE = `{
  "registry-mirrors": ["https://mirror.example.com"],
  "log-opts": { "max-size": "100m", "max-file": "3" }
}`

export const APPLIED_LAYER_LABELS = {
  daemon_proxy: 'Docker daemon 代理',
  cli_proxy: 'Docker CLI 代理',
  runner_proxy: 'Runner 任务环境代理',
  daemon_json: 'daemon.json',
}

export const RESTARTED_SERVICE_LABELS = {
  docker: 'Docker',
  runner: 'Runner',
}

export const RESTART_MODES = [
  { value: 'none', label: '只写入不重启' },
  { value: 'when_idle', label: '等待 Runner 空闲后重启' },
  { value: 'force', label: '强制立即重启' },
]

export function emptyProxy() {
  return { http_proxy: '', https_proxy: '', no_proxy: '' }
}

// 只取契约中的三个代理字段，缺失/异常值一律按空字符串处理。
export function pickProxy(source) {
  const layer = source || {}
  return {
    http_proxy: typeof layer.http_proxy === 'string' ? layer.http_proxy : '',
    https_proxy: typeof layer.https_proxy === 'string' ? layer.https_proxy : '',
    no_proxy: typeof layer.no_proxy === 'string' ? layer.no_proxy : '',
  }
}

export function isProxyEmpty(proxy) {
  const values = pickProxy(proxy)
  return PROXY_FIELDS.every((field) => !values[field].trim())
}

export function proxyEquals(left, right) {
  const a = pickProxy(left)
  const b = pickProxy(right)
  return PROXY_FIELDS.every((field) => a[field].trim() === b[field].trim())
}

export function isProxyLayerChanged(proxy, original) {
  return !proxyEquals(proxy, original)
}

// 提交前去掉首尾空白，避免用户误输入空格导致后端校验失败。
export function trimProxy(proxy) {
  const values = pickProxy(proxy)
  return {
    http_proxy: values.http_proxy.trim(),
    https_proxy: values.https_proxy.trim(),
    no_proxy: values.no_proxy.trim(),
  }
}

// 校验一层代理；返回错误文案，'' 表示通过。clear=true 表示清除该层，无需填写。
export function validateProxyLayer(proxy, { clear = false } = {}) {
  if (clear) return ''
  const values = pickProxy(proxy)
  if (isProxyEmpty(values)) return '请至少填写一个代理值，或勾选「清除该层代理」'

  for (const [field, label] of [
    ['http_proxy', 'HTTP_PROXY'],
    ['https_proxy', 'HTTPS_PROXY'],
  ]) {
    // CR/LF 先于 trim 检查，防止换行被静默吞掉
    if (/[\r\n]/.test(values[field])) return `${label} 不能包含换行`
    const value = values[field].trim()
    if (!value) continue
    if (!PROXY_URL_PATTERN.test(value)) return `${label} 需以 http:// 或 https:// 开头且不能包含空格`
  }

  if (/[\r\n]/.test(values.no_proxy)) return 'NO_PROXY 不能包含换行'
  const noProxy = values.no_proxy.trim()
  if (noProxy.length > MAX_NO_PROXY_LENGTH) return `NO_PROXY 不能超过 ${MAX_NO_PROXY_LENGTH} 个字符`
  return ''
}

export function byteLength(text) {
  return new TextEncoder().encode(typeof text === 'string' ? text : '').length
}

// 空字符串表示删除文件；否则必须是合法 JSON 对象且 ≤64KB。
export function validateDaemonJson(text) {
  const raw = typeof text === 'string' ? text : ''
  if (!raw.trim()) return ''
  if (byteLength(raw) > MAX_DAEMON_JSON_BYTES) return 'daemon.json 不能超过 64KB'
  let parsed
  try {
    parsed = JSON.parse(raw)
  } catch (err) {
    return `JSON 格式错误：${err.message}`
  }
  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return 'daemon.json 必须是 JSON 对象'
  return ''
}

// 返回 { ok, text } 或 { ok:false, error }；空内容原样返回空串（表示删除）。
export function formatDaemonJson(text) {
  const error = validateDaemonJson(text)
  if (error) return { ok: false, error }
  const raw = typeof text === 'string' ? text : ''
  if (!raw.trim()) return { ok: true, text: '' }
  return { ok: true, text: `${JSON.stringify(JSON.parse(raw), null, 2)}\n` }
}

export function restartModeLabel(value) {
  const found = RESTART_MODES.find((mode) => mode.value === value)
  return found ? found.label : '等待 Runner 空闲后重启'
}

// 结果面板：只列出真正生效/发生的项。
export function appliedLayers(result) {
  const applied = (result && result.applied) || {}
  return Object.keys(APPLIED_LAYER_LABELS)
    .filter((key) => Boolean(applied[key]))
    .map((key) => APPLIED_LAYER_LABELS[key])
}

export function restartedServices(result) {
  const restarted = (result && result.restarted) || {}
  return Object.keys(RESTARTED_SERVICE_LABELS)
    .filter((key) => Boolean(restarted[key]))
    .map((key) => RESTARTED_SERVICE_LABELS[key])
}

// 组装 POST /nodes/docker 请求体：只提交真正启用的层；返回 { request } 或 { error }。
export function buildDockerRequest({
  nodeIds,
  layers,
  daemonJsonEnabled = false,
  daemonJsonText = '',
  restartMode = 'when_idle',
  waitTimeoutSeconds = 1800,
}) {
  const request = { nodeIds, restartMode, waitTimeoutSeconds }
  let selected = 0

  for (const layer of layers || []) {
    if (!layer.enabled) continue
    selected += 1
    if (layer.clear) {
      request[layer.apiField] = emptyProxy()
      continue
    }
    const error = validateProxyLayer(layer.proxy)
    if (error) return { error: `${layer.title}：${error}` }
    request[layer.apiField] = trimProxy(layer.proxy)
  }

  if (daemonJsonEnabled) {
    const error = validateDaemonJson(daemonJsonText)
    if (error) return { error: `daemon.json：${error}` }
    selected += 1
    request.daemonJson = daemonJsonText.trim() ? daemonJsonText : ''
  }

  if (selected === 0) return { error: '请至少启用一层配置，或启用 daemon.json 编辑' }
  return { request }
}

export const DOCKER_DEFAULT_PATHS = {
  daemon: '/etc/systemd/system/docker.service.d/http-proxy.conf',
  cli: '~/.docker/config.json',
  runner: '/etc/systemd/system/actions.runner.*.service.d/proxy.conf',
}

// 三层代理的初始表单状态；读取到真实路径后由对话框覆盖 path。
export function createDockerLayers() {
  return [
    {
      key: 'daemon',
      apiField: 'daemonProxy',
      responseField: 'daemon_proxy',
      title: 'Docker daemon 代理',
      description: '写入 systemd drop-in，重启 Docker 后生效；重启会短暂中断已有容器。',
      path: DOCKER_DEFAULT_PATHS.daemon,
      proxy: emptyProxy(),
      original: emptyProxy(),
      enabled: false,
      clear: false,
    },
    {
      key: 'cli',
      apiField: 'cliProxy',
      responseField: 'cli_proxy',
      title: 'Docker CLI 代理',
      description: '只合并 ~/.docker/config.json 的 proxies.default，保留 auths 等字段，写后无需重启。',
      path: DOCKER_DEFAULT_PATHS.cli,
      proxy: emptyProxy(),
      original: emptyProxy(),
      enabled: false,
      clear: false,
    },
    {
      key: 'runner',
      apiField: 'runnerProxy',
      responseField: 'runner_proxy',
      title: 'Runner 任务环境代理',
      description: '写入 Runner systemd drop-in，重启 Runner 服务后对新任务生效。',
      path: DOCKER_DEFAULT_PATHS.runner,
      proxy: emptyProxy(),
      original: emptyProxy(),
      enabled: false,
      clear: false,
    },
  ]
}
