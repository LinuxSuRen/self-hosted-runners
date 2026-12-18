<template>
  <section class="summary panel" aria-label="Runner 概览">
    <div class="summary__lead">
      <span class="summary__eyebrow">Runner 总数</span>
      <strong class="summary__total mono">{{ display.total }}</strong>
      <span class="summary__hint">启用 <span class="mono">{{ display.enabled }}</span> 台</span>
    </div>

    <div class="summary__groups">
      <div v-for="group in GROUPS" :key="group.title" class="summary__group">
        <span class="summary__group-title">{{ group.title }}</span>
        <dl class="summary__stats">
          <div v-for="item in group.items" :key="item.key" class="summary__stat">
            <dt>{{ item.label }}</dt>
            <dd class="mono" :class="item.tone ? `is-${item.tone}` : ''">{{ display[item.key] }}</dd>
          </div>
        </dl>
      </div>
    </div>
  </section>
</template>

<script setup>
import { computed } from 'vue'

const props = defineProps({
  summary: { type: Object, default: null },
})

const GROUPS = [
  {
    title: '服务状态',
    items: [
      { key: 'service_active', label: '运行中', tone: 'success' },
      { key: 'service_inactive', label: '已停止' },
      { key: 'service_failed', label: '异常', tone: 'danger' },
      { key: 'service_unknown', label: '未知' },
    ],
  },
  {
    title: 'Runner 状态',
    items: [
      { key: 'runner_online', label: '在线', tone: 'success' },
      { key: 'runner_busy', label: '忙碌', tone: 'warning' },
      { key: 'runner_offline', label: '离线' },
      { key: 'runner_unknown', label: '未知' },
    ],
  },
]

const SUMMARY_KEYS = [
  'total',
  'enabled',
  'service_active',
  'service_inactive',
  'service_failed',
  'service_unknown',
  'runner_online',
  'runner_busy',
  'runner_offline',
  'runner_unknown',
]

// 未加载/加载失败时统一显示占位符，不做假数据兜底。
const display = computed(() => {
  const source = props.summary || {}
  const result = {}
  for (const key of SUMMARY_KEYS) {
    result[key] = Number.isFinite(source[key]) ? source[key] : '—'
  }
  return result
})
</script>

<style scoped>
.summary {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--space-6);
  padding: var(--space-4) var(--space-5);
}

.summary__lead {
  display: grid;
  grid-template-columns: auto 1fr;
  grid-template-rows: auto auto;
  align-items: baseline;
  column-gap: var(--space-2);
  min-width: 148px;
  padding-right: var(--space-6);
  border-right: 1px solid var(--color-border-subtle);
}

.summary__eyebrow {
  grid-column: 1 / -1;
  font-size: var(--font-size-sm);
  color: var(--color-text-dim);
}

.summary__total {
  font-size: 30px;
  font-weight: 600;
  line-height: 1.15;
  color: var(--color-text-primary);
}

.summary__hint {
  font-size: var(--font-size-sm);
  color: var(--color-text-secondary);
}

.summary__groups {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-8);
}

.summary__group-title {
  font-size: var(--font-size-sm);
  color: var(--color-text-dim);
}

.summary__stats {
  display: flex;
  gap: var(--space-5);
  margin: var(--space-1) 0 0;
}

.summary__stat {
  display: flex;
  flex-direction: column;
  gap: 1px;
}

.summary__stat dt {
  font-size: var(--font-size-sm);
  color: var(--color-text-secondary);
}

.summary__stat dd {
  margin: 0;
  font-size: var(--font-size-lg);
  font-weight: 600;
  color: var(--color-text-primary);
}

.summary__stat dd.is-success {
  color: var(--color-success);
}

.summary__stat dd.is-warning {
  color: var(--color-warning);
}

.summary__stat dd.is-danger {
  color: var(--color-danger);
}

@media (max-width: 720px) {
  .summary {
    gap: var(--space-4);
    padding: var(--space-4);
  }

  .summary__lead {
    padding-right: var(--space-4);
  }

  .summary__groups {
    gap: var(--space-5);
  }
}
</style>
