<template>
  <el-drawer
    :model-value="visible"
    :size="drawerSize"
    :title="`运行日志 · ${node?.name || ''}`"
    append-to-body
    @update:model-value="(value) => $emit('update:visible', value)"
  >
    <div class="logs">
      <div class="logs__toolbar">
        <span class="muted logs__hint">
          最近 <span class="mono">{{ LINE_COUNT }}</span> 行（journalctl）
        </span>
        <div class="logs__actions">
          <el-button size="small" :icon="Refresh" :loading="loading" @click="load">刷新</el-button>
          <el-button size="small" :icon="CopyDocument" :disabled="lines.length === 0" @click="copy">复制</el-button>
        </div>
      </div>

      <ErrorBanner v-if="error" title="读取日志失败" :message="error" :loading="loading" @retry="load" />

      <div v-loading="loading" class="logs__body">
        <pre v-if="lines.length > 0" class="logs__output mono">{{ linesText }}</pre>
        <EmptyState
          v-else-if="!loading && !error"
          title="没有日志内容"
          detail="服务可能尚未启动，或 journald 中没有该服务的记录。"
        />
      </div>
    </div>
  </el-drawer>
</template>

<script setup>
import { computed, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { CopyDocument, Refresh } from '@element-plus/icons-vue'
import * as api from '../api.js'
import { useViewport } from '../composables/useViewport.js'
import EmptyState from './EmptyState.vue'
import ErrorBanner from './ErrorBanner.vue'

const LINE_COUNT = 200

const props = defineProps({
  visible: { type: Boolean, default: false },
  node: { type: Object, default: null },
})

defineEmits(['update:visible'])

const { width } = useViewport()
const drawerSize = computed(() => (width.value < 768 ? '100%' : '62%'))

const lines = ref([])
const loading = ref(false)
const error = ref('')
let requestSeq = 0

const linesText = computed(() => lines.value.join('\n'))

async function load() {
  const node = props.node
  if (!node) return
  const current = ++requestSeq
  loading.value = true
  error.value = ''
  try {
    const payload = await api.getNodeLogs(node.id, LINE_COUNT)
    if (current !== requestSeq) return
    lines.value = (Array.isArray(payload?.lines) ? payload.lines : []).filter((line) => typeof line === 'string')
  } catch (err) {
    if (current !== requestSeq) return
    lines.value = []
    error.value = err.message
  } finally {
    if (current === requestSeq) loading.value = false
  }
}

async function copy() {
  try {
    await navigator.clipboard.writeText(linesText.value)
    ElMessage.success('日志已复制')
  } catch {
    ElMessage.error('复制失败，请手动选择日志文本')
  }
}

watch(
  () => props.visible,
  (visible) => {
    if (!visible) return
    lines.value = []
    error.value = ''
    load()
  },
)
</script>

<style scoped>
.logs {
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
  height: 100%;
}

.logs__toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--space-2);
}

.logs__hint {
  font-size: var(--font-size-sm);
}

.logs__actions {
  display: flex;
  gap: var(--space-2);
  margin-left: auto;
}

.logs__actions :deep(.el-button + .el-button) {
  margin-left: 0;
}

.logs__body {
  flex: 1;
  min-height: 240px;
  border: 1px solid var(--color-border-subtle);
  border-radius: var(--radius-sm);
  background: var(--color-bg-elevated);
  overflow: auto;
}

.logs__output {
  margin: 0;
  padding: var(--space-3);
  font-size: var(--font-size-sm);
  line-height: 1.6;
  white-space: pre;
  color: var(--color-text-secondary);
}
</style>
