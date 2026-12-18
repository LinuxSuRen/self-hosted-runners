<template>
  <section class="runners-view">
    <BatchToolbar
      :selected-count="selectedIds.length"
      :total="deck.nodes.length"
      :refreshing="refreshing"
      @select-all="handleSelectAll"
      @clear="handleClearSelection"
      @refresh="handleRefresh"
      @batch="handleBatch"
      @env="openEnvForSelection"
      @docker="openDockerForSelection"
      @add="openCreate"
      @discover="discoverVisible = true"
    />

    <BatchResultPanel
      v-if="batchResult"
      :title="batchResult.title"
      :results="batchResult.results"
      :note="batchResult.note"
      @close="batchResult = null"
    />

    <ErrorBanner
      v-if="deck.nodesError"
      title="节点列表加载失败"
      :message="deck.nodesError"
      :loading="deck.nodesLoading"
      @retry="reload"
    />

    <RunnerTable
      ref="tableRef"
      :nodes="deck.nodes"
      :loading="deck.nodesLoading"
      :selected-ids="selectedIds"
      @selection-change="handleSelectionChange"
      @refresh="handleRowRefresh"
      @logs="openLogs"
      @env="openEnvForNode"
      @edit="openEdit"
      @remove="handleRemove"
    >
      <template #empty>
        <EmptyState title="还没有纳管 Runner" :detail="emptyDetail">
          <el-button size="small" type="primary" :icon="Plus" @click="openCreate">添加节点</el-button>
          <el-button size="small" :icon="Search" @click="discoverVisible = true">发现虚拟机</el-button>
        </EmptyState>
      </template>
    </RunnerTable>

    <EnvDialog v-model:visible="envVisible" :nodes="envNodes" @applied="handleEnvApplied" />
    <DockerDialog v-model:visible="dockerVisible" :nodes="dockerNodes" @applied="reload" />
    <LogsDrawer v-model:visible="logsVisible" :node="logNode" />
    <NodeFormDialog v-model:visible="formVisible" :node="formNode" @saved="reload" />
    <DiscoverDialog v-model:visible="discoverVisible" :config="deck.config" @imported="reload" />
  </section>
</template>

<script setup>
import { computed, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { Plus, Search } from '@element-plus/icons-vue'
import * as api from '../api.js'
import { deck, loadDashboard } from '../store.js'
import { actionLabel, errorText } from '../utils/labels.js'
import { confirmDanger } from '../utils/dialog.js'
import BatchToolbar from '../components/BatchToolbar.vue'
import BatchResultPanel from '../components/BatchResultPanel.vue'
import ErrorBanner from '../components/ErrorBanner.vue'
import EmptyState from '../components/EmptyState.vue'
import RunnerTable from '../components/RunnerTable.vue'
import EnvDialog from '../components/EnvDialog.vue'
import DockerDialog from '../components/DockerDialog.vue'
import LogsDrawer from '../components/LogsDrawer.vue'
import NodeFormDialog from '../components/NodeFormDialog.vue'
import DiscoverDialog from '../components/DiscoverDialog.vue'

const tableRef = ref(null)
const selectedIds = ref([])
const batchResult = ref(null)
const refreshing = ref(false)
const envVisible = ref(false)
const envNodes = ref([])
const dockerVisible = ref(false)
const dockerNodes = ref([])
const logsVisible = ref(false)
const logNode = ref(null)
const formVisible = ref(false)
const formNode = ref(null)
const discoverVisible = ref(false)

const selectedNodes = computed(() => deck.nodes.filter((node) => selectedIds.value.includes(node.id)))

const emptyDetail = computed(() => {
  if (deck.config?.transport === 'mock') {
    return '当前是 Mock 模拟模式：后端首次启动会自动预置 5 台示例 Runner。若列表仍为空，可手动添加节点，或检查后端日志。'
  }
  if (deck.config?.transport === 'ssh') {
    return '还没有纳管任何 Runner。可以添加节点，或从 KVM 宿主机发现虚拟机；开发调试时也可以把后端配置为 transport: mock。'
  }
  return '还没有纳管任何 Runner。先确认后端服务已启动，然后添加节点，或从 KVM 宿主机发现虚拟机。'
})

function reload() {
  return loadDashboard()
}

function handleSelectionChange(rows) {
  selectedIds.value = rows.map((row) => row.id)
}

function handleSelectAll() {
  tableRef.value?.selectAll()
}

function handleClearSelection() {
  tableRef.value?.clearSelection()
}

async function handleRefresh() {
  refreshing.value = true
  const ids = [...selectedIds.value]
  try {
    const payload = await api.refreshNodes(ids)
    batchResult.value = {
      title: ids.length > 0 ? '刷新结果' : '全量刷新结果',
      results: Array.isArray(payload?.results) ? payload.results : [],
      note: payload?.github_error_code ? `GitHub 状态未更新：${errorText(payload.github_error_code)}` : '',
    }
    await reload()
  } catch (err) {
    ElMessage.error(err.message)
  } finally {
    refreshing.value = false
  }
}

async function handleBatch(action) {
  const ids = [...selectedIds.value]
  if (ids.length === 0) return
  if (action === 'stop' || action === 'restart') {
    const confirmed = await confirmDanger({
      title: `${actionLabel(action)} Runner`,
      message: `将对选中的 ${ids.length} 个节点执行「${actionLabel(action)}」，确定继续吗？`,
      confirmText: actionLabel(action),
    })
    if (!confirmed) return
  }
  try {
    const payload = await api.batchAction(ids, action)
    batchResult.value = {
      title: `${actionLabel(action)}结果`,
      results: Array.isArray(payload?.results) ? payload.results : [],
      note: '',
    }
    await reload()
  } catch (err) {
    ElMessage.error(err.message)
  }
}

async function handleRowRefresh(row) {
  try {
    const updated = await api.refreshNode(row.id)
    const code = updated?.status?.error_code
    if (code) ElMessage.warning(`${row.name} 刷新失败：${errorText(code)}`)
    else ElMessage.success(`${row.name} 已刷新`)
    await reload()
  } catch (err) {
    ElMessage.error(err.message)
  }
}

function openEnvForSelection() {
  if (selectedNodes.value.length === 0) return
  envNodes.value = [...selectedNodes.value]
  envVisible.value = true
}

function openEnvForNode(row) {
  envNodes.value = [row]
  envVisible.value = true
}

function openDockerForSelection() {
  if (selectedNodes.value.length === 0) return
  dockerNodes.value = [...selectedNodes.value]
  dockerVisible.value = true
}

function handleEnvApplied(results) {
  batchResult.value = { title: '环境变量应用结果', results, note: '' }
  reload()
}

function openLogs(row) {
  logNode.value = row
  logsVisible.value = true
}

function openCreate() {
  formNode.value = null
  formVisible.value = true
}

function openEdit(row) {
  formNode.value = row
  formVisible.value = true
}

async function handleRemove(row) {
  const confirmed = await confirmDanger({
    title: '删除节点',
    message: `确定删除「${row.name}」吗？只删除管理记录，不会改动虚拟机上的 Runner。`,
    confirmText: '删除',
  })
  if (!confirmed) return
  try {
    await api.deleteNode(row.id)
    ElMessage.success('节点已删除')
    selectedIds.value = selectedIds.value.filter((id) => id !== row.id)
    await reload()
  } catch (err) {
    ElMessage.error(err.message)
  }
}
</script>

<style scoped>
.runners-view {
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
}
</style>
