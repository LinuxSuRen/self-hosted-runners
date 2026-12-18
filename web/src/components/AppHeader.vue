<template>
  <header class="app-header">
    <div class="app-header__brand">
      <span class="brand-mark" aria-hidden="true">
        <svg viewBox="0 0 32 32" focusable="false">
          <rect width="32" height="32" rx="9" fill="#1b2432" />
          <path d="M7 10.5h10" stroke="#8fb4ff" stroke-width="3" stroke-linecap="round" />
          <path d="M7 16h7" stroke="#6d9af2" stroke-width="3" stroke-linecap="round" />
          <path d="M7 21.5h10" stroke="#8fb4ff" stroke-width="3" stroke-linecap="round" />
          <path d="M20 9.5l6 6.5-6 6.5" fill="none" stroke="#ffffff" stroke-width="3" stroke-linecap="round" stroke-linejoin="round" />
        </svg>
      </span>
      <span class="app-header__titles">
        <span class="app-header__title">Runner Deck</span>
        <span class="app-header__subtitle">自托管 GitHub Runner 控制台</span>
      </span>
    </div>

    <div class="app-header__meta">
      <span class="mode-badge" :class="`mode-badge--${mode.tone}`">
        <span class="mode-badge__dot" aria-hidden="true"></span>{{ mode.label }}
      </span>
      <span class="live-badge" :class="`live-badge--${liveBadge.tone}`" role="status" aria-live="polite">
        <span class="live-badge__dot" aria-hidden="true"></span>{{ liveBadge.label }}
      </span>
      <span class="app-header__updated">更新于 <span class="mono">{{ updatedText }}</span></span>

      <el-tooltip content="GitHub 项目主页" placement="bottom">
        <a
          class="github-link"
          href="https://github.com/LinuxSuRen/self-hosted-runners"
          target="_blank"
          rel="noopener noreferrer"
          aria-label="GitHub 项目主页"
        >
          <svg viewBox="0 0 16 16" width="18" height="18" aria-hidden="true" focusable="false">
            <path
              fill="currentColor"
              d="M8 0C3.58 0 0 3.58 0 8c0 3.54 2.29 6.53 5.47 7.59.4.07.55-.17.55-.38 0-.19-.01-.82-.01-1.49-2.01.37-2.53-.49-2.69-.94-.09-.23-.48-.94-.82-1.13-.28-.15-.68-.52-.01-.53.63-.01 1.08.58 1.23.82.72 1.21 1.87.87 2.33.66.07-.52.28-.87.51-1.07-1.78-.2-3.74-.89-3.74-3.96 0-.88.31-1.56.82-2.11-.07-.17-.36-1 0-2.08 0 0 .67-.21 2.2.82.64-.18 1.32-.27 2-.27.68 0 1.36.09 2 .27 1.53-1.04 2.2-.82 2.2-.82.36 1.08.07 1.91 0 2.08.51.55.82 1.23.82 2.11 0 3.07-1.96 3.76-3.74 3.96.29.24.55.75.55 1.51 0 1.09-.01 1.97-.01 2.23 0 .21.15.46.55.38A8.013 8.013 0 0 0 16 8c0-4.42-3.58-8-8-8Z"
            />
          </svg>
        </a>
      </el-tooltip>
    </div>
  </header>
</template>

<script setup>
import { computed } from 'vue'
import { formatRelative } from '../utils/format.js'

const LIVE_BADGES = {
  open: { label: '实时更新', tone: 'live' },
  connecting: { label: '重连中', tone: 'connecting' },
  reconnecting: { label: '重连中', tone: 'connecting' },
  closed: { label: '未连接', tone: 'offline' },
}

const props = defineProps({
  config: { type: Object, default: null },
  configError: { type: String, default: '' },
  updatedAt: { type: String, default: '' },
  liveState: { type: String, default: 'closed' },
})

const mode = computed(() => {
  if (props.config) {
    return props.config.transport === 'ssh'
      ? { label: 'SSH 直连', tone: 'ssh' }
      : { label: 'Mock 模拟', tone: 'mock' }
  }
  if (props.configError) return { label: '后端未连接', tone: 'offline' }
  return { label: '连接中', tone: 'pending' }
})

const liveBadge = computed(() => LIVE_BADGES[props.liveState] || LIVE_BADGES.closed)

const updatedText = computed(() => (props.updatedAt ? formatRelative(props.updatedAt) : '—'))
</script>

<style scoped>
.app-header {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--space-3) var(--space-6);
  padding: var(--space-5) 0 var(--space-4);
}

.app-header__brand {
  display: flex;
  align-items: center;
  gap: var(--space-3);
}

.brand-mark {
  display: inline-flex;
  width: 38px;
  height: 38px;
  flex: none;
  border-radius: var(--radius-md);
  box-shadow: var(--shadow-pop);
}

.brand-mark svg {
  display: block;
  width: 100%;
  height: 100%;
}

.app-header__titles {
  display: flex;
  flex-direction: column;
  line-height: 1.25;
}

.app-header__title {
  font-size: 19px;
  font-weight: 650;
  letter-spacing: 0.01em;
}

.app-header__subtitle {
  font-size: var(--font-size-sm);
  color: var(--color-text-dim);
}

.app-header__meta {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--space-2) var(--space-3);
  margin-left: auto;
}

.mode-badge,
.live-badge {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 2px 10px 2px 8px;
  border-radius: 999px;
  border: 1px solid transparent;
  font-size: var(--font-size-sm);
}

.mode-badge__dot,
.live-badge__dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: currentColor;
}

.mode-badge--mock {
  color: var(--color-accent-strong);
  background: var(--color-accent-soft);
  border-color: #c9daf8;
}

.mode-badge--ssh {
  color: var(--color-success);
  background: var(--color-success-soft);
  border-color: #c8e8d8;
}

.mode-badge--offline {
  color: var(--color-danger);
  background: var(--color-danger-soft);
  border-color: #f0cfcb;
}

.mode-badge--pending {
  color: var(--color-text-dim);
  background: var(--color-info-soft);
  border-color: var(--color-border-subtle);
}

.live-badge--live {
  color: var(--color-success);
  background: var(--color-success-soft);
  border-color: #c8e8d8;
}

.live-badge--connecting {
  color: var(--color-warning);
  background: var(--color-warning-soft);
  border-color: #ecd9b6;
}

.live-badge--offline {
  color: var(--color-danger);
  background: var(--color-danger-soft);
  border-color: #f0cfcb;
}

.app-header__updated {
  font-size: var(--font-size-sm);
  color: var(--color-text-dim);
}

.github-link {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 32px;
  height: 32px;
  border-radius: var(--radius-sm);
  border: 1px solid var(--color-border-subtle);
  background: var(--color-bg-panel);
  color: var(--color-text-secondary);
}

.github-link:hover {
  border-color: var(--color-border-strong);
  color: var(--color-text-primary);
  background: var(--color-bg-elevated);
}

@media (max-width: 720px) {
  .app-header {
    padding-top: var(--space-4);
  }

  .app-header__meta {
    width: 100%;
    margin-left: 0;
  }

  .app-header__updated {
    order: 3;
  }

  .github-link {
    width: 44px;
    height: 44px;
  }
}
</style>
