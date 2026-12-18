<template>
  <div class="runner-table panel">
    <div class="runner-table__scroll">
      <div class="runner-table__inner">
        <el-table
          ref="tableRef"
          v-loading="loading"
          :data="nodes"
          row-key="id"
          :header-cell-style="{ background: 'var(--color-bg-sunken)' }"
          @selection-change="handleSelectionChange"
        >
          <el-table-column type="selection" width="46" />
          <el-table-column label="节点" min-width="184">
            <template #default="{ row }">
              <div class="node-cell">
                <span class="node-cell__name">
                  {{ row.name }}
                  <el-tag v-if="row.enabled === false" size="small" type="info" effect="plain">已停用</el-tag>
                </span>
                <span class="node-cell__address mono">{{ addressText(row) }}</span>
              </div>
            </template>
          </el-table-column>
          <el-table-column label="服务状态" width="122">
            <template #default="{ row }">
              <div class="status-cell">
                <StatusBadge kind="service" :value="row.status?.service_state" />
                <el-tooltip v-if="row.status?.error_code" :content="errorText(row.status.error_code)" placement="top">
                  <el-icon class="status-cell__warn"><WarningFilled /></el-icon>
                </el-tooltip>
              </div>
            </template>
          </el-table-column>
          <el-table-column label="Runner" width="108">
            <template #default="{ row }">
              <StatusBadge kind="runner" :value="row.status?.runner_status" />
            </template>
          </el-table-column>
          <el-table-column v-if="showTags" label="标签" min-width="168">
            <template #default="{ row }">
              <div class="label-chips">
                <span v-for="label in visibleLabels(row.labels)" :key="label" class="label-chip">{{ label }}</span>
                <span v-if="hiddenLabelCount(row.labels) > 0" class="label-chip label-chip--more">
                  +{{ hiddenLabelCount(row.labels) }}
                </span>
              </div>
            </template>
          </el-table-column>
          <el-table-column v-if="showVersion" label="版本" width="100">
            <template #default="{ row }">
              <span class="mono node-version">{{ row.status?.runner_version || '—' }}</span>
            </template>
          </el-table-column>
          <el-table-column v-if="showChecked" label="最近检查" width="116">
            <template #default="{ row }">
              <el-tooltip :content="formatDateTime(row.status?.checked_at)" placement="top">
                <span class="node-checked">{{ formatRelative(row.status?.checked_at) }}</span>
              </el-tooltip>
            </template>
          </el-table-column>
          <el-table-column label="操作" width="252">
            <template #default="{ row }">
              <div class="row-actions">
                <el-button link size="small" type="primary" @click="$emit('refresh', row)">刷新</el-button>
                <el-button link size="small" @click="$emit('logs', row)">日志</el-button>
                <el-button link size="small" @click="$emit('env', row)">环境变量</el-button>
                <el-button link size="small" @click="$emit('edit', row)">编辑</el-button>
                <el-button link size="small" type="danger" @click="$emit('remove', row)">删除</el-button>
              </div>
            </template>
          </el-table-column>

          <template #empty>
            <slot name="empty">
              <span class="muted">暂无 Runner 节点</span>
            </slot>
          </template>
        </el-table>
      </div>
    </div>
  </div>
</template>

<script setup>
import { computed, nextTick, ref, watch } from 'vue'
import { WarningFilled } from '@element-plus/icons-vue'
import StatusBadge from './StatusBadge.vue'
import { errorText } from '../utils/labels.js'
import { formatDateTime, formatLabels, formatRelative } from '../utils/format.js'
import { useViewport } from '../composables/useViewport.js'

const MAX_VISIBLE_LABELS = 3

const props = defineProps({
  nodes: { type: Array, default: () => [] },
  loading: { type: Boolean, default: false },
  selectedIds: { type: Array, default: () => [] },
})

const emit = defineEmits(['selection-change', 'refresh', 'logs', 'env', 'edit', 'remove'])

const tableRef = ref(null)
// 数据刷新后恢复勾选时会再次触发 selection-change，用标记抑制回声。
let restoring = false

const { width } = useViewport()
const showTags = computed(() => width.value >= 1024)
const showVersion = computed(() => width.value >= 1200)
const showChecked = computed(() => width.value >= 900)

function addressText(row) {
  const port = Number(row.ssh_port)
  if (!row.address) return '未填写地址'
  return port && port !== 22 ? `${row.address}:${port}` : String(row.address)
}

function visibleLabels(labels) {
  return formatLabels(labels).slice(0, MAX_VISIBLE_LABELS)
}

function hiddenLabelCount(labels) {
  return Math.max(0, formatLabels(labels).length - MAX_VISIBLE_LABELS)
}

function handleSelectionChange(rows) {
  if (restoring) return
  emit('selection-change', rows)
}

function selectAll() {
  tableRef.value?.clearSelection()
  for (const node of props.nodes) tableRef.value?.toggleRowSelection(node, true)
}

function clearSelection() {
  tableRef.value?.clearSelection()
}

// 列表数据被替换后，按 id 恢复用户已有的勾选状态。
watch(
  () => props.nodes,
  async () => {
    // 数据被替换时 Element Plus 会先清空选中并抛出 selection-change；
    // 必须在 nextTick 之前进入 restoring，否则这次空选中会覆盖父级的 selectedIds，
    // 导致刷新/批量操作后无法按 id 恢复勾选。
    restoring = true
    await nextTick()
    const table = tableRef.value
    if (!table) {
      restoring = false
      return
    }
    const selected = new Set(props.selectedIds)
    table.clearSelection()
    for (const node of props.nodes) {
      if (selected.has(node.id)) table.toggleRowSelection(node, true)
    }
    await nextTick()
    restoring = false
  },
)

defineExpose({ selectAll, clearSelection })
</script>

<style scoped>
.runner-table {
  overflow: hidden;
}

/* 窄屏时在表格容器内横向滚动，不让整页横滚 */
.runner-table__scroll {
  overflow-x: auto;
}

.runner-table__inner {
  min-width: 860px;
}

.node-cell {
  display: flex;
  flex-direction: column;
  gap: 1px;
  min-width: 0;
}

.node-cell__name {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  font-weight: 600;
  overflow-wrap: anywhere;
}

.node-cell__address {
  font-size: var(--font-size-sm);
  color: var(--color-text-dim);
  overflow-wrap: anywhere;
}

.status-cell {
  display: flex;
  align-items: center;
  gap: var(--space-1);
}

.status-cell__warn {
  color: var(--color-warning);
  font-size: 14px;
  cursor: help;
}

.label-chips {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-1);
}

.label-chip {
  padding: 0 7px;
  border-radius: var(--radius-sm);
  border: 1px solid var(--color-border-subtle);
  background: var(--color-bg-elevated);
  font-size: var(--font-size-sm);
  line-height: 19px;
  color: var(--color-text-secondary);
}

.label-chip--more {
  color: var(--color-text-dim);
}

.node-version {
  font-size: var(--font-size-sm);
  color: var(--color-text-secondary);
}

.node-checked {
  font-size: var(--font-size-sm);
  color: var(--color-text-secondary);
  cursor: help;
}

.row-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-2);
}

.row-actions :deep(.el-button) {
  margin-left: 0;
  padding: 0;
  font-size: var(--font-size-sm);
}
</style>
