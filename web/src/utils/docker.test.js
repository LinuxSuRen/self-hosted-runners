import { describe, expect, it } from 'vitest'
import {
  appliedLayers,
  buildDockerRequest,
  createDockerLayers,
  DOCKER_DEFAULT_PATHS,
  emptyProxy,
  formatDaemonJson,
  isProxyEmpty,
  isProxyLayerChanged,
  pickProxy,
  proxyEquals,
  restartModeLabel,
  restartedServices,
  trimProxy,
  validateDaemonJson,
  validateProxyLayer,
} from './docker.js'

const validProxy = {
  http_proxy: 'http://192.168.110.40:7890',
  https_proxy: 'http://192.168.110.40:7890',
  no_proxy: 'localhost,127.0.0.1,::1,192.168.0.0/16',
}

describe('代理层校验', () => {
  it('pickProxy 只取三个代理字段，异常值按空串处理', () => {
    expect(pickProxy({ http_proxy: 'http://a:1', https_proxy: 42, no_proxy: null })).toEqual({
      http_proxy: 'http://a:1',
      https_proxy: '',
      no_proxy: '',
    })
    expect(pickProxy(undefined)).toEqual(emptyProxy())
  })

  it('isProxyEmpty / proxyEquals / isProxyLayerChanged 按 trim 后比较', () => {
    expect(isProxyEmpty(emptyProxy())).toBe(true)
    expect(isProxyEmpty(validProxy)).toBe(false)
    expect(proxyEquals(validProxy, { ...validProxy, no_proxy: ` ${validProxy.no_proxy} ` })).toBe(true)
    expect(isProxyLayerChanged(validProxy, emptyProxy())).toBe(true)
    expect(isProxyLayerChanged(validProxy, { ...validProxy })).toBe(false)
  })

  it('validateProxyLayer 校验 URL 协议、空白、换行与 no_proxy 长度', () => {
    expect(validateProxyLayer(validProxy)).toBe('')
    expect(validateProxyLayer(emptyProxy())).toContain('请至少填写一个代理值')
    expect(validateProxyLayer({ ...validProxy, http_proxy: 'ftp://proxy:7890' })).toContain('http:// 或 https://')
    expect(validateProxyLayer({ ...validProxy, https_proxy: 'http://proxy:7890 extra' })).toContain('不能包含空格')
    expect(validateProxyLayer({ ...validProxy, http_proxy: 'http://proxy:7890\n' })).toContain('不能包含换行')
    expect(validateProxyLayer({ ...validProxy, no_proxy: 'a'.repeat(2049) })).toContain('2048')
    expect(validateProxyLayer(emptyProxy(), { clear: true })).toBe('')
  })
})

describe('daemon.json 校验与格式化', () => {
  it('空内容表示删除，非空必须是 JSON 对象', () => {
    expect(validateDaemonJson('')).toBe('')
    expect(validateDaemonJson('   ')).toBe('')
    expect(validateDaemonJson('{"registry-mirrors": ["https://mirror.example.com"]}')).toBe('')
    expect(validateDaemonJson('[1,2,3]')).toBe('daemon.json 必须是 JSON 对象')
    expect(validateDaemonJson('"text"')).toBe('daemon.json 必须是 JSON 对象')
    expect(validateDaemonJson('{bad json}')).toContain('JSON 格式错误')
    expect(validateDaemonJson(JSON.stringify({ data: 'x'.repeat(64 * 1024) }))).toContain('64KB')
  })

  it('formatDaemonJson 输出两空格缩进，空内容与非法内容分别处理', () => {
    const formatted = formatDaemonJson('{"log-opts":{"max-size":"100m"},"registry-mirrors":["https://m.example.com"]}')
    expect(formatted.ok).toBe(true)
    expect(formatted.text).toContain('  "log-opts"')
    expect(formatted.text.endsWith('\n')).toBe(true)
    expect(JSON.parse(formatted.text)).toEqual({
      'log-opts': { 'max-size': '100m' },
      'registry-mirrors': ['https://m.example.com'],
    })
    expect(formatDaemonJson('')).toEqual({ ok: true, text: '' })
    expect(formatDaemonJson('{oops}').ok).toBe(false)
  })
})

