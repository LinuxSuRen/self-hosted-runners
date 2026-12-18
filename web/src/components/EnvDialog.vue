<template>
  <el-dialog
    :model-value="visible"
    title="注入环境变量"
    :width="dialogWidth"
    :close-on-click-modal="false"
    append-to-body
    @update:model-value="(value) => $emit('update:visible', value)"
  >
    <div class="env-dialog">
      <div class="env-dialog__targets">
        <span class="env-dialog__label">目标节点</span>
        <div class="env-dialog__nodes">
          <span v-for="node in nodes" :key="node.id" class="env-dialog__node mono">{{ node.name }}</span>
        </div>
      </div>

      <section class="env-dialog__section">
        <h4 class="env-dialog__heading">已有变量 <span class="muted">（明文）</span></h4>
        <p v-if="keysLoading" class="muted env-dialog__hint">
          正在读取 <span class="mono">{{ firstNodeName }}</span> 的环境变量…
        </p>
        <ErrorBanner
          v-else-if="keysError"
          title="读取已有变量失败"
          :message="keysError"
          :loading="keysLoading"
          @retry="loadExisting"
        />
        <p v-else-if="existing.length === 0" class="muted env-dialog__hint">
          该节点还没有 .env 文件，或文件为空。
        </p>
        <EnvKeysList v-else :items="existing" @toggle="toggleKey" />
        <p v-if="removedKeys.length > 0" class="muted env-dialog__hint">
          将删除 {{ removedKeys.length }} 个已有变量：<span class="mono">{{ removedKeys.join('、') }}</span>
        </p>
      </section>

      <section class="env-dialog__section">
        <EnvRowsEditor :rows="rows" @add="addRow" @remove="removeRow" />
        <p class="muted env-dialog__hint">
          变量名需匹配 ^[A-Za-z_][A-Za-z0-9_]*$，单个值不超过 4096 字符且不能包含换行，一次最多 64 个键。
        </p>
      </section>

      <section class="env-dialog__section">
        <div class="env-dialog__checks">
          <el-checkbox v-model="restart">应用后重启 Runner</el-checkbox>
          <el-checkbox v-model="force" :disabled="!restart">强制立即重启（会中断正在运行的任务）</el-checkbox>
        </div>
        <p class="muted env-dialog__hint">{{ restartHint }}</p>
      </section>

      <ErrorBanner v-if="formError" title="无法提交" :message="formError" :retryable="false" />

      <p v-if="submitting" class="muted env-dialog__hint">
        正在写入并重启：忙碌的节点会等待空闲后重启，最长等待 30 分钟，请勿关闭窗口。
      </p>
    </div>

    <template #footer>
      <el-button @click="$emit('update:visible', false)">取消</el-button>
      <el-button type="primary" :loading="submitting" @click="submit">应用并写入</el-button>
    </template>
  </el-dialog>
</template>

<script setup>
import { computed, ref, watch } from 'vue'
import * as api from '../api.js'
import { confirmDanger } from '../utils/dialog.js'
import { useViewport } from '../composables/useViewport.js'
import EnvKeysList from './EnvKeysList.vue'
import EnvRowsEditor from './EnvRowsEditor.vue'
import ErrorBanner from './ErrorBanner.vue'

const KEY_PATTERN = /^[A-Za-z_][A-Za-z0-9_]*$/
const MAX_KEYS = 64
const MAX_VALUE_LENGTH = 4096
const WAIT_TIMEOUT_SECONDS = 1800

const props = defineProps({
  visible: { type: Boolean, default: false },
  nodes: { type: Array, default: () => [] },
})

const emit = defineEmits(['update:visible', 'applied'])

const { width } = useViewport()
const dialogWidth = computed(() => (width.value < 640 ? '94%' : '640px'))
const firstNodeName = computed(() => props.nodes[0]?.name || '')
const removedKeys = computed(() => existing.value.filter((item) => item.removed).map((item) => item.key))

const existing = ref([])
const rows = ref([])
const restart = ref(true)
const force = ref(false)
const keysLoading = ref(false)
const keysError = ref('')
const submitting = ref(false)
const formError = ref('')

let rowSeed = 0
let keysRequest = 0

const restartHint = computed(() => {
  if (!restart.value) return '只写入 .env 文件，不重启 Runner，变量将在下次启动时生效。'
  if (force.value) return '立即重启所选 Runner，正在运行的 CI 任务会被中断。'
  return '默认等待 Runner 空闲后再重启，最长等待 30 分钟；超时未空闲的节点不会重启，环境变量仍已写入。'
})

// 取消「应用后重启」时，强制重启失去意义，一并复位。
watch(restart, (value) => {
  if (!value) force.value = false
})

