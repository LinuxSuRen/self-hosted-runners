<template>
  <el-dialog
    :model-value="visible"
    title="发现虚拟机"
    :width="dialogWidth"
    :close-on-click-modal="false"
    append-to-body
    @update:model-value="(value) => $emit('update:visible', value)"
  >
    <div class="discover">
      <div class="discover__head">
        <p class="muted discover__hint">
          通过 KVM 宿主机执行 virsh，筛选前缀 <span class="mono">{{ vmNamePrefix }}</span> 的虚拟机。发现结果不会自动入库，勾选后逐个导入。
        </p>
        <el-button size="small" :icon="Refresh" :loading="loading" @click="load">重新扫描</el-button>
      </div>

      <ErrorBanner
        v-if="error"
        title="扫描失败"
        :message="error"
        :loading="loading"
        @retry="load"
      />

      <div v-loading="loading" class="discover__body">
        <el-table v-if="candidates.length > 0" :data="candidates" row-key="name" size="small" @selection-change="handleSelectionChange">
          <el-table-column type="selection" width="44" :selectable="selectable" />
          <el-table-column label="名称" min-width="140">
            <template #default="{ row }"><span class="mono">{{ row.name }}</span></template>
          </el-table-column>
          <el-table-column label="地址" min-width="150">
            <template #default="{ row }">
              <span v-if="row.address" class="mono">{{ row.address }}</span>
              <el-tag v-else size="small" type="warning" effect="plain">地址未解析，需手工补全</el-tag>
            </template>
          </el-table-column>
          <el-table-column label="虚拟机状态" width="110">
            <template #default="{ row }">{{ vmStateLabel(row.vm_state) }}</template>
          </el-table-column>
          <el-table-column label="纳管状态" width="100">
            <template #default="{ row }">
              <el-tag v-if="row.already_managed" size="small" type="info" effect="plain">已纳管</el-tag>
              <span v-else class="muted">未纳管</span>
            </template>
          </el-table-column>
        </el-table>
        <EmptyState v-else-if="!loading && !error" title="没有发现可导入的虚拟机" :detail="emptyDetail" />
      </div>

      <section v-if="importResults.length > 0" class="discover__results">
        <h4 class="discover__heading">导入结果</h4>
        <ul class="discover__list">
          <li v-for="item in importResults" :key="item.name" :class="{ 'is-failed': !item.ok }">
            <span class="mono discover__result-name">{{ item.name }}</span>
            <span>{{ item.ok ? '已导入' : item.error }}</span>
          </li>
        </ul>
      </section>
    </div>

    <template #footer>
      <el-button @click="$emit('update:visible', false)">关闭</el-button>
      <el-button type="primary" :loading="importing" :disabled="selected.length === 0" @click="importSelected">
        导入所选（{{ selected.length }}）
      </el-button>
    </template>
  </el-dialog>
</template>

<script setup>
import { computed, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { Refresh } from '@element-plus/icons-vue'
import * as api from '../api.js'
import { errorText, vmStateLabel } from '../utils/labels.js'
import { useViewport } from '../composables/useViewport.js'
import EmptyState from './EmptyState.vue'
import ErrorBanner from './ErrorBanner.vue'

const props = defineProps({
  visible: { type: Boolean, default: false },
  config: { type: Object, default: null },
})

const emit = defineEmits(['update:visible', 'imported'])

const { width } = useViewport()
const dialogWidth = computed(() => (width.value < 720 ? '94%' : '760px'))
const vmNamePrefix = computed(() => props.config?.vm_name_prefix || 'gh-runner')

const candidates = ref([])
const selected = ref([])
const loading = ref(false)
const importing = ref(false)
const error = ref('')
const importResults = ref([])

let requestSeq = 0

const emptyDetail = computed(() => {
  if (props.config && props.config.hypervisor_configured === false) {
    return '后端未配置 KVM 宿主机（hypervisor），无法通过 virsh 发现虚拟机。可先在配置中补全宿主机信息。'
  }
  return `宿主机上没有匹配前缀「${vmNamePrefix.value}」的虚拟机，或虚拟机未启动。也可以手工添加节点。`
})

function selectable(row) {
  return Boolean(row.address) && !row.already_managed
}

function handleSelectionChange(rows) {
  selected.value = rows
}

async function load() {
  const current = ++requestSeq
  loading.value = true
  error.value = ''
  selected.value = []
  importResults.value = []
  try {
    const payload = await api.discover()
    if (current !== requestSeq) return
    candidates.value = Array.isArray(payload?.candidates) ? payload.candidates : []
    if (payload?.error_code) error.value = errorText(payload.error_code)
  } catch (err) {
    if (current !== requestSeq) return
    candidates.value = []
    error.value = err.message
  } finally {
    if (current === requestSeq) loading.value = false
  }
}

async function importSelected() {
  if (selected.value.length === 0) return
  importing.value = true
  const results = []
  for (const candidate of selected.value) {
    try {
      await api.createNode({ name: candidate.name, address: candidate.address, labels: ['self-hosted'] })
      results.push({ name: candidate.name, ok: true })
      candidate.already_managed = true
    } catch (err) {
      results.push({ name: candidate.name, ok: false, error: err.message })
    }
  }
  importing.value = false
  importResults.value = results
  selected.value = []
  const importedCount = results.filter((item) => item.ok).length
  if (importedCount > 0) {
    ElMessage.success(`已导入 ${importedCount} 个节点`)
    emit('imported')
  }
}

watch(
  () => props.visible,
  (visible) => {
    if (visible) load()
  },
)
</script>

<style scoped>
.discover {
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
}

.discover__head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--space-2);
}

.discover__hint {
  flex: 1;
  min-width: min(100%, 320px);
  font-size: var(--font-size-sm);
}

.discover__body {
  min-height: 180px;
  border: 1px solid var(--color-border-subtle);
  border-radius: var(--radius-sm);
  overflow: hidden;
}

.discover__results {
  display: flex;
  flex-direction: column;
  gap: var(--space-1);
  padding-top: var(--space-2);
  border-top: 1px solid var(--color-border-subtle);
}

.discover__heading {
  font-size: var(--font-size-sm);
  font-weight: 600;
  color: var(--color-text-secondary);
}

.discover__list {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
  gap: 2px var(--space-4);
  margin: 0;
  padding: 0;
  list-style: none;
  font-size: var(--font-size-sm);
}

.discover__list li {
  display: flex;
  gap: var(--space-2);
  min-width: 0;
}

.discover__result-name {
  color: var(--color-text-primary);
}

.discover__list .is-failed {
  color: var(--color-danger);
}
</style>