describe('结果与重启策略文案', () => {
  it('appliedLayers / restartedServices 只映射生效项', () => {
    const result = {
      applied: { daemon_proxy: true, cli_proxy: false, runner_proxy: true, daemon_json: false },
      restarted: { docker: true, runner: false },
    }
    expect(appliedLayers(result)).toEqual(['Docker daemon 代理', 'Runner 任务环境代理'])
    expect(restartedServices(result)).toEqual(['Docker'])
    expect(appliedLayers(null)).toEqual([])
    expect(restartedServices({})).toEqual([])
  })

  it('restartModeLabel 覆盖三种策略，未知值回退默认策略', () => {
    expect(restartModeLabel('none')).toBe('只写入不重启')
    expect(restartModeLabel('when_idle')).toBe('等待 Runner 空闲后重启')
    expect(restartModeLabel('force')).toBe('强制立即重启')
    expect(restartModeLabel('bogus')).toBe('等待 Runner 空闲后重启')
  })
})

describe('提交请求组装', () => {
  const layer = (overrides = {}) => ({
    key: 'daemon',
    apiField: 'daemonProxy',
    title: 'Docker daemon 代理',
    enabled: true,
    clear: false,
    proxy: validProxy,
    original: emptyProxy(),
    ...overrides,
  })

  it('trimProxy 去掉首尾空白，缺字段补空串', () => {
    expect(
      trimProxy({ http_proxy: ' http://a:1 ', https_proxy: '  http://b:2', no_proxy: ' localhost ' }),
    ).toEqual({ http_proxy: 'http://a:1', https_proxy: 'http://b:2', no_proxy: 'localhost' })
    expect(trimProxy(null)).toEqual(emptyProxy())
  })

  it('buildDockerRequest 只提交启用的层，并带上重启策略与等待上限', () => {
    const untouched = layer({ key: 'cli', apiField: 'cliProxy', title: 'Docker CLI 代理', enabled: false })
    const { request } = buildDockerRequest({
      nodeIds: [1, 2],
      layers: [layer(), untouched],
      restartMode: 'force',
    })
    expect(request).toEqual({
      nodeIds: [1, 2],
      restartMode: 'force',
      waitTimeoutSeconds: 1800,
      daemonProxy: validProxy,
    })
  })

  it('清除层发送空代理；daemon.json 留空表示删除', () => {
    const { request } = buildDockerRequest({
      nodeIds: [1],
      layers: [layer({ clear: true })],
      daemonJsonEnabled: true,
      daemonJsonText: '   ',
    })
    expect(request.daemonProxy).toEqual(emptyProxy())
    expect(request.daemonJson).toBe('')
  })

  it('未启用任何配置、非法代理或非法 JSON 返回可读错误', () => {
    expect(buildDockerRequest({ nodeIds: [1], layers: [layer({ enabled: false })] }).error).toContain('至少启用一层')
    expect(
      buildDockerRequest({ nodeIds: [1], layers: [layer({ proxy: { ...validProxy, http_proxy: 'ftp://x' } })] }).error,
    ).toContain('Docker daemon 代理')
    expect(
      buildDockerRequest({ nodeIds: [1], layers: [], daemonJsonEnabled: true, daemonJsonText: '[]' }).error,
    ).toContain('daemon.json')
    expect(buildDockerRequest({ nodeIds: [1], layers: [layer()] }).request.daemonProxy.no_proxy).toContain('localhost')
  })
})

describe('三层代理表单默认值', () => {
  it('createDockerLayers 返回 daemon/cli/runner 三层，默认全部未启用', () => {
    const layers = createDockerLayers()
    expect(layers.map((layer) => layer.key)).toEqual(['daemon', 'cli', 'runner'])
    expect(layers.map((layer) => layer.apiField)).toEqual(['daemonProxy', 'cliProxy', 'runnerProxy'])
    expect(layers.map((layer) => layer.responseField)).toEqual(['daemon_proxy', 'cli_proxy', 'runner_proxy'])
    expect(layers.map((layer) => layer.path)).toEqual([
      DOCKER_DEFAULT_PATHS.daemon,
      DOCKER_DEFAULT_PATHS.cli,
      DOCKER_DEFAULT_PATHS.runner,
    ])
    for (const layer of layers) {
      expect(layer.enabled).toBe(false)
      expect(layer.clear).toBe(false)
      expect(layer.proxy).toEqual(emptyProxy())
      expect(layer.original).toEqual(emptyProxy())
    }
  })
})