function newRow() {
  rowSeed += 1
  return { uid: rowSeed, key: '', value: '' }
}

function addRow() {
  rows.value.push(newRow())
}

function removeRow(index) {
  if (rows.value.length === 1) return
  rows.value.splice(index, 1)
}

function toggleKey(item) {
  item.removed = !item.removed
}

async function loadExisting() {
  const first = props.nodes[0]
  if (!first) return
  const current = ++keysRequest
  keysLoading.value = true
  keysError.value = ''
  try {
    const payload = await api.listNodeEnv(first.id)
    if (current !== keysRequest) return
    existing.value = (Array.isArray(payload?.keys) ? payload.keys : []).map((item) => ({
      key: item.key,
      value: typeof item.value === 'string' ? item.value : '',
      has_value: Boolean(item.has_value),
      removed: false,
    }))
  } catch (err) {
    if (current !== keysRequest) return
    existing.value = []
    keysError.value = err.message
  } finally {
    if (current === keysRequest) keysLoading.value = false
  }
}

function reset() {
  keysRequest += 1
  existing.value = []
  rows.value = [newRow()]
  restart.value = true
  force.value = false
  keysLoading.value = false
  keysError.value = ''
  submitting.value = false
  formError.value = ''
}

watch(
  () => props.visible,
  (visible) => {
    if (!visible) return
    reset()
    loadExisting()
  },
)

// 校验并组装 set/unset；返回错误文案或 { set, unset }。
function buildRequest() {
  const setEntries = new Map()
  for (const row of rows.value) {
    const key = row.key.trim()
    if (!key) {
      if (row.value.trim()) return '变量名不能为空'
      continue
    }
    if (!KEY_PATTERN.test(key)) return `变量名「${key}」不合法，只能包含字母、数字与下划线，且不能以数字开头`
    if (setEntries.has(key)) return `变量名「${key}」重复`
    if (row.value.length > MAX_VALUE_LENGTH) return `变量「${key}」的值超过 ${MAX_VALUE_LENGTH} 字符`
    if (/[\r\n]/.test(row.value)) return `变量「${key}」的值不能包含换行`
    setEntries.set(key, row.value)
  }

  const unset = removedKeys.value
  const overlap = unset.find((key) => setEntries.has(key))
  if (overlap) return `变量「${overlap}」不能同时写入和删除`
  if (setEntries.size === 0 && unset.length === 0) return '请至少新增、修改或删除一个变量'
  if (setEntries.size > MAX_KEYS) return `一次最多写入 ${MAX_KEYS} 个变量`
  return { set: Object.fromEntries(setEntries), unset }
}

async function submit() {
  formError.value = ''
  const request = buildRequest()
  if (typeof request === 'string') {
    formError.value = request
    return
  }

  const forceRestart = restart.value && force.value
  if (forceRestart) {
    const confirmed = await confirmDanger({
      title: '强制立即重启 Runner',
      message: `将对选中的 ${props.nodes.length} 个节点立即重启，正在运行的 CI 任务会被中断。确定继续吗？`,
      confirmText: '强制重启',
    })
    if (!confirmed) return
  }

  submitting.value = true
  try {
    const payload = await api.applyNodeEnv({
      nodeIds: props.nodes.map((node) => node.id),
      set: request.set,
      unset: request.unset,
      restart: restart.value,
      force: forceRestart,
      waitTimeoutSeconds: WAIT_TIMEOUT_SECONDS,
    })
    emit('applied', Array.isArray(payload?.results) ? payload.results : [])
    emit('update:visible', false)
  } catch (err) {
    formError.value = err.message
  } finally {
    submitting.value = false
  }
}
</script>

<style scoped>
.env-dialog {
  display: flex;
  flex-direction: column;
  gap: var(--space-4);
}

.env-dialog__targets {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: var(--space-2);
}

.env-dialog__label {
  font-size: var(--font-size-sm);
  color: var(--color-text-dim);
}

.env-dialog__nodes {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-1);
}

.env-dialog__node {
  padding: 0 8px;
  border-radius: var(--radius-sm);
  background: var(--color-accent-soft);
  color: var(--color-accent-strong);
  font-size: var(--font-size-sm);
  line-height: 22px;
}

.env-dialog__section {
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
  padding-top: var(--space-3);
  border-top: 1px solid var(--color-border-subtle);
}

.env-dialog__heading {
  font-size: var(--font-size-base);
  font-weight: 600;
}

.env-dialog__checks {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--space-2) var(--space-4);
}

.env-dialog__hint {
  font-size: var(--font-size-sm);
  overflow-wrap: anywhere;
}
</style>
