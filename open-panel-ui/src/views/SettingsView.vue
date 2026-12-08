<script setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useTheme } from 'vuetify'
import { api, getToken, setToken } from '../lib/api'
import { appUrl } from '../lib/paths'
import { applySiteTheme } from '../lib/theme'
import { appState } from '../stores/app'
import AboutSettings from './settings/AboutSettings.vue'
import AppearanceSettings from './settings/AppearanceSettings.vue'
import ContentSettings from './settings/ContentSettings.vue'
import DataSettings from './settings/DataSettings.vue'
import DockerSettings from './settings/DockerSettings.vue'
import SecuritySettings from './settings/SecuritySettings.vue'

const router = useRouter()
const theme = useTheme()
const tab = ref('appearance')
const config = ref(null)
const loading = ref(true)
const saving = ref(false)
const message = ref('')
const error = ref('')
const dockerAvailable = ref(false)
const auroraEl = ref(null)

// 交互式极光背景：阻尼缓动追踪鼠标并动态流转渐变色相
let targetX = 50
let targetY = 22
let currentX = 50
let currentY = 22
let auroraFrame = 0

function updateAuroraVars() {
  const el = auroraEl.value
  if (!el) return
  const hueA = Math.round(192 + (currentX / 100) * 118)
  const hueB = Math.round((hueA + 68 + (currentY / 100) * 32) % 360)
  el.style.setProperty('--aurora-x', `${currentX.toFixed(2)}%`)
  el.style.setProperty('--aurora-y', `${currentY.toFixed(2)}%`)
  el.style.setProperty('--aurora-hue-a', String(hueA))
  el.style.setProperty('--aurora-hue-b', String(hueB))
}

function stepAurora() {
  currentX += (targetX - currentX) * 0.08
  currentY += (targetY - currentY) * 0.08
  updateAuroraVars()
  if (Math.abs(targetX - currentX) > 0.08 || Math.abs(targetY - currentY) > 0.08) {
    auroraFrame = requestAnimationFrame(stepAurora)
  } else {
    auroraFrame = 0
  }
}

function handleAuroraPointerMove(event) {
  if (!window.innerWidth || !window.innerHeight) return
  targetX = Math.min(100, Math.max(0, (event.clientX / window.innerWidth) * 100))
  targetY = Math.min(100, Math.max(0, (event.clientY / window.innerHeight) * 100))
  if (!auroraFrame) {
    auroraFrame = requestAnimationFrame(stepAurora)
  }
}

onBeforeUnmount(() => {
  if (auroraFrame) cancelAnimationFrame(auroraFrame)
})

const navItems = computed(() => {
  const items = [
    { value: 'appearance', title: '外观与主题', desc: '壁纸、排版与玻璃质感', icon: 'mdi-palette-outline', accent: '#f472b6', accentEnd: '#a78bfa' },
    { value: 'content', title: '内容与卡片', desc: '分组、卡片与搜索引擎', icon: 'mdi-view-grid-outline', accent: '#38bdf8', accentEnd: '#6366f1' }
  ]
  if (dockerAvailable.value) {
    items.push({ value: 'docker', title: 'Docker 管理', desc: '容器更新、Compose 与清理', icon: 'mdi-docker', accent: '#0ea5e9', accentEnd: '#22d3ee' })
  }
  items.push(
    { value: 'security', title: '安全与访问', desc: '账号、JWT 与访问控制', icon: 'mdi-shield-lock-outline', accent: '#10b981', accentEnd: '#34d399' },
    { value: 'data', title: '数据备份', desc: '导出与恢复完整配置', icon: 'mdi-database-outline', accent: '#f59e0b', accentEnd: '#fb923c' },
    { value: 'about', title: '关于与更新', desc: '版本信息与在线升级', icon: 'mdi-information-outline', accent: '#818cf8', accentEnd: '#38bdf8' }
  )
  return items
})

const currentNav = computed(() => navItems.value.find(item => item.value === tab.value) || navItems.value[0])

onMounted(() => {
  updateAuroraVars()
  load()
})

watch(() => [config.value?.site?.theme, config.value?.site?.themeColor], () => {
  if (config.value?.site) applySiteTheme(theme, config.value.site)
})

async function load() {
  loading.value = true
  try {
    config.value = await api('/api/admin/config')
  } catch (requestError) {
    if (!getToken()) router.replace('/login')
    else error.value = requestError.message
  } finally {
    loading.value = false
  }
}

async function save() {
  saving.value = true
  message.value = ''
  error.value = ''
  try {
    normalizeAllSort()
    config.value = await api('/api/admin/config', { method: 'PUT', body: JSON.stringify(config.value) })
    message.value = '设置已保存'
  } catch (requestError) {
    error.value = requestError.message
  } finally {
    saving.value = false
  }
}

