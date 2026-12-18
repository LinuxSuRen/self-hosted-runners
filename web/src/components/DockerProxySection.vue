<template>
  <section class="proxy-section" :class="{ 'is-enabled': enabled }">
    <div class="proxy-section__head">
      <el-checkbox :model-value="enabled" @update:model-value="(value) => $emit('update:enabled', value)">
        <span class="proxy-section__title">{{ title }}</span>
      </el-checkbox>
      <span class="proxy-section__path mono" :title="path">{{ path }}</span>
    </div>
    <p class="proxy-section__description">{{ description }}</p>

    <!-- 输入始终可见：编辑任一值会自动启用该层，勾选左侧也可手动启用。 -->
    <div class="proxy-section__fields">
      <label v-for="field in FIELDS" :key="field.key" class="proxy-section__field">
        <span class="proxy-section__label mono">{{ field.label }}</span>
        <el-input
          :model-value="modelValue?.[field.key]"
          class="mono"
          :disabled="clear"
          :placeholder="field.placeholder"
          :maxlength="field.key === 'no_proxy' ? 2048 : 512"
          @update:model-value="(value) => updateField(field.key, value)"
        />
      </label>
    </div>

    <el-checkbox :model-value="clear" @update:model-value="(value) => $emit('update:clear', value)">
      清除该层代理
    </el-checkbox>
    <p v-if="clear" class="proxy-section__hint proxy-section__hint--warn">
      提交后移除该层代理配置（删除对应文件或配置键）。
    </p>
    <p v-else-if="changed" class="proxy-section__hint">该层有修改，提交时会写入目标机文件。</p>
    <p v-else-if="!enabled" class="proxy-section__hint">未启用：该层配置保持不变；修改任一输入或勾选左侧启用后提交。</p>
  </section>
</template>

<script setup>
import { computed } from 'vue'
import { isProxyLayerChanged, pickProxy } from '../utils/docker.js'

const FIELDS = [
  { key: 'http_proxy', label: 'HTTP_PROXY', placeholder: 'http://192.168.110.40:7890' },
  { key: 'https_proxy', label: 'HTTPS_PROXY', placeholder: 'http://192.168.110.40:7890' },
  { key: 'no_proxy', label: 'NO_PROXY', placeholder: 'localhost,127.0.0.1,::1,192.168.0.0/16' },
]

const props = defineProps({
  title: { type: String, required: true },
  description: { type: String, default: '' },
  path: { type: String, default: '' },
  modelValue: { type: Object, default: () => ({}) },
  original: { type: Object, default: () => ({}) },
  enabled: { type: Boolean, default: false },
  clear: { type: Boolean, default: false },
})

const emit = defineEmits(['update:modelValue', 'update:enabled', 'update:clear'])

const changed = computed(() => isProxyLayerChanged(props.modelValue, props.original))

function updateField(field, value) {
  emit('update:modelValue', { ...pickProxy(props.modelValue), [field]: value })
}
</script>

<style scoped>
.proxy-section {
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
  padding: var(--space-3) var(--space-4);
  border: 1px solid var(--color-border-subtle);
  border-radius: var(--radius-md);
  background: var(--color-bg-panel);
}

.proxy-section.is-enabled {
  border-color: var(--color-border);
  background: var(--color-bg-elevated);
}

.proxy-section__head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--space-2) var(--space-3);
}

.proxy-section__title {
  font-size: var(--font-size-base);
  font-weight: 600;
  color: var(--color-text-primary);
}

.proxy-section__path {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: var(--font-size-sm);
  color: var(--color-text-dim);
}

.proxy-section__description {
  font-size: var(--font-size-sm);
  color: var(--color-text-secondary);
}

.proxy-section__fields {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(210px, 1fr));
  gap: var(--space-2);
}

.proxy-section__field {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}

.proxy-section__label {
  font-size: var(--font-size-sm);
  color: var(--color-text-dim);
}

.proxy-section__hint {
  font-size: var(--font-size-sm);
  color: var(--color-text-dim);
  overflow-wrap: anywhere;
}

.proxy-section__hint--warn {
  color: var(--color-warning);
}
</style>
