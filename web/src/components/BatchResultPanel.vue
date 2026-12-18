<template>
  <section class="batch-result panel" aria-live="polite">
    <header class="batch-result__head">
      <div class="batch-result__titles">
        <span class="batch-result__title">{{ title }}</span>
        <span class="batch-result__summary">
          成功 <span class="mono">{{ successCount }}</span>
          <template v-if="failedCount > 0">
            · 失败 <span class="mono batch-result__failed">{{ failedCount }}</span>
          </template>
        </span>
      </div>
      <el-button link @click="$emit('close')">关闭</el-button>
    </header>

    <ul class="batch-result__list">
      <li v-for="item in results" :key="item.node_id ?? item.name" class="batch-result__item" :class="{ 'is-failed': !item.ok }">
        <el-icon class="batch-result__icon">
          <CircleCheckFilled v-if="item.ok" />
          <CircleCloseFilled v-else />
        </el-icon>
        <span class="batch-result__node">{{ item.name || `节点 #${item.node_id}` }}</span>
        <span class="batch-result__state">{{ item.ok ? '成功' : errorText(item.error_code) }}</span>
      </li>
    </ul>

    <p v-if="note" class="batch-result__note">{{ note }}</p>
  </section>
</template>

<script setup>
import { computed } from 'vue'
import { CircleCheckFilled, CircleCloseFilled } from '@element-plus/icons-vue'
import { errorText } from '../utils/labels.js'

const props = defineProps({
  title: { type: String, default: '操作结果' },
  results: { type: Array, default: () => [] },
  note: { type: String, default: '' },
})

defineEmits(['close'])

const successCount = computed(() => props.results.filter((item) => item.ok).length)
const failedCount = computed(() => props.results.length - successCount.value)
</script>

<style scoped>
.batch-result {
  padding: var(--space-3) var(--space-4);
}

.batch-result__head {
  display: flex;
  align-items: center;
  gap: var(--space-3);
}

.batch-result__titles {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: var(--space-2);
  flex: 1;
}

.batch-result__title {
  font-weight: 600;
}

.batch-result__summary {
  font-size: var(--font-size-sm);
  color: var(--color-text-secondary);
}

.batch-result__failed {
  color: var(--color-danger);
}

.batch-result__list {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
  gap: var(--space-1) var(--space-4);
  margin: var(--space-2) 0 0;
  padding: 0;
  list-style: none;
}

.batch-result__item {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  padding: 2px 0;
  font-size: var(--font-size-sm);
  min-width: 0;
}

.batch-result__icon {
  flex: none;
  color: var(--color-success);
}

.batch-result__item.is-failed .batch-result__icon {
  color: var(--color-danger);
}

.batch-result__node {
  font-family: var(--font-mono);
  font-size: var(--font-size-sm);
  color: var(--color-text-primary);
  overflow-wrap: anywhere;
}

.batch-result__state {
  color: var(--color-text-secondary);
  overflow-wrap: anywhere;
}

.batch-result__item.is-failed .batch-result__state {
  color: var(--color-danger);
}

.batch-result__note {
  margin-top: var(--space-2);
  font-size: var(--font-size-sm);
  color: var(--color-warning);
}
</style>
