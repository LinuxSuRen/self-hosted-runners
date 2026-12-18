<template>
  <div class="empty-state">
    <span class="empty-state__mark" aria-hidden="true">
      <svg viewBox="0 0 32 32" focusable="false">
        <path d="M6 10.5h8" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" />
        <path d="M6 16h5" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" opacity="0.7" />
        <path d="M6 21.5h8" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" />
        <path d="M19 9.5l5.5 6.5-5.5 6.5" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round" opacity="0.55" />
      </svg>
    </span>
    <p class="empty-state__title">{{ title }}</p>
    <p v-if="detail" class="empty-state__detail">{{ detail }}</p>
    <div v-if="$slots.default" class="empty-state__actions">
      <slot />
    </div>
  </div>
</template>

<script setup>
defineProps({
  title: { type: String, default: '暂无数据' },
  detail: { type: String, default: '' },
})
</script>

<style scoped>
.empty-state {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: var(--space-2);
  padding: var(--space-10) var(--space-4);
  text-align: center;
}

.empty-state__mark {
  display: inline-flex;
  width: 44px;
  height: 44px;
  align-items: center;
  justify-content: center;
  border-radius: var(--radius-md);
  background: var(--color-bg-sunken);
  color: var(--color-text-dim);
}

.empty-state__mark svg {
  width: 26px;
  height: 26px;
}

.empty-state__title {
  font-size: var(--font-size-lg);
  font-weight: 600;
  color: var(--color-text-primary);
}

.empty-state__detail {
  max-width: min(100%, 480px);
  font-size: var(--font-size-sm);
  color: var(--color-text-dim);
}

.empty-state__actions {
  display: flex;
  flex-wrap: wrap;
  justify-content: center;
  gap: var(--space-2);
  margin-top: var(--space-2);
}
</style>
