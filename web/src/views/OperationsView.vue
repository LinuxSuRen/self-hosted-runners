<template>
  <section class="operations">
    <div class="operations__head">
      <div>
        <h2 class="operations__title">操作审计</h2>
        <p class="operations__subtitle">记录启动、停止、重启与环境变量操作；只保留键名，不记录变量值。</p>
      </div>
      <el-button size="small" :icon="Refresh" :loading="loading" @click="load">刷新</el-button>
    </div>

    <ErrorBanner v-if="error" title="操作记录加载失败" :message="error" :loading="loading" @retry="load" />

    <div class="operations__table panel">
      <div class="operations__scroll">
        <div class="operations__inner">
          <el-table v-loading="loading" :data="rows" row-key="id" :header-cell-style="{ background: 'var(--color-bg-sunken)' }">
            <el-table-column label="时间" width="168">
              <template #default="{ row }"><span class="mono operations__time">{{ formatDateTime(row.created_at) }}</span></template>
            </el-table-column>
            <el-table-column label="操作" width="128">
              <template #default="{ row }">{{ actionLabel(row.action) }}</template>
            </el-table-column>
            <el-table-column label="目标节点" min-width="200">
              <template #default="{ row }">
                <div class="operations__targets">
                  <span v-for="target in formatLabels(row.targets)" :key="target" class="operations__target mono">{{ target }}</span>
                  <span v-if="formatLabels(row.targets).length === 0" class="muted">—</span>
                </div>
              </template>
            </el-table-column>
            <el-table-column label="状态" width="110">
              <template #default="{ row }"><StatusBadge kind="operation" :value="row.status" /></template>
            </el-table-column>
            <el-table-column label="详情" min-width="180" show-overflow-tooltip>
              <template #default="{ row }">{{ row.detail || '—' }}</template>
            </el-table-column>
            <template #empty>
              <EmptyState
                v-if="!loading && !error"
                title="还没有操作记录"
                detail="对 Runner 执行启动、停止、重启或注入环境变量后，这里会留下审计记录。"
              />
              <span v-else-if="!loading" class="muted">暂无记录</span>
            </template>
          </el-table>
        </div>
      </div>
    </div>

    <div v-if="total > PAGE_SIZE" class="operations__pagination">
      <el-pagination
        :current-page="page"
        :page-size="PAGE_SIZE"
        :total="total"
        layout="prev, pager, next, total"
        background
        small
        @current-change="handlePageChange"
      />
    </div>
  </section>
</template>

<script setup>
import { onMounted, ref } from 'vue'
import { Refresh } from '@element-plus/icons-vue'
import * as api from '../api.js'
import { actionLabel } from '../utils/labels.js'
import { formatDateTime, formatLabels } from '../utils/format.js'
import EmptyState from '../components/EmptyState.vue'
import ErrorBanner from '../components/ErrorBanner.vue'
import StatusBadge from '../components/StatusBadge.vue'

const PAGE_SIZE = 20

const rows = ref([])
const total = ref(0)
const page = ref(1)
const loading = ref(false)
const error = ref('')

let requestSeq = 0

async function load() {
  const current = ++requestSeq
  loading.value = true
  error.value = ''
  try {
    const payload = await api.getOperations({ page: page.value, pageSize: PAGE_SIZE })
    if (current !== requestSeq) return
    rows.value = Array.isArray(payload?.data) ? payload.data : []
    total.value = Number(payload?.total) || 0
  } catch (err) {
    if (current !== requestSeq) return
    rows.value = []
    total.value = 0
    error.value = err.message
  } finally {
    if (current === requestSeq) loading.value = false
  }
}

function handlePageChange(next) {
  page.value = next
  load()
}

onMounted(load)
</script>

<style scoped>
.operations {
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
}

.operations__head {
  display: flex;
  align-items: flex-start;
  gap: var(--space-4);
  padding: var(--space-2) 0;
}

.operations__title {
  font-size: var(--font-size-lg);
  font-weight: 600;
}

.operations__subtitle {
  font-size: var(--font-size-sm);
  color: var(--color-text-dim);
}

.operations__head .el-button {
  margin-left: auto;
}

.operations__table {
  overflow: hidden;
}

.operations__scroll {
  overflow-x: auto;
}

.operations__inner {
  min-width: 760px;
}

.operations__time {
  font-size: var(--font-size-sm);
  color: var(--color-text-secondary);
}

.operations__targets {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-1);
}

.operations__target {
  padding: 0 7px;
  border-radius: var(--radius-sm);
  background: var(--color-bg-elevated);
  border: 1px solid var(--color-border-subtle);
  font-size: var(--font-size-sm);
  line-height: 19px;
  color: var(--color-text-secondary);
}

.operations__pagination {
  display: flex;
  justify-content: flex-end;
}
</style>
