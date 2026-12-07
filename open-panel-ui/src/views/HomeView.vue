<script setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useTheme } from 'vuetify'
import CardEditorDialog from '../components/CardEditorDialog.vue'
import CardGroup from '../components/CardGroup.vue'
import CornerControls from '../components/CornerControls.vue'
import SearchBar from '../components/SearchBar.vue'
import { api } from '../lib/api'
import { appUrl } from '../lib/paths'
import { applySiteTheme } from '../lib/theme'
import { appState, loadAuth, loadPanel, loadStatuses } from '../stores/app'

const router = useRouter()
const theme = useTheme()
const now = ref(new Date())
const wallpaperIndex = ref(0)
const editing = ref(false)
const editLoading = ref(false)
const saving = ref(false)
const editConfig = ref(null)
const editorOpen = ref(false)
const editorCard = ref(null)
const quickEditConfig = ref(null)
const quickEditLoading = ref(false)
const originalGroupId = ref('')
const draggedCardId = ref('')
const activeGroupTab = ref('__all__')
const pendingRemoval = ref(null)
const notice = ref('')
const editError = ref('')
let clockTimer
let wallpaperTimer
let quickEditConfigRequest = null
let editorLoadGeneration = 0

const panel = computed(() => editing.value ? editConfig.value : appState.panel)
const coverMode = computed(() => panel.value?.page?.mode === 'cover')
const wallpapers = computed(() => (panel.value?.page?.cover?.wallpapers?.filter(Boolean) || []).map(appUrl))
const wallpaper = computed(() => wallpapers.value[wallpaperIndex.value] || appUrl(panel.value?.site?.background || ''))
const listBackground = computed(() => appUrl(panel.value?.site?.background || '') || wallpaper.value)
const pageBackground = computed(() => coverMode.value ? wallpaper.value : listBackground.value)
const groups = computed(() => [...(panel.value?.groups || [])].sort((left, right) => (left.sort ?? 0) - (right.sort ?? 0)))
const coverGroupId = computed(() => coverMode.value ? panel.value?.page?.cover?.groupIds?.[0] || '' : '')
const coverGroup = computed(() => groups.value.find(group => group.id === coverGroupId.value))
const bodyGroups = computed(() => groups.value.filter(group => group.id !== coverGroupId.value))
const navigationGroups = computed(() => coverMode.value ? bodyGroups.value : groups.value)
const groupLayout = computed(() => panel.value?.page?.groupLayout || 'sections')
const tabsShowAll = computed(() => panel.value?.page?.tabsShowAll !== false)
const surfaceStyle = computed(() => {
  const transparency = Math.min(0.9, Math.max(0, Number(panel.value?.page?.surfaceTransparency ?? 0.28)))
  const radius = Math.min(32, Math.max(0, Number(panel.value?.page?.surfaceRadius ?? 8)))
  return { '--surface-opacity': 1 - transparency, '--surface-radius': `${radius}px` }
})
const renderedGroups = computed(() => {
  if (groupLayout.value !== 'tabs' || (tabsShowAll.value && activeGroupTab.value === '__all__')) return navigationGroups.value
  return navigationGroups.value.filter(group => group.id === activeGroupTab.value)
})
const timeText = computed(() => {
  const withSeconds = panel.value?.page?.banner?.showSeconds
  return new Intl.DateTimeFormat('zh-CN', { hour: '2-digit', minute: '2-digit', second: withSeconds ? '2-digit' : undefined, hour12: false }).format(now.value)
})
const dateText = computed(() => `${now.value.getMonth() + 1}-${now.value.getDate()}`)
const weekdayText = computed(() => new Intl.DateTimeFormat('zh-CN', {
  weekday: 'long'
}).format(now.value))
const greetingText = computed(() => {
  const hour = now.value.getHours()
  if (hour < 6) return '夜深了'
  if (hour < 11) return '早上好'
  if (hour < 14) return '中午好'
  if (hour < 18) return '下午好'
  return '晚上好'
})
const totalCardCount = computed(() => (panel.value?.cards || []).filter(card => card.enabled !== false).length)
const networkLabel = computed(() => {
  if (appState.network === 'internal') return '内网模式'
  if (appState.network === 'external') return '公网模式'
  return '智能路由'
})