function normalizeAllSort() {
  const groups = [...(config.value?.groups || [])].sort((left, right) => (left.sort ?? 0) - (right.sort ?? 0))
  groups.forEach((group, groupIndex) => {
    group.sort = groupIndex
    const cards = (config.value?.cards || [])
      .filter(card => card.groupId === group.id)
      .sort((left, right) => (left.sort ?? 0) - (right.sort ?? 0))
    cards.forEach((card, cardIndex) => { card.sort = cardIndex })
  })
}

function showMessage(value) {
  message.value = value
  error.value = ''
}

function showError(value) {
  error.value = value
  message.value = ''
}

function logout() {
  api('/api/auth/logout', { method: 'POST' }).catch(() => {})
  setToken('')
  appState.auth.authenticated = false
  router.replace('/')
}
</script>

<template>
  <main
    class="settings-page"
    :style="{
      '--control-accent': currentNav?.accent || '#38bdf8',
      '--control-accent-2': currentNav?.accentEnd || '#818cf8'
    }"
    @pointermove="handleAuroraPointerMove"
  >
    <div ref="auroraEl" class="settings-aurora" aria-hidden="true" />
    <header class="settings-header">
      <div class="header-inner content-width">
        <v-btn icon="mdi-arrow-left" variant="text" aria-label="返回导航页" @click="router.push('/')">
          <v-icon icon="mdi-arrow-left" />
        </v-btn>
        <img :src="appUrl('icons/icon.svg')" alt="" />
        <div class="header-title">
          <strong>Open Panel</strong>
          <span>{{ currentNav?.title || '控制台设置' }}</span>
        </div>
        <v-spacer />
        <v-btn icon="mdi-logout" variant="text" aria-label="退出登录" @click="logout">
          <v-icon icon="mdi-logout" />
          <v-tooltip activator="parent">退出登录</v-tooltip>
        </v-btn>
        <v-btn color="secondary" class="save-btn" prepend-icon="mdi-content-save-outline" :loading="saving" @click="save">
          保存更改
        </v-btn>
      </div>
    </header>

    <v-progress-linear v-if="loading" indeterminate color="secondary" />

    <div v-if="config" class="workbench content-width">
      <!-- 桌面端精致侧边栏 -->
      <aside class="settings-sidebar">
        <nav class="sidebar-nav" aria-label="设置导航">
          <button
            v-for="item in navItems"
            :key="item.value"
            type="button"
            class="sidebar-item"
            :class="{ active: tab === item.value }"
            :style="{ '--item-accent': item.accent, '--item-accent-end': item.accentEnd }"
            @click="tab = item.value"
          >
            <span class="sidebar-icon"><v-icon :icon="item.icon" size="20" /></span>
            <span class="sidebar-text">
              <strong>{{ item.title }}</strong>
              <small>{{ item.desc }}</small>
            </span>
          </button>
        </nav>
      </aside>

      <!-- 移动端紧凑横向 Tabs -->
      <div class="mobile-tabs-wrap">
        <v-tabs v-model="tab" color="primary" class="mobile-tabs" height="40" show-arrows slider-color="transparent">
          <v-tab v-for="item in navItems" :key="item.value" :value="item.value" :prepend-icon="item.icon">
            {{ item.title }}
          </v-tab>
        </v-tabs>
      </div>

      <section class="settings-main">
        <div class="section-banner">
          <div>
            <h1>{{ currentNav?.title }}</h1>
            <p>{{ currentNav?.desc }}</p>
          </div>
        </div>

        <v-alert v-if="message" type="success" variant="tonal" closable class="mb-4" @click:close="message = ''">{{ message }}</v-alert>
        <v-alert v-if="error" type="error" variant="tonal" closable class="mb-4" @click:close="error = ''">{{ error }}</v-alert>

        <div class="settings-window settings-surface">
          <div v-show="tab === 'appearance'">
            <AppearanceSettings :config="config" @message="showMessage" @error="showError" />
          </div>
          <div v-show="tab === 'content'">
            <ContentSettings :config="config" @message="showMessage" @error="showError" />
          </div>
          <div v-show="tab === 'docker'">
            <DockerSettings
              @availability-change="dockerAvailable = $event"
              @message="showMessage"
              @error="showError"
            />
          </div>
          <div v-show="tab === 'security'">
            <SecuritySettings :config="config" @error="showError" />
          </div>
          <div v-show="tab === 'data'">
            <DataSettings @imported="config = $event" @message="showMessage" @error="showError" />
          </div>
          <div v-show="tab === 'about'">
            <AboutSettings
              :config="config"
              :active="tab === 'about'"
              @message="showMessage"
              @error="showError"
            />
          </div>
        </div>
      </section>
    </div>
  </main>
