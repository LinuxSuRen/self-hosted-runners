<template>
  <div class="error-banner" role="alert">
    <el-icon class="error-banner__icon"><WarningFilled /></el-icon>
    <div class="error-banner__body">
      <p class="error-banner__title">{{ title }}</p>
      <p class="error-banner__message">{{ message }}</p>
    </div>
    <el-button v-if="retryable" size="small" :icon="Refresh" :loading="loading" @click="$emit('retry')">重试</el-button>
  </div>
</template>

<script setup>
import { Refresh, WarningFilled } from '@element-plus/icons-vue'

defineProps({
  title: { type: String, default: '加载失败' },
  message: { type: String, default: '' },
  loading: { type: Boolean, default: false },
  retryable: { type: Boolean, default: true },
})

defineEmits(['retry'])
</script>

<style scoped>
.error-banner {
  display: flex;
  align-items: center;
  gap: var(--space-3);
  padding: var(--space-3) var(--space-4);
  border: 1px solid var(--color-border);
  border-left: 3px solid var(--color-danger);
  border-radius: var(--radius-sm);
  background: var(--color-bg-panel);
  box-shadow: var(--shadow-panel);
}

.error-banner__icon {
  flex: none;
  font-size: 18px;
  color: var(--color-danger);
}

.error-banner__body {
  flex: 1;
  min-width: 0;
}

.error-banner__title {
  font-size: var(--font-size-base);
  font-weight: 600;
}

.error-banner__message {
  font-size: var(--font-size-sm);
  color: var(--color-text-secondary);
  overflow-wrap: anywhere;
}
</style>