function cardsFor(group) {
  return (panel.value?.cards || [])
    .filter(card => card.groupId === group.id)
    .sort((left, right) => (left.sort ?? 0) - (right.sort ?? 0))
}

function uuid() {
  if (typeof globalThis.crypto?.randomUUID === 'function') return globalThis.crypto.randomUUID()
  const bytes = new Uint8Array(16)
  if (typeof globalThis.crypto?.getRandomValues === 'function') globalThis.crypto.getRandomValues(bytes)
  else for (let index = 0; index < bytes.length; index++) bytes[index] = Math.floor(Math.random() * 256)
  bytes[6] = (bytes[6] & 0x0f) | 0x40
  bytes[8] = (bytes[8] & 0x3f) | 0x80
  const hex = Array.from(bytes, value => value.toString(16).padStart(2, '0'))
  return `${hex.slice(0, 4).join('')}-${hex.slice(4, 6).join('')}-${hex.slice(6, 8).join('')}-${hex.slice(8, 10).join('')}-${hex.slice(10).join('')}`
}

function fetchQuickEditConfig() {
  if (quickEditConfig.value) return Promise.resolve(quickEditConfig.value)
  if (quickEditConfigRequest) return quickEditConfigRequest
  const request = api('/api/admin/config')
    .then(config => {
      quickEditConfig.value = config
      return config
    })
    .finally(() => {
      if (quickEditConfigRequest === request) quickEditConfigRequest = null
    })
  quickEditConfigRequest = request
  return request
}

function preloadQuickEditConfig() {
  fetchQuickEditConfig().catch(() => {})
}

async function startEditing() {
  editLoading.value = true
  editError.value = ''
  try {
    editConfig.value = await api('/api/admin/config')
    editing.value = true
    return true
  } catch (error) {
    editError.value = error.message
    return false
  } finally {
    editLoading.value = false
  }
}

function cancelEditing() {
  editing.value = false
  editConfig.value = null
  editorOpen.value = false
  quickEditConfig.value = null
  pendingRemoval.value = null
  draggedCardId.value = ''
}

async function saveEditing() {
  saving.value = true
  editError.value = ''
  try {
    normalizeAllCardSort()
    await api('/api/admin/config', { method: 'PUT', body: JSON.stringify(editConfig.value) })
    quickEditConfig.value = JSON.parse(JSON.stringify(editConfig.value))
    editing.value = false
    editConfig.value = null
    await loadPanel()
    loadStatuses()
    notice.value = '首页卡片已保存'
  } catch (error) {
    editError.value = error.message
  } finally {
    saving.value = false
  }
}

function newCard(groupId) {
  editorLoadGeneration++
  quickEditLoading.value = false
  if (!editing.value) preloadQuickEditConfig()
  const targetCards = editing.value
    ? editConfig.value.cards
    : quickEditConfig.value?.cards || appState.panel?.cards || []
  originalGroupId.value = ''
  editorCard.value = {
    id: uuid(), groupId, type: 'custom', title: '新卡片', remark: '', icon: 'mdi-web', iconUrl: '', iconFrameless: false, enabled: true,
    sort: targetCards.filter(card => card.groupId === groupId).length, openTarget: 'new',
    custom: { internalUrl: '', externalUrl: '' },
    system: { metric: 'overview', storagePath: '.' },
    service: { serviceType: 'generic', internalUrl: '', externalUrl: '', statusUrl: '', token: '' },
    docker: { containerId: '', internalUrl: '', externalUrl: '' }
  }
  editorOpen.value = true
}

function editCard(card) {
  const generation = ++editorLoadGeneration
  const cachedCard = !editing.value
    ? quickEditConfig.value?.cards.find(item => item.id === card.id)
    : null
  if (cachedCard) card = cachedCard
  originalGroupId.value = card.groupId
  editorCard.value = JSON.parse(JSON.stringify(card))
  editorOpen.value = true
  if (editing.value || cachedCard) {
    quickEditLoading.value = false
    return
  }
  quickEditLoading.value = true
  fetchQuickEditConfig()
    .then(config => {
      if (generation !== editorLoadGeneration || !editorOpen.value) return
      const adminCard = config.cards.find(item => item.id === card.id)
      if (adminCard) editorCard.value = JSON.parse(JSON.stringify(adminCard))
    })
    .catch(error => {
      if (generation !== editorLoadGeneration) return
      editorOpen.value = false
      editError.value = error.message
    })
    .finally(() => {
      if (generation === editorLoadGeneration) quickEditLoading.value = false
    })
}

