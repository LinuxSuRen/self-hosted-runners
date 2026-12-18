<template>
  <div class="docker-summary panel">
    <dl class="docker-summary__list">
      <div class="docker-summary__item">
        <dt>Docker 版本</dt>
        <dd class="mono">{{ docker?.version || '—' }}</dd>
      </div>
      <div class="docker-summary__item">
        <dt>运行状态</dt>
        <dd>
          <el-tag size="small" :type="active ? 'success' : 'info'" effect="plain">
            {{ active ? 'active' : '未运行' }}
          </el-tag>
        </dd>
      </div>
      <div class="docker-summary__item">
        <dt>运行中容器</dt>
        <dd class="mono">{{ runningContainers }}</dd>
      </div>
    </dl>
    <p v-if="!active" class="docker-summary__warn">
      Docker 当前未运行，重启后健康检查可能失败并触发自动回滚。
    </p>
  </div>
</template>

<script setup>
import { computed } from 'vue'

const props = defineProps({
  docker: { type: Object, default: null },
})

const active = computed(() => Boolean(props.docker?.active))

const runningContainers = computed(() => {
  const value = Number(props.docker?.running_containers)
  return Number.isFinite(value) ? value : '—'
})
</script>

<style scoped>
.docker-summary {
  padding: var(--space-3) var(--space-4);
}

.docker-summary__list {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-2) var(--space-8);
  margin: 0;
}

.docker-summary__item {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.docker-summary__item dt {
  font-size: var(--font-size-sm);
  color: var(--color-text-dim);
}

.docker-summary__item dd {
  margin: 0;
  font-size: var(--font-size-base);
  font-weight: 600;
  color: var(--color-text-primary);
}

.docker-summary__warn {
  margin-top: var(--space-2);
  font-size: var(--font-size-sm);
  color: var(--color-warning);
}
</style>
