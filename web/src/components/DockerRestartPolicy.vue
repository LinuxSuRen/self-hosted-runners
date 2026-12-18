<template>
  <section class="restart-policy">
    <h4 class="restart-policy__heading">重启策略</h4>
    <el-radio-group
      :model-value="modelValue"
      class="restart-policy__radios"
      @update:model-value="(value) => $emit('update:modelValue', value)"
    >
      <el-radio value="none">只写入不重启</el-radio>
      <el-radio value="when_idle">等待 Runner 空闲后重启（默认，最长等待 30 分钟）</el-radio>
      <el-radio value="force">强制立即重启（会中断正在运行的任务）</el-radio>
    </el-radio-group>

    <p class="restart-policy__hint">{{ hint }}</p>
    <p v-if="forceWarning" class="restart-policy__warn">
      首个选中节点当前有 {{ runningContainers }} 个运行中的容器，强制重启 Docker 会中断它们。
    </p>
    <p v-if="dockerActive === false" class="restart-policy__warn">
      被选节点的 Docker 当前未运行，重启后健康检查可能失败并触发自动回滚。
    </p>
  </section>
</template>

<script setup>
import { computed } from 'vue'

const HINTS = {
  none: '只写入配置文件，不重启 Docker / Runner；结果会标记需要重启才能生效。',
  when_idle: '默认等待 Runner 空闲后再重启；超时未空闲的节点不会重启，配置仍已写入。',
  force: '立即重启 Docker 与 Runner，正在运行的 CI 任务会被中断。提交前需要二次确认。',
}

const props = defineProps({
  modelValue: { type: String, default: 'when_idle' },
  runningContainers: { type: Number, default: 0 },
  dockerActive: { type: Boolean, default: true },
})

defineEmits(['update:modelValue'])

const hint = computed(() => HINTS[props.modelValue] || HINTS.when_idle)
const forceWarning = computed(() => props.modelValue === 'force' && props.runningContainers > 0)
</script>

<style scoped>
.restart-policy {
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
  padding: var(--space-3) var(--space-4);
  border: 1px solid var(--color-border-subtle);
  border-radius: var(--radius-md);
}

.restart-policy__heading {
  font-size: var(--font-size-base);
  font-weight: 600;
}

.restart-policy__radios {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--space-1);
}

.restart-policy__radios :deep(.el-radio) {
  margin-right: 0;
}

.restart-policy__hint {
  font-size: var(--font-size-sm);
  color: var(--color-text-dim);
}

.restart-policy__warn {
  font-size: var(--font-size-sm);
  color: var(--color-warning);
}
</style>