async function commitCard(card) {
  if (!editing.value) {
    saving.value = true
    editError.value = ''
    try {
      const config = await fetchQuickEditConfig()
      const cards = config.cards
      const index = cards.findIndex(item => item.id === card.id)
      if (originalGroupId.value && originalGroupId.value !== card.groupId) {
        card.sort = cards.filter(item => item.groupId === card.groupId && item.id !== card.id).length
      }
      if (index >= 0) cards.splice(index, 1, card)
      else cards.push(card)
      normalizeConfigCardSort(config, originalGroupId.value)
      normalizeConfigCardSort(config, card.groupId)
      await api('/api/admin/config', { method: 'PUT', body: JSON.stringify(config) })
      quickEditConfig.value = config
      await loadPanel()
      loadStatuses()
      notice.value = '卡片已保存'
    } catch (error) {
      editError.value = error.message
    } finally {
      saving.value = false
    }
    return
  }
  const cards = editConfig.value.cards
  const index = cards.findIndex(item => item.id === card.id)
  if (originalGroupId.value && originalGroupId.value !== card.groupId) {
    card.sort = cardsFor({ id: card.groupId }).filter(item => item.id !== card.id).length
  }
  if (index >= 0) cards.splice(index, 1, card)
  else cards.push(card)
  if (originalGroupId.value) normalizeCardSort(originalGroupId.value)
  normalizeCardSort(card.groupId)
  editorCard.value = null
}

function requestRemoveCard(card) {
  if (!editing.value) {
    preloadQuickEditConfig()
    card = quickEditConfig.value?.cards.find(item => item.id === card.id) || card
  }
  pendingRemoval.value = card
}

async function removeCard() {
  const card = pendingRemoval.value
  if (!card) return
  if (!editing.value) {
    saving.value = true
    editError.value = ''
    try {
      const config = await fetchQuickEditConfig()
      config.cards = config.cards.filter(item => item.id !== card.id)
      normalizeConfigCardSort(config, card.groupId)
      pendingRemoval.value = null
      await api('/api/admin/config', { method: 'PUT', body: JSON.stringify(config) })
      quickEditConfig.value = config
      await loadPanel()
      loadStatuses()
      notice.value = '卡片已删除'
    } catch (error) {
      editError.value = error.message
    } finally {
      saving.value = false
    }
    return
  }
  editConfig.value.cards = editConfig.value.cards.filter(item => item.id !== card.id)
  normalizeCardSort(card.groupId)
  pendingRemoval.value = null
}

function normalizeCardSort(groupId) {
  cardsFor({ id: groupId }).forEach((card, index) => { card.sort = index })
}

function normalizeConfigCardSort(config, groupId) {
  if (!groupId) return
  config.cards
    .filter(card => card.groupId === groupId)
    .sort((left, right) => (left.sort ?? 0) - (right.sort ?? 0))
    .forEach((card, index) => { card.sort = index })
}

function normalizeAllCardSort() {
  groups.value.forEach(group => normalizeCardSort(group.id))
}

function moveCard({ card, direction }) {
  const ordered = cardsFor({ id: card.groupId })
  const index = ordered.findIndex(item => item.id === card.id)
  const target = index + direction
  if (index < 0 || target < 0 || target >= ordered.length) return
  ;[ordered[index], ordered[target]] = [ordered[target], ordered[index]]
  ordered.forEach((item, sort) => { item.sort = sort })
}

function startCardDrag(card) {
  draggedCardId.value = card.id
}

function dropCard({ groupId, cardId, position = 'before' }) {
  const dragged = editConfig.value?.cards.find(card => card.id === draggedCardId.value)
  if (!dragged || dragged.id === cardId) return endCardDrag()
  const sourceGroupId = dragged.groupId
  const ordered = cardsFor({ id: groupId }).filter(card => card.id !== dragged.id)
  const targetIndex = ordered.findIndex(card => card.id === cardId)
  dragged.groupId = groupId
  const insertAt = targetIndex < 0 ? ordered.length : targetIndex + (position === 'after' ? 1 : 0)
  ordered.splice(insertAt, 0, dragged)
  ordered.forEach((card, index) => { card.sort = index })
  if (sourceGroupId !== groupId) normalizeCardSort(sourceGroupId)
  endCardDrag()
}

