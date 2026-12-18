<template>
  <div class="toolbar">
    <div class="toolbar__selection">
      <span class="toolbar__count">
        已选 <span class="mono">{{ selectedCount }}</span> / <span class="mono">{{ total }}</span>
      </span>
      <el-button link type="primary" :disabled="total === 0 || selectedCount === total" @click="$emit('select-all')">
        全选
      </el-button>
      <el-button link :disabled="selectedCount === 0" @click="$emit('clear')">清除</el-button>
    </div>

    <div class="toolbar__actions">
      <el-button size="small" :icon="Refresh" :loading="refreshing" @click="$emit('refresh')">刷新</el-button>
      <el-button size="small" :icon="VideoPlay" :disabled="batchDisabled" @click="$emit('batch', 'start')">启动</el-button>
      <el-button size="small" :icon="VideoPause" :disabled="batchDisabled" @click="$emit('batch', 'stop')">停止</el-button>
      <el-button size="small" :icon="RefreshRight" :disabled="batchDisabled" @click="$emit('batch', 'restart')">重启</el-button>
      <el-button size="small" :icon="SetUp" :disabled="batchDisabled" @click="$emit('env')">注入环境变量</el-button>
      <el-button size="small" :icon="Box" :disabled="batchDisabled" @click="$emit('docker')">Docker 配置</el-button>
      <el-button size="small" type="primary" :icon="Plus" @click="$emit('add')">添加节点</el-button>
      <el-button size="small" :icon="Search" @click="$emit('discover')">发现虚拟机</el-button>
    </div>
  </div>
</template>

<script setup>
import { computed } from 'vue'
import { Box, Plus, Refresh, RefreshRight, Search, SetUp, VideoPause, VideoPlay } from '@element-plus/icons-vue'

const props = defineProps({
  selectedCount: { type: Number, default: 0 },
  total: { type: Number, default: 0 },
  refreshing: { type: Boolean, default: false },
})

defineEmits(['select-all', 'clear', 'refresh', 'batch', 'env', 'docker', 'add', 'discover'])

const batchDisabled = computed(() => props.selectedCount === 0)
</script>

<style scoped>
.toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--space-2) var(--space-4);
  padding: var(--space-2) 0;
}

.toolbar__selection {
  display: flex;
  align-items: center;
  gap: var(--space-1);
}

.toolbar__count {
  font-size: var(--font-size-sm);
  color: var(--color-text-secondary);
}

.toolbar__actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-2);
  margin-left: auto;
}

/* Element Plus 默认给相邻按钮加左边距，这里改用 gap 统一间距 */
.toolbar :deep(.el-button + .el-button) {
  margin-left: 0;
}

@media (max-width: 720px) {
  .toolbar__actions {
    margin-left: 0;
    width: 100%;
  }

  .toolbar__actions :deep(.el-button) {
    min-height: 40px;
  }
}
</style>
