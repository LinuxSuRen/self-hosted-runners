<template>
  <nav class="app-tabs" aria-label="页面切换">
    <button
      v-for="tab in tabs"
      :key="tab.value"
      type="button"
      class="app-tabs__item"
      :class="{ 'is-active': modelValue === tab.value }"
      :aria-current="modelValue === tab.value ? 'page' : undefined"
      @click="$emit('update:modelValue', tab.value)"
    >
      {{ tab.label }}
    </button>
  </nav>
</template>

<script setup>
defineProps({
  tabs: { type: Array, default: () => [] },
  modelValue: { type: String, default: '' },
})

defineEmits(['update:modelValue'])
</script>

<style scoped>
.app-tabs {
  display: flex;
  gap: var(--space-1);
  border-bottom: 1px solid var(--color-border);
}

.app-tabs__item {
  position: relative;
  padding: var(--space-2) var(--space-3) var(--space-3);
  border: 0;
  background: transparent;
  color: var(--color-text-secondary);
  font-family: inherit;
  font-size: var(--font-size-base);
  cursor: pointer;
}

.app-tabs__item:hover {
  color: var(--color-text-primary);
}

.app-tabs__item.is-active {
  color: var(--color-text-primary);
  font-weight: 600;
}

.app-tabs__item.is-active::after {
  content: '';
  position: absolute;
  inset: auto 8px -1px;
  height: 2px;
  border-radius: 2px;
  background: var(--color-accent);
}

@media (max-width: 720px) {
  .app-tabs__item {
    min-height: 44px;
  }
}
</style>