function dropCardIntoGroup(groupId) {
  const dragged = editConfig.value?.cards.find(card => card.id === draggedCardId.value)
  if (!dragged) return
  const sourceGroupId = dragged.groupId
  const ordered = cardsFor({ id: groupId }).filter(card => card.id !== dragged.id)
  dragged.groupId = groupId
  ordered.push(dragged)
  ordered.forEach((card, index) => { card.sort = index })
  if (sourceGroupId !== groupId) normalizeCardSort(sourceGroupId)
  endCardDrag()
}

function endCardDrag() {
  draggedCardId.value = ''
}

function scrollToNavigation() {
  document.getElementById('navigation')?.scrollIntoView({ behavior: 'smooth', block: 'start' })
}

function applyTheme() {
  applySiteTheme(theme, panel.value?.site)
}

function startWallpaperRotation() {
  clearInterval(wallpaperTimer)
  if (wallpapers.value.length < 2) return
  wallpaperTimer = setInterval(() => {
    wallpaperIndex.value = (wallpaperIndex.value + 1) % wallpapers.value.length
  }, Math.max(5, panel.value.page.cover.intervalSeconds || 30) * 1000)
}

onMounted(async () => {
  clockTimer = setInterval(() => { now.value = new Date() }, 1000)
  try {
    const auth = await loadAuth()
    if (!auth.anonymousAccess && !auth.authenticated) return router.replace('/login')
    await loadPanel()
    if (auth.authenticated) preloadQuickEditConfig()
    applyTheme()
    startWallpaperRotation()
    loadStatuses()
  } catch (error) {
    appState.error = error.message
  }
})
watch(panel, () => { if (panel.value) { applyTheme(); startWallpaperRotation() } })
watch([navigationGroups, tabsShowAll], ([value, showAll]) => {
  const currentExists = value.some(group => group.id === activeGroupTab.value)
  if (showAll) {
    if (activeGroupTab.value !== '__all__' && !currentExists) activeGroupTab.value = '__all__'
  } else if (activeGroupTab.value === '__all__' || !currentExists) {
    activeGroupTab.value = value[0]?.id || ''
  }
}, { immediate: true })
onBeforeUnmount(() => {
  clearInterval(clockTimer)
  clearInterval(wallpaperTimer)
})
</script>

