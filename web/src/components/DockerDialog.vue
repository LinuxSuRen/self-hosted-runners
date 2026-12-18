<template>
  <el-dialog
    :model-value="visible"
    title="Docker 配置"
    :width="dialogWidth"
    :close-on-click-modal="false"
    append-to-body
    @update:model-value="(value) => $emit('update:visible', value)"
  >
    <div class="docker-dialog">
      <div class="docker-dialog__targets">
        <span class="docker-dialog__label">目标节点</span>
        <div class="docker-dialog__nodes">
          <span v-for="node in nodes" :key="node.id" class="docker-dialog__node mono">{{ node.name }}</span>
        </div>
      </div>

      <p v-if="infoLoading" class="muted docker-dialog__hint">
        正在读取 <span class="mono">{{ firstNodeName }}</span> 的 Docker 信息…
      </p>
      <ErrorBanner
        v-else-if="infoError"
        title="读取 Docker 信息失败"
        :message="infoError"
        :loading="infoLoading"
        @retry="load"
      />

      <DockerConfigForm
        v-if="info"
        :info="info"
        :form="form"
        :results="results"
        :submitting="submitting"
        :form-error="formError"
        @format="handleFormatDaemonJson"
      />
    </div>

    <template #footer>
      <el-button @click="$emit('update:visible', false)">{{ results.length > 0 ? '关闭' : '取消' }}</el-button>
      <el-button
        type="primary"
        :loading="submitting"
        :disabled="infoLoading || Boolean(infoError) || !info"
        @click="submit"
      >
        应用并写入
      </el-button>
    </template>
  </el-dialog>
</template>

<script setup>
import { computed, reactive, ref, watch } from 'vue'
import * as api from '../api.js'
import { confirmDanger } from '../utils/dialog.js'
import { useViewport } from '../composables/useViewport.js'
import {
  buildDockerRequest,
  createDockerLayers,
  DOCKER_DEFAULT_PATHS,
  emptyProxy,
  formatDaemonJson,
  isProxyLayerChanged,
  pickProxy,
} from '../utils/docker.js'
import DockerConfigForm from './DockerConfigForm.vue'
import ErrorBanner from './ErrorBanner.vue'

const WAIT_TIMEOUT_SECONDS = 1800

const props = defineProps({
  visible: { type: Boolean, default: false },
  nodes: { type: Array, default: () => [] },
})

const emit = defineEmits(['update:visible', 'applied'])

const { width } = useViewport()
const dialogWidth = computed(() => (width.value < 720 ? '94%' : '780px'))
const firstNodeName = computed(() => props.nodes[0]?.name || '')

const form = reactive({
  layers: createDockerLayers(),
  daemonJsonEnabled: false,
  daemonJsonText: '',
  hasDaemonJson: false,
  restartMode: 'when_idle',
})
const info = ref(null)
const infoLoading = ref(false)
const infoError = ref('')
const submitting = ref(false)
const formError = ref('')
const results = ref([])

const runningContainers = computed(() => {
  const value = Number(info.value?.running_containers)
  return Number.isFinite(value) ? value : 0
})

let requestSeq = 0

// 用户改动代理值后自动启用该层；取消勾选不会被后续渲染覆盖。
watch(
  () => form.layers.map((layer) => layer.proxy),
  () => {
    for (const layer of form.layers) {
      if (isProxyLayerChanged(layer.proxy, layer.original)) layer.enabled = true
    }
  },
  { deep: true },
)

function reset() {
  requestSeq += 1
  info.value = null
  infoError.value = ''
  formError.value = ''
  results.value = []
  form.daemonJsonEnabled = false
  form.daemonJsonText = ''
  form.hasDaemonJson = false
  form.restartMode = 'when_idle'
  for (const layer of form.layers) {
    layer.proxy = emptyProxy()
    layer.original = emptyProxy()
    layer.enabled = false
    layer.clear = false
    layer.path = DOCKER_DEFAULT_PATHS[layer.key]
  }
}

async function load() {
  const first = props.nodes[0]
  if (!first) return
  const current = ++requestSeq
  infoLoading.value = true
  infoError.value = ''
  formError.value = ''
  results.value = []
  try {
    const payload = await api.getNodeDocker(first.id)
    if (current !== requestSeq) return
    info.value = payload?.docker || null
    for (const layer of form.layers) {
      const loaded = pickProxy(payload?.[layer.responseField])
      layer.original = loaded
      layer.proxy = { ...loaded }
      layer.path = payload?.[layer.responseField]?.path || DOCKER_DEFAULT_PATHS[layer.key]
      layer.enabled = false
      layer.clear = false
    }
    form.daemonJsonText = typeof payload?.daemon_json === 'string' ? payload.daemon_json : ''
    form.hasDaemonJson = Boolean(payload?.has_daemon_json)
    form.daemonJsonEnabled = false
  } catch (err) {
    if (current !== requestSeq) return
    info.value = null
    infoError.value = err.message
  } finally {
    if (current === requestSeq) infoLoading.value = false
  }
}

watch(
  () => props.visible,
  (visible) => {
    if (!visible) return
    reset()
    load()
  },
)

function handleFormatDaemonJson() {
  const result = formatDaemonJson(form.daemonJsonText)
  if (!result.ok) {
    formError.value = `daemon.json：${result.error}`
    return
  }
  form.daemonJsonText = result.text
  formError.value = ''
}

async function submit() {
  formError.value = ''
  const built = buildDockerRequest({
    nodeIds: props.nodes.map((node) => node.id),
    layers: form.layers,
    daemonJsonEnabled: form.daemonJsonEnabled,
    daemonJsonText: form.daemonJsonText,
    restartMode: form.restartMode,
    waitTimeoutSeconds: WAIT_TIMEOUT_SECONDS,
  })
  if (built.error) {
    formError.value = built.error
    return
  }

  if (form.restartMode === 'force') {
    const containerHint =
      runningContainers.value > 0
        ? `首个选中节点当前有 ${runningContainers.value} 个运行中的容器，会一并中断。`
        : ''
    const confirmed = await confirmDanger({
      title: '强制重启 Docker / Runner',
      message: `将对 ${props.nodes.length} 个节点立即重启 Docker 与 Runner，正在运行的 CI 任务会被中断。${containerHint}确定继续吗？`,
      confirmText: '强制重启',
    })
    if (!confirmed) return
  }

  submitting.value = true
  try {
    const payload = await api.applyDocker(built.request)
    results.value = Array.isArray(payload?.results) ? payload.results : []
    if (results.value.some((item) => item.ok)) emit('applied')
  } catch (err) {
    formError.value = err.message
  } finally {
    submitting.value = false
  }
}
</script>

<style scoped>
.docker-dialog {
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
}

.docker-dialog__targets {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: var(--space-2);
}

.docker-dialog__label {
  font-size: var(--font-size-sm);
  color: var(--color-text-dim);
}

.docker-dialog__nodes {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-1);
}

.docker-dialog__node {
  padding: 0 8px;
  border-radius: var(--radius-sm);
  background: var(--color-accent-soft);
  color: var(--color-accent-strong);
  font-size: var(--font-size-sm);
  line-height: 22px;
}

.docker-dialog__hint {
  font-size: var(--font-size-sm);
  overflow-wrap: anywhere;
}
</style>
