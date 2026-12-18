<template>
  <div class="docker-config-form">
    <DockerSummary :docker="info" />
    <p class="muted docker-config-form__hint">
      代理值与 daemon.json 均为明文，提交后会写入目标机文件；默认只启用发生修改的层。
    </p>

    <DockerProxySection
      v-for="layer in form.layers"
      :key="layer.key"
      :title="layer.title"
      :description="layer.description"
      :path="layer.path"
      :model-value="layer.proxy"
      :original="layer.original"
      :enabled="layer.enabled"
      :clear="layer.clear"
      @update:model-value="(value) => (layer.proxy = value)"
      @update:enabled="(value) => (layer.enabled = value)"
      @update:clear="(value) => setClear(layer, value)"
    />

    <DockerDaemonJsonEditor
      :enabled="form.daemonJsonEnabled"
      :model-value="form.daemonJsonText"
      :has-daemon-json="form.hasDaemonJson"
      @update:enabled="(value) => (form.daemonJsonEnabled = value)"
      @update:model-value="(value) => (form.daemonJsonText = value)"
      @format="$emit('format')"
    />

    <DockerRestartPolicy
      v-model="form.restartMode"
      :running-containers="runningContainers"
      :docker-active="dockerActive"
    />

    <ErrorBanner v-if="formError" title="无法提交" :message="formError" :retryable="false" />
    <DockerResultList v-if="results.length > 0" :results="results" />

    <p v-if="submitting" class="muted docker-config-form__hint">
      正在写入并重启：忙碌的节点会等待空闲后重启，最长等待 30 分钟，请勿关闭窗口。
    </p>
  </div>
</template>

<script setup>
import { computed } from 'vue'
import DockerSummary from './DockerSummary.vue'
import DockerProxySection from './DockerProxySection.vue'
import DockerDaemonJsonEditor from './DockerDaemonJsonEditor.vue'
import DockerRestartPolicy from './DockerRestartPolicy.vue'
import DockerResultList from './DockerResultList.vue'
import ErrorBanner from './ErrorBanner.vue'

const props = defineProps({
  info: { type: Object, default: null },
  form: { type: Object, required: true },
  results: { type: Array, default: () => [] },
  submitting: { type: Boolean, default: false },
  formError: { type: String, default: '' },
})

defineEmits(['format'])

const runningContainers = computed(() => {
  const value = Number(props.info?.running_containers)
  return Number.isFinite(value) ? value : 0
})

const dockerActive = computed(() => Boolean(props.info?.active))

function setClear(layer, value) {
  layer.clear = value
  if (value) layer.enabled = true
}
</script>

<style scoped>
.docker-config-form {
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
}

.docker-config-form__hint {
  font-size: var(--font-size-sm);
  overflow-wrap: anywhere;
}
</style>
