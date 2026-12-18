// 枚举 / 错误码的中文映射。纯函数，可单测；未知值一律走兜底，不把技术码暴露给用户。
// 错误码来源：docs/api.md「错误响应」表。

const UNKNOWN_META = { label: '未知', tone: 'neutral' }

export const SERVICE_STATE_META = {
  active: { label: '运行中', tone: 'success' },
  inactive: { label: '已停止', tone: 'neutral' },
  failed: { label: '异常', tone: 'danger' },
  activating: { label: '启动中', tone: 'warning' },
  unknown: { label: '未知', tone: 'neutral' },
}

export const RUNNER_STATUS_META = {
  online: { label: '在线', tone: 'success' },
  busy: { label: '忙碌', tone: 'warning' },
  offline: { label: '离线', tone: 'neutral' },
  unknown: { label: '未知', tone: 'neutral' },
}

export const OPERATION_STATUS_META = {
  success: { label: '成功', tone: 'success' },
  partial: { label: '部分成功', tone: 'warning' },
  failed: { label: '失败', tone: 'danger' },
}

// virsh domstate 原文 → 中文；未识别的状态原样展示（不臆造）。
export const VM_STATE_LABELS = {
  running: '运行中',
  'shut off': '已关机',
  paused: '已暂停',
  pmsuspended: '已挂起',
  crashed: '已崩溃',
  'in shutdown': '关机中',
}

const STATUS_TABLES = {
  service: SERVICE_STATE_META,
  runner: RUNNER_STATUS_META,
  operation: OPERATION_STATUS_META,
}

function labelsOf(table) {
  return Object.fromEntries(Object.entries(table).map(([value, meta]) => [value, meta.label]))
}

export const SERVICE_STATE_LABELS = labelsOf(SERVICE_STATE_META)
export const RUNNER_STATUS_LABELS = labelsOf(RUNNER_STATUS_META)
export const OPERATION_STATUS_LABELS = labelsOf(OPERATION_STATUS_META)

export const ACTION_LABELS = {
  start: '启动',
  stop: '停止',
  restart: '重启',
  env_apply: '注入环境变量',
  docker_apply: 'Docker 配置',
}

export const ERROR_TEXTS = {
  invalid_argument: '提交的内容有误，请检查后重试',
  not_found: '节点不存在或已被删除',
  conflict: '同名节点已存在',
  internal: '服务内部错误，请查看服务日志',
  ssh_unreachable: '无法连接目标主机，请检查地址与网络',
  ssh_auth_failed: 'SSH 认证失败，请检查用户与密钥',
  timeout: '操作超时，请稍后重试',
  service_not_found: '未找到 Runner 服务，请确认服务名或安装目录',
  command_failed: '目标机命令执行失败，请查看运行日志',
  node_disabled: '节点已停用，未执行操作',
  hypervisor_not_configured: '未配置 KVM 宿主机，无法发现虚拟机',
  github_not_configured: '未配置 GitHub 令牌，无法获取在线状态',
  github_api_failed: '获取 GitHub Runner 状态失败，请检查令牌权限',
  no_targets: '请先选择节点',
  still_busy: 'Runner 仍在执行任务，环境变量已写入，将在下次重启后生效',
  docker_validate_failed: 'Docker 配置校验失败，未做任何修改',
  docker_unhealthy: 'Docker 重启失败，已恢复原配置',
  // 前端 API 层自有的网络错误码，不属于后端契约
  network: '无法连接后端服务，请确认服务已启动',
}

export const ERROR_FALLBACK = '操作未完成，请稍后重试'

export function statusMeta(kind, value) {
  const table = STATUS_TABLES[kind] || SERVICE_STATE_META
  return table[value] || UNKNOWN_META
}

export function serviceStateMeta(value) {
  return statusMeta('service', value)
}

export function runnerStatusMeta(value) {
  return statusMeta('runner', value)
}

export function operationStatusMeta(value) {
  return statusMeta('operation', value)
}

export function serviceStateLabel(value) {
  return serviceStateMeta(value).label
}

export function runnerStatusLabel(value) {
  return runnerStatusMeta(value).label
}

export function operationStatusLabel(value) {
  return operationStatusMeta(value).label
}

export function actionLabel(value) {
  return ACTION_LABELS[value] || '未知操作'
}

export function vmStateLabel(value) {
  return VM_STATE_LABELS[value] || value || '未知'
}

// 已知 code → 文案；未知 code → 空串（供 API 层决定是否回退后端可读文案）。
export function knownErrorText(code) {
  return ERROR_TEXTS[code] || ''
}

// 供 UI 展示：未知 code 一律用兜底文案。
export function errorText(code) {
  return ERROR_TEXTS[code] || ERROR_FALLBACK
}
