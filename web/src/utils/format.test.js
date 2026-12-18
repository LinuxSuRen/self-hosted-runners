import { describe, expect, it } from 'vitest'
import { formatDateTime, formatLabels, formatNumber, formatRelative } from './format.js'

describe('时间格式化', () => {
  it('formatDateTime 输出本地时间 YYYY-MM-DD HH:mm:ss，空值用占位符', () => {
    const local = new Date(2026, 0, 2, 3, 4, 5)
    expect(formatDateTime(local.toISOString())).toBe('2026-01-02 03:04:05')
    expect(formatDateTime(null)).toBe('—')
    expect(formatDateTime('')).toBe('—')
    expect(formatDateTime('not-a-date')).toBe('—')
  })

  it('formatRelative 按时间差给出中文相对时间', () => {
    const now = new Date(2026, 11, 18, 12, 0, 0).getTime()
    const ago = (ms) => new Date(now - ms).toISOString()
    expect(formatRelative(ago(10 * 1000), now)).toBe('刚刚')
    expect(formatRelative(ago(3 * 60 * 1000), now)).toBe('3 分钟前')
    expect(formatRelative(ago(2 * 60 * 60 * 1000), now)).toBe('2 小时前')
    expect(formatRelative(ago(3 * 24 * 60 * 60 * 1000), now)).toBe('3 天前')
    expect(formatRelative(null, now)).toBe('未探测')
    expect(formatRelative('invalid', now)).toBe('未探测')
  })
})

describe('标签与数值兜底', () => {
  it('formatLabels 只保留非空字符串标签，异常输入返回空数组', () => {
    expect(formatLabels(['self-hosted', '', 'linux', null, 3])).toEqual(['self-hosted', 'linux'])
    expect(formatLabels(undefined)).toEqual([])
    expect(formatLabels('self-hosted')).toEqual([])
  })

  it('formatNumber 对非数字使用占位符', () => {
    expect(formatNumber(0)).toBe('0')
    expect(formatNumber(12)).toBe('12')
    expect(formatNumber(Number.NaN)).toBe('—')
    expect(formatNumber(undefined)).toBe('—')
  })
})
