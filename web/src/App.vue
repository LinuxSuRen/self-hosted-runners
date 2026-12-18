<template>
  <div class="app">
    <AppHeader
      :config="deck.config"
      :config-error="deck.configError"
      :live-state="deck.liveState"
      :updated-at="deck.liveUpdatedAt || deck.loadedAt"
    />

    <AppTabs v-model="activeTab" :tabs="TABS" />

    <main class="app-main">
      <template v-if="activeTab === 'runners'">
        <SummaryBar :summary="deck.summary" />
        <RunnersView />
      </template>
      <OperationsView v-else />
    </main>

    <footer class="app-footer">
      <span>Runner Deck <span class="mono">{{ versionText }}</span></span>
      <span class="muted">状态通过 SSE 实时推送 · 环境变量明文注入 · 默认仅监听本机</span>
    </footer>
  </div>
</template>

<script setup>
import { computed, onMounted, onUnmounted, ref } from 'vue'
import * as api from './api.js'
import { createStatusStream } from './realtime.js'
import { applyNode, applySnapshot, applySummary, deck, loadDashboard, setLiveState } from './store.js'
import AppHeader from './components/AppHeader.vue'
import AppTabs from './components/AppTabs.vue'
import SummaryBar from './components/SummaryBar.vue'
import RunnersView from './views/RunnersView.vue'
import OperationsView from './views/OperationsView.vue'

const TABS = [
  { value: 'runners', label: 'Runner 列表' },
  { value: 'operations', label: '操作审计' },
]

const activeTab = ref('runners')
const version = ref(null)

let stream = null

const versionText = computed(() => (version.value?.version ? version.value.version : '—'))

async function loadVersion() {
  try {
    version.value = await api.getVersion()
  } catch {
    version.value = null
  }
}

onMounted(async () => {
  // 首屏一次性对齐，之后由 SSE 推送增量；不再轮询。
  await loadDashboard()
  stream = createStatusStream({
    onSnapshot: (payload) => applySnapshot(payload),
    onNode: (payload) => {
      if (payload?.node) applyNode(payload.node)
    },
    onSummary: (payload) => {
      if (payload?.summary) applySummary(payload.summary)
    },
    onStateChange: (state) => setLiveState(state),
  })
  loadVersion()
})

onUnmounted(() => {
  if (!stream) return
  stream.close()
  stream = null
})
</script>

<style scoped>
.app {
  display: flex;
  flex-direction: column;
  min-height: 100dvh;
  max-width: 1360px;
  margin: 0 auto;
  padding: 0 var(--space-5);
}

.app-main {
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
  flex: 1;
  padding: var(--space-4) 0 var(--space-8);
}

.app-footer {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-2) var(--space-4);
  padding: var(--space-3) 0 var(--space-5);
  border-top: 1px solid var(--color-border-subtle);
  font-size: var(--font-size-sm);
  color: var(--color-text-dim);
}

@media (max-width: 720px) {
  .app {
    padding: 0 var(--space-3);
  }
}
</style>