<template>
  <main
    class="page-shell"
    :class="{ 'wallpaper-page': panel }"
    :style="panel ? { '--wallpaper': `url(${pageBackground})`, '--overlay': panel.site.backgroundOverlay, ...surfaceStyle } : undefined"
  >
    <v-progress-linear v-if="appState.loading" indeterminate color="secondary" class="loading" />
    <CornerControls
      v-if="panel"
      :hover-only="panel.site.cornerControlsHoverOnly"
      :on-cover="coverMode"
      :editing="editing"
      :edit-loading="editLoading"
      :saving="saving"
      @edit="startEditing"
      @save="saveEditing"
      @cancel="cancelEditing"
    />

    <section v-if="panel && coverMode" class="cover-panel" :style="{ '--wallpaper': `url(${wallpaper})`, '--overlay': panel.site.backgroundOverlay }">
      <div class="cover-content content-width">
        <div v-if="panel.page.banner.visible" class="banner">
          <div class="hero-pill">
            <span class="hero-pill-dot" aria-hidden="true" />
            <span>{{ greetingText }}</span>
            <span class="hero-pill-sep">·</span>
            <span>{{ totalCardCount }} 项服务</span>
            <span class="hero-pill-sep">·</span>
            <span>{{ networkLabel }}</span>
          </div>
          <div class="banner-main">
            <h1 v-if="panel.page.banner.showTitle">{{ panel.page.banner.title }}</h1>
            <span
              v-if="panel.page.banner.showTitle && (panel.page.banner.showTime || panel.page.banner.showDate || panel.page.banner.showWeekday)"
              class="banner-divider"
              aria-hidden="true"
            />
            <div v-if="panel.page.banner.showTime || panel.page.banner.showDate || panel.page.banner.showWeekday" class="banner-clock">
              <time v-if="panel.page.banner.showTime">{{ timeText }}</time>
              <div v-if="panel.page.banner.showDate || panel.page.banner.showWeekday" class="banner-date">
                <span v-if="panel.page.banner.showDate">{{ dateText }}</span>
                <span v-if="panel.page.banner.showWeekday">{{ weekdayText }}</span>
              </div>
            </div>
          </div>
          <p v-if="panel.page.banner.showQuote" class="banner-quote">{{ panel.page.banner.quote }}</p>
        </div>
        <SearchBar v-if="panel.page.searchVisible !== false" :engines="panel.searchEngines" glass />
        <div v-if="coverGroup" class="cover-groups">
          <CardGroup
            :group="coverGroup"
            :cards="cardsFor(coverGroup)"
            :statuses="appState.statuses"
            :editing="editing"
            :dragged-card-id="draggedCardId"
            cover
            hide-header
            centered
            @add-card="newCard"
            @edit-card="editCard"
            @remove-card="requestRemoveCard"
            @move-card="moveCard"
            @drag-start="startCardDrag"
            @drag-end="endCardDrag"
            @drop-card="dropCard"
            @drop-group="dropCardIntoGroup"
          />
        </div>
      </div>
      <button type="button" class="scroll-hint" aria-label="查看导航" @click="scrollToNavigation">
        <v-icon icon="mdi-chevron-down" />
      </button>
    </section>

    <section v-if="panel" id="navigation" class="navigation-band" :class="{ 'list-mode': !coverMode }">
      <div class="content-width">
        <header v-if="!coverMode" class="list-header">
          <div class="brand-lockup" :class="{ subtle: panel.page.banner.visible && panel.page.banner.showTitle }">
            <img :src="appUrl(panel.site.icon || 'icons/icon.svg')" alt="" />
            <strong>{{ panel.site.title }}</strong>
          </div>
          <div v-if="panel.page.banner.visible" class="banner list-banner">
            <div class="hero-pill">
              <span class="hero-pill-dot" aria-hidden="true" />
              <span>{{ greetingText }}</span>
              <span class="hero-pill-sep">·</span>
              <span>{{ totalCardCount }} 项服务</span>
              <span class="hero-pill-sep">·</span>
              <span>{{ networkLabel }}</span>
            </div>
            <div class="banner-main">
              <h1 v-if="panel.page.banner.showTitle">{{ panel.page.banner.title }}</h1>
              <span
                v-if="panel.page.banner.showTitle && (panel.page.banner.showTime || panel.page.banner.showDate || panel.page.banner.showWeekday)"
                class="banner-divider"
                aria-hidden="true"
              />
              <div v-if="panel.page.banner.showTime || panel.page.banner.showDate || panel.page.banner.showWeekday" class="banner-clock">
                <time v-if="panel.page.banner.showTime">{{ timeText }}</time>
                <div v-if="panel.page.banner.showDate || panel.page.banner.showWeekday" class="banner-date">
                  <span v-if="panel.page.banner.showDate">{{ dateText }}</span>
                  <span v-if="panel.page.banner.showWeekday">{{ weekdayText }}</span>
                </div>
              </div>
            </div>
            <p v-if="panel.page.banner.showQuote" class="banner-quote">{{ panel.page.banner.quote }}</p>
          </div>
          <SearchBar v-if="panel.page.searchVisible !== false" :engines="panel.searchEngines" />
        </header>
        <div v-if="groupLayout === 'tabs' && navigationGroups.length" class="group-tabs-dock">
          <v-tabs
            v-model="activeGroupTab"
            class="group-tabs"
            height="38"
            show-arrows
            slider-color="transparent"
          >
            <v-tab v-if="tabsShowAll" value="__all__" rounded="pill" prepend-icon="mdi-view-grid-outline">
              <span>全部</span>
              <span class="tab-count">{{ totalCardCount }}</span>
            </v-tab>
            <v-tab v-for="group in navigationGroups" :key="group.id" :value="group.id" rounded="pill" :prepend-icon="group.icon">
              <span>{{ group.title }}</span>
              <span class="tab-count">{{ cardsFor(group).length }}</span>
            </v-tab>
          </v-tabs>
        </div>
        <CardGroup
          v-for="group in renderedGroups"
          :key="group.id"
          :group="group"
          :cards="cardsFor(group)"
          :statuses="appState.statuses"
          :editing="editing"
          :dragged-card-id="draggedCardId"
          :hide-header="groupLayout === 'tabs' && activeGroupTab !== '__all__'"
          @add-card="newCard"
          @edit-card="editCard"
          @remove-card="requestRemoveCard"
          @move-card="moveCard"
          @drag-start="startCardDrag"
          @drag-end="endCardDrag"
          @drop-card="dropCard"
          @drop-group="dropCardIntoGroup"
        />
        <div v-if="!navigationGroups.length" class="empty-state">
          <v-icon icon="mdi-view-grid-plus-outline" size="34" />
          <p>暂无导航分组</p>
        </div>
      </div>
    </section>

    <footer v-if="panel?.page?.footer?.visible" class="footer">
      <div v-for="(line, index) in panel.page.footer.lines.slice(0, 4)" :key="index">{{ line }}</div>
    </footer>

    <div v-if="appState.error" class="error-state">
      <v-icon icon="mdi-lan-disconnect" size="36" />
      <strong>无法载入导航页</strong>
      <span>{{ appState.error }}</span>
      <v-btn color="secondary" @click="loadPanel">重试</v-btn>
    </div>

    <CardEditorDialog v-model="editorOpen" :card="editorCard" :groups="groups" :loading="quickEditLoading" @save="commitCard" />

    <v-dialog :model-value="Boolean(pendingRemoval)" max-width="420" @update:model-value="value => { if (!value) pendingRemoval = null }">
      <v-card>
        <v-card-title>删除卡片</v-card-title>
        <v-card-text>确定删除“{{ pendingRemoval?.title }}”吗？</v-card-text>
        <v-card-actions>
          <v-spacer />
          <v-btn @click="pendingRemoval = null">取消</v-btn>
          <v-btn color="error" @click="removeCard">删除</v-btn>
        </v-card-actions>
      </v-card>
    </v-dialog>

    <v-snackbar :model-value="Boolean(notice)" color="success" timeout="2600" @update:model-value="value => { if (!value) notice = '' }">{{ notice }}</v-snackbar>
    <v-snackbar :model-value="Boolean(editError)" color="error" timeout="4200" @update:model-value="value => { if (!value) editError = '' }">{{ editError }}</v-snackbar>
  </main>
