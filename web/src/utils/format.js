// 时间 / 数字 / 标签的纯展示函数，便于单测。

const pad2 = (value) => String(value).padStart(2, '0')

function toDate(value) {
  if (!value) return null
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? null : date
}

// RFC3339 → 本地时间 YYYY-MM-DD HH:mm:ss；空或非法返回占位符。
export function formatDateTime(value) {
  const date = toDate(value)
  if (!date) return '—'
  return (
    `${date.getFullYear()}-${pad2(date.getMonth() + 1)}-${pad2(date.getDate())}` +
    ` ${pad2(date.getHours())}:${pad2(date.getMinutes())}:${pad2(date.getSeconds())}`
  )
}

// 相对时间：刚刚 / N 分钟前 / N 小时前 / N 天前；从未探测返回「未探测」。
export function formatRelative(value, now = Date.now()) {
  const date = toDate(value)
  if (!date) return '未探测'
  const seconds = Math.max(0, Math.floor((now - date.getTime()) / 1000))
  if (seconds < 45) return '刚刚'
  const minutes = Math.floor(seconds / 60)
  if (minutes < 60) return `${minutes} 分钟前`
  const hours = Math.floor(minutes / 60)
  if (hours < 24) return `${hours} 小时前`
  return `${Math.floor(hours / 24)} 天前`
}

// 标签兜底：后端异常数据不抛错，返回空数组。
export function formatLabels(labels) {
  return Array.isArray(labels) ? labels.filter((label) => typeof label === 'string' && label) : []
}

export function formatNumber(value) {
  return Number.isFinite(value) ? String(value) : '—'
}
