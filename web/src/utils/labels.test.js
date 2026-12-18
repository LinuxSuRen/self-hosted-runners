import { describe, expect, it } from 'vitest'
import {
  ACTION_LABELS,
  ERROR_FALLBACK,
  ERROR_TEXTS,
  OPERATION_STATUS_LABELS,
  RUNNER_STATUS_LABELS,
  SERVICE_STATE_LABELS,
  VM_STATE_LABELS,
  actionLabel,
  errorText,
  knownErrorText,
  operationStatusLabel,
  runnerStatusLabel,
  runnerStatusMeta,
  serviceStateLabel,
  serviceStateMeta,
  statusMeta,
  vmStateLabel,
} from './labels.js'

describe('错误码中文映射', () => {
  it('覆盖 docs/api.md 中的全部错误码，且不得透传原始 code', () => {
    const required = [
      'invalid_argument',
      'not_found',
      'conflict',
      'internal',
      'ssh_unreachable',
      'ssh_auth_failed',
      'timeout',
      'service_not_found',
      'command_failed',
      'node_disabled',
      'hypervisor_not_configured',
      'github_not_configured',
      'github_api_failed',
      'no_targets',
      'still_busy',
      'docker_validate_failed',
      'docker_unhealthy',
    ]
    for (const code of required) {
      expect(ERROR_TEXTS[code], `${code} 缺少映射`).toBeTruthy()
      expect(ERROR_TEXTS[code]).not.toBe(code)
      expect(errorText(code)).toBe(ERROR_TEXTS[code])
    }
    expect(ERROR_TEXTS.ssh_unreachable).toBe('无法连接目标主机，请检查地址与网络')
    expect(ERROR_TEXTS.hypervisor_not_configured).toBe('未配置 KVM 宿主机，无法发现虚拟机')
  })

  it('still_busy 映射为等待空闲超时的可读文案', () => {
    expect(ERROR_TEXTS.still_busy).toBe('Runner 仍在执行任务，环境变量已写入，将在下次重启后生效')
    expect(errorText('still_busy')).toBe('Runner 仍在执行任务，环境变量已写入，将在下次重启后生效')
    expect(knownErrorText('still_busy')).not.toBe('')
  })

  it('docker_validate_failed / docker_unhealthy 映射为可读文案', () => {
    expect(ERROR_TEXTS.docker_validate_failed).toBe('Docker 配置校验失败，未做任何修改')
    expect(ERROR_TEXTS.docker_unhealthy).toBe('Docker 重启失败，已恢复原配置')
    expect(errorText('docker_validate_failed')).toBe('Docker 配置校验失败，未做任何修改')
    expect(errorText('docker_unhealthy')).toBe('Docker 重启失败，已恢复原配置')
    expect(knownErrorText('docker_unhealthy')).not.toBe('')
  })

  it('未知 code 回退兜底文案，knownErrorText 返回空串供 API 层判断', () => {
    expect(errorText('weird_upstream_code')).toBe(ERROR_FALLBACK)
    expect(errorText('')).toBe(ERROR_FALLBACK)
    expect(knownErrorText('weird_upstream_code')).toBe('')
    expect(knownErrorText('ssh_auth_failed')).toBe('SSH 认证失败，请检查用户与密钥')
  })
})

describe('状态枚举中文映射', () => {
  it('service_state 覆盖 active/inactive/failed/activating/unknown', () => {
    expect(SERVICE_STATE_LABELS).toMatchObject({
      active: '运行中',
      inactive: '已停止',
      failed: '异常',
      activating: '启动中',
      unknown: '未知',
    })
    expect(serviceStateLabel('active')).toBe('运行中')
    expect(serviceStateMeta('failed')).toEqual({ label: '异常', tone: 'danger' })
    expect(serviceStateLabel('bogus')).toBe('未知')
  })

  it('runner_status 覆盖 online/busy/offline/unknown', () => {
    expect(RUNNER_STATUS_LABELS).toEqual({ online: '在线', busy: '忙碌', offline: '离线', unknown: '未知' })
    expect(runnerStatusLabel('busy')).toBe('忙碌')
    expect(runnerStatusMeta('online').tone).toBe('success')
    expect(runnerStatusMeta('mystery')).toEqual({ label: '未知', tone: 'neutral' })
  })

  it('操作与审计状态、动作、虚拟机状态映射', () => {
    expect(OPERATION_STATUS_LABELS).toEqual({ success: '成功', partial: '部分成功', failed: '失败' })
    expect(operationStatusLabel('partial')).toBe('部分成功')
    expect(actionLabel('restart')).toBe('重启')
    expect(actionLabel('env_apply')).toBe('注入环境变量')
    expect(actionLabel('docker_apply')).toBe('Docker 配置')
    expect(actionLabel('reboot')).toBe('未知操作')
    expect(ACTION_LABELS.stop).toBe('停止')
    expect(vmStateLabel('shut off')).toBe('已关机')
    expect(vmStateLabel('pmsuspended')).toBe(VM_STATE_LABELS.pmsuspended)
    expect(vmStateLabel('custom-state')).toBe('custom-state')
  })

  it('statusMeta 对未知 kind 使用服务状态表，未知值兜底 neutral', () => {
    expect(statusMeta('unknown-kind', 'active')).toEqual({ label: '运行中', tone: 'success' })
    expect(statusMeta('operation', 'nope')).toEqual({ label: '未知', tone: 'neutral' })
  })
})