</template>

<style scoped>
.page-shell { display: flex; flex-direction: column; }
.loading { position: fixed; z-index: 100; top: 0; }
.cover-panel { position: relative; min-height: 100svh; display: flex; align-items: center; overflow: hidden; color: rgb(var(--v-theme-surface)); background: transparent; }
.cover-content { position: relative; z-index: 1; display: grid; gap: 30px; padding-block: 88px 84px; animation: panel-fade-up .55s cubic-bezier(.22, 1, .36, 1) both; }
.banner { display: grid; justify-items: center; gap: 18px; max-width: 100%; text-align: center; text-shadow: 0 2px 12px rgba(var(--v-theme-on-surface), .24); }
.hero-pill {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 5px 14px;
  border: 1px solid rgba(var(--v-theme-on-surface), .14);
  border-radius: 999px;
  background: rgba(var(--v-theme-surface), .58);
  color: rgb(var(--v-theme-on-surface));
  font-size: .8rem;
  font-weight: 560;
  letter-spacing: .02em;
  backdrop-filter: blur(16px) saturate(155%);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, .24), 0 8px 24px rgba(0, 0, 0, .14);
  text-shadow: none;
}
.hero-pill-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: #34d399;
  box-shadow: 0 0 10px rgba(52, 211, 153, .85);
}
.hero-pill-sep { opacity: .42; }
.banner-main { display: flex; max-width: 100%; align-items: center; justify-content: center; }
.banner h1 {
  max-width: 720px;
  margin: 0;
  overflow-wrap: anywhere;
  color: rgba(var(--v-theme-surface), .84);
  font-size: 5.5rem;
  line-height: .94;
  font-weight: 780;
  letter-spacing: -.025em;
  -webkit-text-stroke: 1px rgba(var(--v-theme-on-surface), .28);
  paint-order: stroke fill;
  text-shadow: 0 0 1px rgba(var(--v-theme-on-surface), .3), 0 2px 12px rgba(var(--v-theme-on-surface), .2);
}
.banner-divider {
  width: 2px;
  height: 64px;
  flex: 0 0 2px;
  margin-inline: 30px;
  border-radius: 999px;
  background: linear-gradient(180deg, transparent, rgba(var(--v-theme-surface), .62) 25%, rgba(var(--v-theme-surface), .62) 75%, transparent);
  box-shadow: 0 0 12px rgba(var(--v-theme-on-surface), .16);
}
.banner-clock { display: grid; flex: 0 0 auto; justify-items: center; gap: 10px; }
.banner time {
  display: block;
  color: rgba(var(--v-theme-surface), .84);
  font-size: 3.45rem;
  line-height: .9;
  font-weight: 720;
  font-variant-numeric: tabular-nums;
  letter-spacing: -.02em;
  -webkit-text-stroke: .85px rgba(var(--v-theme-on-surface), .28);
  paint-order: stroke fill;
  text-shadow: 0 0 1px rgba(var(--v-theme-on-surface), .3), 0 2px 12px rgba(var(--v-theme-on-surface), .2);
}
.banner-date {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 4px 13px;
  border: 1px solid rgba(var(--v-theme-on-surface), .14);
  border-radius: 999px;
  background: rgba(var(--v-theme-surface), .58);
  color: rgb(var(--v-theme-on-surface));
  font-size: .96rem;
  line-height: 1.25;
  font-weight: 600;
  backdrop-filter: blur(14px) saturate(150%);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, .24);
  text-shadow: none;
}
.banner-quote {
  max-width: 58ch;
  margin: 0;
  color: rgba(var(--v-theme-surface), .76);
  font-size: .98rem;
  font-weight: 500;
  line-height: 1.6;
  letter-spacing: .02em;
  -webkit-text-stroke: .35px rgba(var(--v-theme-on-surface), .24);
  paint-order: stroke fill;
  text-shadow: 0 0 1px rgba(var(--v-theme-on-surface), .34), 0 1px 10px rgba(var(--v-theme-on-surface), .26);
}
.cover-groups { max-height: 320px; overflow: auto; scrollbar-width: thin; }
.scroll-hint {
  position: absolute;
  z-index: 2;
  bottom: 18px;
  left: 50%;
  display: grid;
  width: 44px;
  height: 44px;
  padding: 0;
  border: 1px solid rgba(var(--v-theme-on-surface), .16);
  border-radius: 999px;
  place-items: center;
  background: rgba(var(--v-theme-surface), .56);
  color: rgb(var(--v-theme-on-surface));
  backdrop-filter: blur(14px) saturate(150%);
  cursor: pointer;
  transform: translateX(-50%);
  opacity: .68;
  animation: scroll-hint-float 2.6s ease-in-out infinite;
  transition: opacity .2s ease, background-color .2s ease, border-color .2s ease;
}
.scroll-hint:focus-visible, .scroll-hint:hover {
  opacity: 1;
  border-color: rgba(var(--v-theme-on-surface), .3);
  background: rgba(var(--v-theme-surface), .82);
}
@keyframes scroll-hint-float {
  0%, 100% { transform: translateX(-50%) translateY(0); }
  50% { transform: translateX(-50%) translateY(5px); }
}
.navigation-band { min-height: 340px; padding-block: 28px 54px; background: rgb(var(--v-theme-background)); }
.navigation-band.list-mode { min-height: 0; flex: 1 0 auto; padding: 24px 0 0; }
.page-shell.wallpaper-page { position: relative; isolation: isolate; background: transparent; color: white; }
.page-shell.wallpaper-page::before {
  content: '';
  position: fixed;
  z-index: -1;
  inset: 0;
  background-image:
    linear-gradient(rgba(8,12,14,var(--overlay)), rgba(8,12,14,var(--overlay))),
    var(--wallpaper);
  background-position: center;
  background-size: cover;
  pointer-events: none;
  transform: translateZ(0);
}
.wallpaper-page .navigation-band { background: transparent; }
.wallpaper-page .brand-lockup, .wallpaper-page .list-banner { text-shadow: 0 2px 16px rgba(0,0,0,.46); }
.wallpaper-page .list-banner p { color: rgba(255,255,255,.82); }
.wallpaper-page .footer {
  border-top: 0;
  background: linear-gradient(180deg, transparent 0%, rgba(8, 12, 14, .52) 100%);
  color: rgba(255,255,255,.72);
  text-shadow: 0 1px 6px rgba(0,0,0,.55);
  backdrop-filter: none;
}
.list-header { display: grid; gap: 22px; padding-block: 14px 28px; animation: panel-fade-up .45s cubic-bezier(.22, 1, .36, 1) both; }
.brand-lockup { display: flex; align-items: center; gap: 10px; font-size: 1rem; transition: opacity .2s ease; }
.brand-lockup.subtle { opacity: .82; }
.brand-lockup.subtle:hover { opacity: 1; }
.brand-lockup img { width: 32px; height: 32px; border-radius: 9px; box-shadow: 0 4px 14px rgba(0,0,0,.22); }
.list-banner { gap: 14px; }
.list-banner h1 { max-width: 520px; font-size: 3.6rem; }
.list-banner .banner-divider { height: 46px; margin-inline: 22px; }
.list-banner time { font-size: 2.5rem; }
.list-banner .banner-date { font-size: .88rem; }
.list-banner .banner-quote { color: rgba(255,255,255,.82); }
.group-tabs-dock {
  display: inline-flex;
  max-width: 100%;
  margin: 12px 0 14px;
  padding: 5px;
  border: 1px solid rgba(255,255,255,.18);
  border-radius: 999px;
  background: rgba(14, 20, 24, .52);
  backdrop-filter: blur(20px) saturate(165%);
  box-shadow: inset 0 1px 0 rgba(255,255,255,.14), 0 10px 30px rgba(0,0,0,.18);
}
.group-tabs { max-width: 100%; height: 38px; }
.group-tabs :deep(.v-slide-group__content) { gap: 4px; align-items: center; }
.group-tabs :deep(.v-tab) {
  min-width: auto;
  height: 38px !important;
  min-height: 38px !important;
  padding-inline: 15px;
  border: 0;
  border-radius: 999px !important;
  background: transparent;
  color: rgba(255,255,255,.78);
  text-shadow: none;
  transition: background-color .18s ease, color .18s ease, transform .18s ease;
}
.group-tabs :deep(.v-tab .v-btn__overlay),
.group-tabs :deep(.v-tab .v-btn__underlay) {
  border-radius: 999px !important;
}
.group-tabs :deep(.v-tab:hover) {
  background: rgba(255,255,255,.12);
  color: #fff;
}
.group-tabs :deep(.v-tab.v-tab--selected) {
  background: rgba(255,255,255,.94) !important;
  color: #141b18 !important;
  font-weight: 680;
  box-shadow: 0 4px 16px rgba(0,0,0,.22);
}
.group-tabs :deep(.v-tab.v-tab--selected .tab-count) {
  background: rgba(20, 27, 24, .12);
  color: #141b18;
}
.tab-count {
  margin-left: 6px;
  padding: 1px 7px;
  border-radius: 999px;
  background: rgba(128, 128, 128, .22);
  font-size: .7rem;
  font-weight: 650;
  line-height: 1.4;
}
.group-tabs :deep(.v-tab__slider) { display: none; }
.footer { padding: 22px 20px; border-top: 1px solid rgba(var(--v-theme-on-surface), .08); background: rgb(var(--v-theme-background)); color: rgba(var(--v-theme-on-surface), .56); text-align: center; font-size: .78rem; line-height: 1.7; }
.empty-state, .error-state { display: grid; place-items: center; gap: 10px; min-height: 260px; color: rgba(var(--v-theme-on-surface), .58); text-align: center; }
.error-state { position: fixed; z-index: 20; inset: 0; background: rgb(var(--v-theme-background)); }
.error-state strong { color: rgb(var(--v-theme-on-surface)); }
@media (max-width: 600px) {
  .cover-content { gap: 22px; padding-block: 76px 68px; }
  .cover-groups { max-height: 280px; }
  .banner { gap: 14px; }
  .banner-main { flex-direction: column; gap: 12px; }
  .banner h1, .list-banner h1 { max-width: min(100%, 12ch); font-size: 2.85rem; line-height: 1; }
  .banner-divider, .list-banner .banner-divider { width: 72px; height: 1px; flex-basis: 1px; margin: 0; background: linear-gradient(90deg, transparent, rgba(var(--v-theme-surface), .62), transparent); }
  .banner time, .list-banner time { font-size: 2.55rem; }
  .banner-date, .list-banner .banner-date { font-size: .86rem; }
  .banner-quote { max-width: 30ch; font-size: .9rem; }
}
</style>