</template>

<style scoped>
.settings-page {
  --control-accent: #38bdf8;
  --control-accent-2: #818cf8;
  position: relative;
  isolation: isolate;
  min-height: 100svh;
  overflow-x: clip;
  background: rgb(var(--v-theme-background));
}
.settings-aurora {
  --aurora-x: 50%;
  --aurora-y: 22%;
  --aurora-hue-a: 218;
  --aurora-hue-b: 294;
  position: fixed;
  z-index: -1;
  inset: 0;
  pointer-events: none;
  contain: strict;
  background:
    radial-gradient(660px circle at var(--aurora-x) var(--aurora-y), hsla(var(--aurora-hue-a), 90%, 62%, .28), transparent 62%),
    radial-gradient(780px circle at calc(100% - var(--aurora-x)) calc(100% - var(--aurora-y)), hsla(var(--aurora-hue-b), 84%, 60%, .22), transparent 66%),
    radial-gradient(900px circle at 50% 0%, hsla(calc(var(--aurora-hue-a) - 32), 78%, 54%, .13), transparent 70%),
    radial-gradient(rgba(var(--v-theme-on-surface), .055) 1px, transparent 1px);
  background-size: 100% 100%, 100% 100%, 100% 100%, 26px 26px;
}
.settings-header {
  position: sticky;
  z-index: 20;
  top: 0;
  border-bottom: 1px solid rgba(var(--v-theme-on-surface),.09);
  background: rgba(var(--v-theme-surface),.52);
  backdrop-filter: blur(22px) saturate(165%);
  box-shadow: 0 4px 24px rgba(0, 0, 0, .05);
}
.header-inner { display: flex; align-items: center; min-height: 68px; gap: 12px; }
.header-inner > img { width: 36px; height: 36px; border-radius: 10px; box-shadow: 0 4px 12px rgba(0,0,0,.14); }
.header-title { display: grid; line-height: 1.1; }
.header-title span { margin-top: 4px; color: rgba(var(--v-theme-on-surface),.55); font-size: .75rem; }
.save-btn {
  background: linear-gradient(135deg, var(--control-accent), var(--control-accent-2)) !important;
  color: #ffffff !important;
  box-shadow: 0 6px 22px color-mix(in srgb, var(--control-accent) 38%, transparent);
  transition: transform .18s ease, box-shadow .2s ease, filter .18s ease;
}
.save-btn:hover {
  transform: translateY(-1px);
  filter: brightness(1.06);
  box-shadow: 0 10px 28px color-mix(in srgb, var(--control-accent) 50%, transparent);
}

.workbench {
  display: grid;
  grid-template-columns: 248px minmax(0, 1fr);
  align-items: start;
  gap: 28px;
  padding-block: 26px 76px;
}
.settings-sidebar {
  position: sticky;
  top: 94px;
}
.sidebar-nav {
  display: grid;
  gap: 6px;
  padding: 10px;
  border: 1px solid rgba(var(--v-theme-on-surface), .11);
  border-radius: 18px;
  background: rgba(var(--v-theme-surface), .48);
  backdrop-filter: blur(22px) saturate(160%);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, .14), 0 10px 30px rgba(10, 16, 14, .06);
}
.sidebar-item {
  position: relative;
  display: flex;
  align-items: center;
  gap: 12px;
  width: 100%;
  padding: 11px 12px;
  border: 1px solid transparent;
  border-radius: 12px;
  background: transparent;
  color: rgb(var(--v-theme-on-surface));
  text-align: left;
  cursor: pointer;
  transition: background-color .18s ease, border-color .18s ease, transform .18s ease;
}
.sidebar-item:hover {
  background: rgba(var(--v-theme-on-surface), .05);
}
.sidebar-item.active {
  border-color: color-mix(in srgb, var(--item-accent) 42%, transparent);
  background: color-mix(in srgb, var(--item-accent) 13%, transparent);
}
.sidebar-item.active::before {
  content: '';
  position: absolute;
  left: 0;
  top: 20%;
  bottom: 20%;
  width: 3px;
  border-radius: 999px;
  background: linear-gradient(180deg, var(--item-accent), var(--item-accent-end));
  box-shadow: 0 0 10px color-mix(in srgb, var(--item-accent) 70%, transparent);
}
.sidebar-icon {
  display: grid;
  width: 36px;
  height: 36px;
  flex: 0 0 36px;
  place-items: center;
  border-radius: 10px;
  background: color-mix(in srgb, var(--item-accent) 14%, transparent);
  color: var(--item-accent);
  transition: background .2s ease, color .2s ease, transform .2s ease, box-shadow .2s ease;
}
.sidebar-item:hover .sidebar-icon {
  transform: scale(1.05);
  background: color-mix(in srgb, var(--item-accent) 22%, transparent);
}
.sidebar-item.active .sidebar-icon {
  background: linear-gradient(135deg, var(--item-accent), var(--item-accent-end));
  color: #ffffff;
  box-shadow: 0 4px 14px color-mix(in srgb, var(--item-accent) 44%, transparent);
}
.sidebar-text { display: grid; min-width: 0; gap: 2px; }
.sidebar-text strong { font-size: .88rem; font-weight: 660; }
.sidebar-text small { font-size: .72rem; color: rgba(var(--v-theme-on-surface), .52); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }

