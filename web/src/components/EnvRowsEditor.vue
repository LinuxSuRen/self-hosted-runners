<template>
  <div class="env-rows">
    <div class="env-rows__head">
      <h4 class="env-rows__heading">写入变量</h4>
      <el-button size="small" :icon="Plus" @click="$emit('add')">新增一行</el-button>
    </div>

    <div v-for="(row, index) in rows" :key="row.uid" class="env-row">
      <el-input v-model="row.key" class="env-row__key mono" placeholder="变量名，如 HTTP_PROXY" maxlength="64" />
      <el-input
        v-model="row.value"
        class="env-row__value mono"
        placeholder="变量值（明文）"
        maxlength="4096"
      />
      <el-button
        link
        type="danger"
        :icon="Delete"
        :disabled="rows.length === 1"
        aria-label="删除这一行"
        @click="$emit('remove', index)"
      />
    </div>
  </div>
</template>

<script setup>
import { Delete, Plus } from '@element-plus/icons-vue'

defineProps({
  rows: { type: Array, default: () => [] },
})

defineEmits(['add', 'remove'])
</script>

<style scoped>
.env-rows {
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
}

.env-rows__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--space-2);
}

.env-rows__heading {
  font-size: var(--font-size-base);
  font-weight: 600;
}

.env-row {
  display: flex;
  align-items: center;
  gap: var(--space-2);
}

.env-row__key {
  flex: 0 0 38%;
}

.env-row__value {
  flex: 1;
  min-width: 0;
}

@media (max-width: 520px) {
  .env-row {
    flex-wrap: wrap;
  }

  .env-row__key {
    flex: 1 1 100%;
  }
}
</style>
