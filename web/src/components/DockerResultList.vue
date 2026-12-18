<template>
  <section class="docker-results panel" aria-live="polite">
    <header class="docker-results__head">
      <span class="docker-results__title">Docker 配置结果</span>
      <span class="docker-results__summary">
        成功 <span class="mono">{{ successCount }}</span>
        <template v-if="failedCount > 0">
          · 失败 <span class="mono docker-results__failed">{{ failedCount }}</span>
        </template>
      </span>
    </header>

    <ul class="docker-results__list">
      <li v-for="item in results" :key="item.node_id" class="docker-results__item" :class="{ 'is-failed': !item.ok }">
        <div class="docker-results__row">
          <span class="docker-results__node mono">{{ item.name || `节点 #${item.node_id}` }}</span>
          <span class="docker-results__state">{{ item.ok ? '成功' : errorText(item.error_code) }}</span>
        </div>
        <div class="docker-results__tags">
          <span v-for="layer in appliedLayers(item)" :key="layer" class="docker-tag">已应用 {{ layer }}</span>
          <span v-for="service in restartedServices(item)" :key="service" class="docker-tag">已重启 {{ service }}</span>
          <span v-if="item.restart_required" class="docker-tag docker-tag--warn">需要重启才能生效</span>
          <span v-if="item.rolled_back" class="docker-tag docker-tag--danger">已回滚到原配置</span>
        </div>
      </li>
    </ul>
  </section>
</template>

<script setup>
import { computed } from 'vue'
import { appliedLayers, restartedServices } from '../utils/docker.js'
import { errorText } from '../utils/labels.js'

const props = defineProps({
  results: { type: Array, default: () => [] },
})

const successCount = computed(() => props.results.filter((item) => item.ok).length)
const failedCount = computed(() => props.results.length - successCount.value)
</script>

<style scoped>
.docker-results {
  padding: var(--space-3) var(--space-4);
}

.docker-results__head {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  justify-content: space-between;
  gap: var(--space-2);
}

.docker-results__title {
  font-weight: 600;
}

.docker-results__summary {
  font-size: var(--font-size-sm);
  color: var(--color-text-secondary);
}

.docker-results__failed {
  color: var(--color-danger);
}

.docker-results__list {
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
  margin: var(--space-2) 0 0;
  padding: 0;
  list-style: none;
}

.docker-results__item {
  display: flex;
  flex-direction: column;
  gap: var(--space-1);
  padding: var(--space-2);
  border-radius: var(--radius-sm);
  background: var(--color-bg-elevated);
}

.docker-results__item.is-failed {
  background: var(--color-danger-soft);
}

.docker-results__row {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: var(--space-2);
}

.docker-results__node {
  font-size: var(--font-size-sm);
  font-weight: 600;
}

.docker-results__state {
  font-size: var(--font-size-sm);
  color: var(--color-success);
}

.docker-results__item.is-failed .docker-results__state {
  color: var(--color-danger);
}

.docker-results__tags {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-1);
}

.docker-tag {
  padding: 0 7px;
  border-radius: var(--radius-sm);
  border: 1px solid var(--color-border-subtle);
  background: var(--color-bg-panel);
  font-size: var(--font-size-sm);
  line-height: 19px;
  color: var(--color-text-secondary);
}

.docker-tag--warn {
  color: var(--color-warning);
  border-color: #ecd9b6;
  background: var(--color-warning-soft);
}

.docker-tag--danger {
  color: var(--color-danger);
  border-color: #f0cfcb;
  background: var(--color-danger-soft);
}
</style>
