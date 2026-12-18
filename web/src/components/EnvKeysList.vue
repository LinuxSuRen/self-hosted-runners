<template>
  <ul class="env-keys">
    <li v-for="item in items" :key="item.key" class="env-keys__item" :class="{ 'is-removed': item.removed }">
      <span class="mono env-keys__key">{{ item.key }}</span>
      <span class="mono env-keys__value" :class="{ 'is-empty': !valueOf(item) }" :title="valueText(item)">
        {{ displayValue(item) }}
      </span>
      <el-button link size="small" :type="item.removed ? 'primary' : 'danger'" @click="$emit('toggle', item)">
        {{ item.removed ? '恢复' : '删除' }}
      </el-button>
    </li>
  </ul>
</template>

<script setup>
const MAX_VALUE_CHARS = 40

defineProps({
  items: { type: Array, default: () => [] },
})

defineEmits(['toggle'])

function valueOf(item) {
  return typeof item.value === 'string' ? item.value : ''
}

function valueText(item) {
  return valueOf(item) || '空值'
}

// 长值截断展示，完整值放在 title 里，供鼠标悬浮查看。
function displayValue(item) {
  const value = valueOf(item)
  if (!value) return '空值'
  return value.length > MAX_VALUE_CHARS ? `${value.slice(0, MAX_VALUE_CHARS)}…` : value
}
</script>

<style scoped>
.env-keys {
  display: flex;
  flex-direction: column;
  gap: 2px;
  max-height: 132px;
  margin: 0;
  padding: 0;
  list-style: none;
  overflow-y: auto;
}

.env-keys__item {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  padding: 2px var(--space-2);
  border-radius: var(--radius-sm);
  background: var(--color-bg-elevated);
}

.env-keys__item.is-removed {
  background: var(--color-danger-soft);
}

.env-keys__item.is-removed .env-keys__key,
.env-keys__item.is-removed .env-keys__value {
  color: var(--color-danger);
  text-decoration: line-through;
}

.env-keys__key {
  flex: 0 1 auto;
  min-width: 0;
  font-size: var(--font-size-sm);
  overflow-wrap: anywhere;
}

.env-keys__value {
  flex: 0 1 45%;
  min-width: 0;
  color: var(--color-text-secondary);
  font-size: var(--font-size-sm);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.env-keys__value.is-empty {
  color: var(--color-text-dim);
}
</style>
