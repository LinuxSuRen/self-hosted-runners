<template>
  <el-dialog
    :model-value="visible"
    :title="isEdit ? '编辑节点' : '添加节点'"
    :width="dialogWidth"
    :close-on-click-modal="false"
    append-to-body
    @update:model-value="(value) => $emit('update:visible', value)"
  >
    <el-form ref="formRef" :model="form" :rules="rules" label-position="top" class="node-form" @submit.prevent>
      <div class="node-form__grid">
        <el-form-item label="节点名称" prop="name">
          <el-input v-model="form.name" maxlength="64" placeholder="如 gh-runner-06" />
        </el-form-item>
        <el-form-item label="地址" prop="address">
          <el-input v-model="form.address" maxlength="255" placeholder="如 192.168.110.26" />
        </el-form-item>
        <el-form-item label="SSH 端口" prop="ssh_port">
          <el-input-number v-model="form.ssh_port" :min="1" :max="65535" :step="1" controls-position="right" class="node-form__number" />
        </el-form-item>
        <el-form-item label="SSH 用户" prop="ssh_user">
          <el-input v-model="form.ssh_user" maxlength="64" placeholder="留空取服务端默认用户" />
        </el-form-item>
        <el-form-item label="Runner 目录" prop="runner_dir">
          <el-input v-model="form.runner_dir" placeholder="/opt/actions-runner" />
        </el-form-item>
        <el-form-item label="服务名" prop="service_name">
          <el-input v-model="form.service_name" placeholder="留空自动探测 actions.runner.*" />
        </el-form-item>
        <el-form-item label="标签" prop="labels" class="node-form__wide">
          <el-select
            v-model="form.labels"
            multiple
            filterable
            allow-create
            default-first-option
            :reserve-keyword="false"
            placeholder="输入后回车添加，如 self-hosted"
            class="node-form__select"
          />
        </el-form-item>
        <el-form-item label="密码环境变量名" prop="password_env">
          <el-input v-model="form.password_env" placeholder="如 SSH_PASSWORD（只存变量名）" />
        </el-form-item>
        <el-form-item label="使用 sudo" prop="use_sudo">
          <el-switch v-model="form.use_sudo" />
        </el-form-item>
        <el-form-item label="启用节点" prop="enabled">
          <el-switch v-model="form.enabled" />
        </el-form-item>
        <el-form-item label="备注" prop="note" class="node-form__wide">
          <el-input v-model="form.note" type="textarea" :rows="2" maxlength="200" show-word-limit placeholder="可选" />
        </el-form-item>
      </div>

      <ErrorBanner v-if="formError" title="保存失败" :message="formError" :retryable="false" />
    </el-form>

    <template #footer>
      <el-button @click="$emit('update:visible', false)">取消</el-button>
      <el-button type="primary" :loading="submitting" @click="submit">保存</el-button>
    </template>
  </el-dialog>
</template>