.mobile-tabs-wrap { display: none; }

.settings-main { min-width: 0; animation: panel-fade-up .35s cubic-bezier(.22, 1, .36, 1) both; }
.section-banner { margin-bottom: 18px; }
.section-banner h1 { margin: 0; font-size: 1.45rem; font-weight: 760; letter-spacing: -.015em; }
.section-banner p { margin: 4px 0 0; color: rgba(var(--v-theme-on-surface), .56); font-size: .86rem; }

.settings-window { margin-inline: 0; }
.settings-surface {
  min-width: 0;
  max-width: 100%;
  padding: 24px;
  border: 1px solid rgba(var(--v-theme-on-surface), .11);
  border-radius: 20px;
  background: rgba(var(--v-theme-surface), .48);
  backdrop-filter: blur(22px) saturate(160%);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, .14), 0 12px 34px rgba(10, 16, 14, .06);
}
.settings-window :deep(.v-window-item) { padding-inline: 0; }
.settings-window :deep(.v-card) {
  border: 1px solid rgba(var(--v-theme-on-surface), .11);
  background: rgba(var(--v-theme-surface), .52);
  backdrop-filter: blur(18px) saturate(150%);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, .12), 0 8px 28px rgba(10, 16, 14, .05);
  transition: border-color .18s ease, box-shadow .18s ease;
}
.settings-window :deep(.v-card:hover) {
  border-color: rgba(var(--v-theme-on-surface), .16);
}
/* 表单控件跟随当前分类的鲜活渐变色（不随鼠标变化） */
.settings-surface :deep(.v-selection-control--dirty .v-switch__track) {
  background: linear-gradient(135deg, var(--control-accent), var(--control-accent-2)) !important;
  opacity: .92 !important;
}
.settings-surface :deep(.v-selection-control--dirty .v-switch__thumb) {
  background: #ffffff !important;
  box-shadow: 0 2px 8px rgba(0, 0, 0, .28);
}
.settings-surface :deep(.v-slider-track__fill) {
  background: linear-gradient(90deg, var(--control-accent), var(--control-accent-2)) !important;
}
.settings-surface :deep(.v-slider-thumb__surface) {
  background: var(--control-accent) !important;
  box-shadow: 0 0 0 3px color-mix(in srgb, var(--control-accent) 28%, transparent);
}
.settings-surface :deep(.v-field--focused .v-field__outline) {
  color: var(--control-accent) !important;
}
.settings-surface :deep(.v-field--focused .v-label) {
  color: var(--control-accent) !important;
}

@media (max-width: 960px) {
  .workbench { grid-template-columns: minmax(0, 1fr); gap: 16px; padding-block: 16px 64px; }
  .settings-sidebar { display: none; }
  .mobile-tabs-wrap {
    display: block;
    min-width: 0;
    max-width: 100%;
    overflow: hidden;
    padding: 5px;
    border: 1px solid rgba(var(--v-theme-on-surface),.11);
    border-radius: 14px;
    background: rgba(var(--v-theme-surface),.5);
    backdrop-filter: blur(20px) saturate(160%);
  }
  .mobile-tabs { max-width: 100%; height: 40px; }
  .mobile-tabs :deep(.v-slide-group__content) { gap: 4px; align-items: center; }
  .mobile-tabs :deep(.v-tab) {
    height: 40px !important;
    min-height: 40px !important;
    border-radius: 9px !important;
  }
  .mobile-tabs :deep(.v-tab .v-btn__overlay),
  .mobile-tabs :deep(.v-tab .v-btn__underlay) {
    border-radius: 9px !important;
  }
  .mobile-tabs :deep(.v-tab.v-tab--selected) {
    background: color-mix(in srgb, var(--control-accent) 18%, transparent) !important;
    color: var(--control-accent) !important;
    font-weight: 660;
  }
  .mobile-tabs :deep(.v-tab__slider) { display: none; }
  .settings-surface { padding: 18px 16px; border-radius: 16px; }
  .section-banner { display: none; }
}
@media (max-width: 540px) {
  .header-title { display: none; }
}
</style>
