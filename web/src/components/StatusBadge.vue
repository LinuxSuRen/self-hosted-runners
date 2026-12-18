<template>
  <span class="status-badge" :class="`status-badge--${meta.tone}`">
    <span class="status-badge__dot" aria-hidden="true"></span>
    <span>{{ meta.label }}</span>
  </span>
</template>

<script setup>
import { computed } from 'vue'
import { statusMeta } from '../utils/labels.js'

const props = defineProps({
  kind: { type: String, default: 'service' }, // service | runner | operation
  value: { type: String, default: 'unknown' },
})

const meta = computed(() => statusMeta(props.kind, props.value))
</script>

<style scoped>
.status-badge {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 1px 9px 1px 8px;
  border-radius: 999px;
  font-size: 12px;
  line-height: 20px;
  white-space: nowrap;
}

.status-badge__dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: currentColor;
}

.status-badge--success {
  color: var(--color-success);
  background: var(--color-success-soft);
}

.status-badge--warning {
  color: var(--color-warning);
  background: var(--color-warning-soft);
}

.status-badge--danger {
  color: var(--color-danger);
  background: var(--color-danger-soft);
}

.status-badge--neutral {
  color: var(--color-info);
  background: var(--color-info-soft);
}
</style>
