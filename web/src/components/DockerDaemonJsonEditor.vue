<template>
  <section class="daemon-json" :class="{ 'is-enabled': enabled }">
    <div class="daemon-json__head">
      <el-checkbox :model-value="enabled" @update:model-value="(value) => $emit('update:enabled', value)">
        <span class="daemon-json__title">高级：编辑 /etc/docker/daemon.json</span>
      </el-checkbox>
      <el-button v-if="enabled" size="small" @click="$emit('format')">格式化</el-button>
    </div>

    <template v-if="enabled">
      <el-input
        :model-value="modelValue"
        type="textarea"
        :rows="8"
        class="daemon-json__textarea mono"
        :placeholder="DAEMON_JSON_SAMPLE"
        @update:model-value="(value) => $emit('update:modelValue', value)"
      />
      <p class="daemon-json__hint">
        提交前会在目标机执行 dockerd --validate 校验，校验失败不会修改任何文件。当前：
        {{ hasDaemonJson ? '已有 daemon.json' : '没有 daemon.json' }}
      </p>
      <p class="daemon-json__hint daemon-json__hint--warn">
        留空提交表示删除 /etc/docker/daemon.json（该操作不可撤销，仅能通过重新填写恢复）。
      </p>
    </template>
    <p v-else class="daemon-json__hint">未启用：不修改 daemon.json。</p>
  </section>
</template>

<script setup>
import { DAEMON_JSON_SAMPLE } from '../utils/docker.js'

defineProps({
  enabled: { type: Boolean, default: false },
  modelValue: { type: String, default: '' },
  hasDaemonJson: { type: Boolean, default: false },
})

defineEmits(['update:enabled', 'update:modelValue', 'format'])
</script>

<style scoped>
.daemon-json {
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
  padding: var(--space-3) var(--space-4);
  border: 1px solid var(--color-border-subtle);
  border-radius: var(--radius-md);
}

.daemon-json.is-enabled {
  border-color: var(--color-border);
  background: var(--color-bg-elevated);
}

.daemon-json__head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--space-2);
}

.daemon-json__title {
  font-size: var(--font-size-base);
  font-weight: 600;
  color: var(--color-text-primary);
}

.daemon-json__textarea {
  width: 100%;
}

.daemon-json__textarea :deep(.el-textarea__inner) {
  font-family: var(--font-mono);
  font-size: var(--font-size-sm);
  line-height: 1.6;
}

.daemon-json__hint {
  font-size: var(--font-size-sm);
  color: var(--color-text-dim);
  overflow-wrap: anywhere;
}

.daemon-json__hint--warn {
  color: var(--color-warning);
}
</style>