<script setup>
import { computed, reactive, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import * as api from '../api.js'
import { formatLabels } from '../utils/format.js'
import { useViewport } from '../composables/useViewport.js'
import ErrorBanner from './ErrorBanner.vue'

const props = defineProps({
  visible: { type: Boolean, default: false },
  node: { type: Object, default: null },
})

const emit = defineEmits(['update:visible', 'saved'])

const { width } = useViewport()
const dialogWidth = computed(() => (width.value < 720 ? '94%' : '640px'))
const isEdit = computed(() => Boolean(props.node && props.node.id))

const formRef = ref(null)
const submitting = ref(false)
const formError = ref('')

function defaultForm() {
  return {
    name: '',
    address: '',
    ssh_port: 22,
    ssh_user: '',
    use_sudo: true,
    runner_dir: '/opt/actions-runner',
    service_name: '',
    labels: [],
    note: '',
    enabled: true,
    password_env: '',
  }
}

const form = reactive(defaultForm())

const optionalPattern = (pattern, message) => (rule, value, callback) => {
  if (!value) return callback()
  return pattern.test(value) ? callback() : callback(new Error(message))
}

const rules = {
  name: [
    { required: true, message: '请填写节点名称', trigger: 'blur' },
    {
      pattern: /^[a-zA-Z0-9][a-zA-Z0-9._-]*$/,
      message: '名称需以字母或数字开头，只能包含字母、数字、点、下划线、连字符',
      trigger: 'blur',
    },
    { max: 64, message: '名称最长 64 个字符', trigger: 'blur' },
  ],
  address: [
    { required: true, message: '请填写节点地址', trigger: 'blur' },
    { max: 255, message: '地址最长 255 个字符', trigger: 'blur' },
  ],
  ssh_port: [{ type: 'number', min: 1, max: 65535, message: '端口需在 1–65535 之间', trigger: 'change' }],
  runner_dir: [
    {
      validator: (rule, value, callback) =>
        !value || String(value).startsWith('/') ? callback() : callback(new Error('Runner 目录需为绝对路径')),
      trigger: 'blur',
    },
  ],
  service_name: [
    { validator: optionalPattern(/^[A-Za-z0-9_.@-]+$/, '服务名只能包含字母、数字、下划线、点、@ 和连字符'), trigger: 'blur' },
  ],
  password_env: [
    { validator: optionalPattern(/^[A-Za-z_][A-Za-z0-9_]*$/, '密码环境变量名需匹配 ^[A-Za-z_][A-Za-z0-9_]*$'), trigger: 'blur' },
  ],
  labels: [
    {
      validator: (rule, value, callback) => {
        const list = formatLabels(value)
        if (list.length > 20) return callback(new Error('最多 20 个标签'))
        if (list.some((item) => item.length > 64)) return callback(new Error('每个标签长度为 1–64 个字符'))
        return callback()
      },
      trigger: 'change',
    },
  ],
}

function syncForm() {
  formError.value = ''
  const values = defaultForm()
  const source = props.node || {}
  for (const key of Object.keys(values)) {
    if (source[key] === undefined || source[key] === null) continue
    values[key] = key === 'labels' ? [...formatLabels(source[key])] : source[key]
  }
  Object.assign(form, values)
  formRef.value?.clearValidate()
}

watch(
  () => props.visible,
  (visible) => {
    if (visible) syncForm()
  },
)

function buildPayload() {
  const payload = {
    name: form.name.trim(),
    address: form.address.trim(),
    ssh_port: Number(form.ssh_port) || 22,
    ssh_user: form.ssh_user.trim(),
    use_sudo: Boolean(form.use_sudo),
    runner_dir: form.runner_dir.trim(),
    service_name: form.service_name.trim(),
    labels: formatLabels(form.labels).map((item) => String(item).trim()),
    note: form.note.trim(),
    enabled: Boolean(form.enabled),
    password_env: form.password_env.trim(),
  }
  if (!isEdit.value) {
    // 新建时省略空的可选字段，交给后端取默认值（ssh_defaults / runner 默认目录）。
    for (const key of ['ssh_user', 'service_name', 'note', 'password_env']) {
      if (!payload[key]) delete payload[key]
    }
  }
  return payload
}

async function submit() {
  formError.value = ''
  const valid = await formRef.value?.validate().catch(() => false)
  if (!valid) return
  submitting.value = true
  try {
    const payload = buildPayload()
    if (isEdit.value) await api.updateNode(props.node.id, payload)
    else await api.createNode(payload)
    ElMessage.success(isEdit.value ? '节点已更新' : '节点已添加')
    emit('saved')
    emit('update:visible', false)
  } catch (err) {
    formError.value = err.message
  } finally {
    submitting.value = false
  }
}
</script>

<style scoped>
.node-form__grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0 var(--space-4);
}

.node-form__wide {
  grid-column: 1 / -1;
}

.node-form__number {
  width: 100%;
}

.node-form__select {
  width: 100%;
}

.node-form :deep(.el-form-item__label) {
  font-size: var(--font-size-sm);
  color: var(--color-text-secondary);
}

@media (max-width: 640px) {
  .node-form__grid {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
