<script>
import { reactive } from 'vue'

const touchPreview = reactive({
  active: false,
  groupId: '',
  cardId: '',
  position: 'before',
  atEnd: false
})

function resetTouchPreview() {
  touchPreview.active = false
  touchPreview.groupId = ''
  touchPreview.cardId = ''
  touchPreview.position = 'before'
  touchPreview.atEnd = false
}
</script>

<script setup>
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { api } from '../lib/api'
import { appUrl } from '../lib/paths'
import { appState } from '../stores/app'

const props = defineProps({
  group: Object,
  cards: Array,
  statuses: Object,
  cover: Boolean,
  hideHeader: Boolean,
  centered: Boolean,
  editing: Boolean,
  draggedCardId: String
})
const emit = defineEmits(['add-card', 'edit-card', 'remove-card', 'move-card', 'drag-start', 'drag-end', 'drop-card', 'drop-group'])
const dockerActionLoading = ref({})
const actionError = ref('')
const contextNotice = ref('')
const contextMenuOpen = ref(false)
const contextMenuCard = ref(null)
const contextMenuTarget = ref([0, 0])
const dropTargetCardId = ref('')
const dropPosition = ref('before')
const dropPreviewAtEnd = ref(false)

const isEndPlaceholder = computed(() =>
  dropPreviewAtEnd.value || (touchPreview.active && touchPreview.groupId === props.group.id && touchPreview.atEnd)
)

function isBeforePlaceholder(cardId) {
  return (dropTargetCardId.value === cardId && dropPosition.value === 'before') ||
    (touchPreview.active && touchPreview.groupId === props.group.id && touchPreview.cardId === cardId && touchPreview.position === 'before')
}

function isAfterPlaceholder(cardId) {
  return (dropTargetCardId.value === cardId && dropPosition.value === 'after') ||
    (touchPreview.active && touchPreview.groupId === props.group.id && touchPreview.cardId === cardId && touchPreview.position === 'after')
}

// --- 触控长按弹出卡片菜单（非编辑模式，适配 iOS/Android 触屏设备） ---
const LONG_PRESS_DELAY = 480
const LONG_PRESS_MOVE_THRESHOLD = 10
let longPressTimer = null
let longPressState = null
let suppressClickUntil = 0
let lastLongPressAt = 0

function clearLongPressMenu() {
  if (longPressTimer) {
    clearTimeout(longPressTimer)
    longPressTimer = null
  }
  window.removeEventListener('touchmove', onLongPressTouchMove)
  window.removeEventListener('touchend', onLongPressTouchEnd)
  window.removeEventListener('touchcancel', onLongPressTouchEnd)
  window.removeEventListener('scroll', clearLongPressMenu, true)
  longPressState = null
}

function startLongPressMenu(event, card) {
  if (props.editing || event.touches.length !== 1) return
  if (event.target?.closest?.('.docker-actions, .docker-menu, .card-remove, button')) return

  const touch = event.touches[0]
  clearLongPressMenu()
  longPressState = {
    card,
    startX: touch.clientX,
    startY: touch.clientY,
    lastX: touch.clientX,
    lastY: touch.clientY
  }

  window.addEventListener('touchmove', onLongPressTouchMove, { passive: true })
  window.addEventListener('touchend', onLongPressTouchEnd, { passive: true })
  window.addEventListener('touchcancel', onLongPressTouchEnd, { passive: true })
  window.addEventListener('scroll', clearLongPressMenu, { passive: true, capture: true })

  longPressTimer = setTimeout(() => {
    if (!longPressState || props.editing) {
      clearLongPressMenu()
      return
    }
    const { card: targetCard, lastX, lastY } = longPressState
    const now = Date.now()
    lastLongPressAt = now
    // 阻止松手后浏览器合成的 click 误打开链接
    suppressClickUntil = now + 700
    clearLongPressMenu()
    navigator.vibrate?.(15)
    openContextMenuAt(lastX, lastY, targetCard)
  }, LONG_PRESS_DELAY)
}

function onLongPressTouchMove(event) {
  if (!longPressState) return
  if (event.touches.length !== 1) {
    clearLongPressMenu()
    return
  }
  const touch = event.touches[0]
  longPressState.lastX = touch.clientX
  longPressState.lastY = touch.clientY
  const dx = Math.abs(touch.clientX - longPressState.startX)
  const dy = Math.abs(touch.clientY - longPressState.startY)
  if (dx > LONG_PRESS_MOVE_THRESHOLD || dy > LONG_PRESS_MOVE_THRESHOLD) {
    clearLongPressMenu()
  }
}

function onLongPressTouchEnd() {
  clearLongPressMenu()
}

// --- 触控拖拽排序（支持同组与跨分组、长按防误触、边缘自动滚动） ---
let touchTimer = null
let touchState = null
let autoScrollFrame = 0
let touchMoveFrame = 0
let lastHitX = -9999
let lastHitY = -9999
let gridColumnCache = new WeakMap()

function getGridColumnCount(grid) {
  if (!grid) return 1
  if (gridColumnCache.has(grid)) return gridColumnCache.get(grid)
  const count = getComputedStyle(grid).gridTemplateColumns.split(' ').filter(Boolean).length || 1
  gridColumnCache.set(grid, count)
  return count
}

function setTouchPreview(groupId, cardId, position, atEnd) {
  if (
    touchPreview.groupId === groupId &&
    touchPreview.cardId === cardId &&
    touchPreview.position === position &&
    touchPreview.atEnd === atEnd
  ) {
    return
  }
  touchPreview.groupId = groupId
  touchPreview.cardId = cardId
  touchPreview.position = position
  touchPreview.atEnd = atEnd
}

function onCardTouchStart(event, card) {
  if (!props.editing) {
    startLongPressMenu(event, card)
    return
  }
  if (event.touches.length !== 1) return
  if (event.target?.closest?.('.card-remove')) return
  const touch = event.touches[0]
  const cardEl = event.currentTarget
  const rect = cardEl.getBoundingClientRect()

  cleanupTouchDrag(false)
  gridColumnCache = new WeakMap()
  lastHitX = -9999
  lastHitY = -9999
  touchState = {
    card,
    cardEl,
    active: false,
    startX: touch.clientX,
    startY: touch.clientY,
    lastX: touch.clientX,
    lastY: touch.clientY,
    offsetX: touch.clientX - rect.left,
    offsetY: touch.clientY - rect.top,
    width: rect.width,
    height: rect.height,
    ghost: null
  }

  window.addEventListener('touchmove', onWindowTouchMove, { passive: false })
  window.addEventListener('touchend', onWindowTouchEnd, { passive: true })
  window.addEventListener('touchcancel', onWindowTouchCancel, { passive: true })

  touchTimer = setTimeout(() => {
    if (!touchState) return
    activateTouchDrag()
  }, 160)
}

function activateTouchDrag() {
  if (!touchState || touchState.active) return
  touchState.active = true
  touchPreview.active = true
  navigator.vibrate?.(15)

  const ghost = touchState.cardEl.cloneNode(true)
  ghost.classList.add('touch-drag-ghost')
  ghost.classList.remove('dragging')
  ghost.style.width = `${touchState.width}px`
  ghost.style.height = `${touchState.height}px`
  ghost.style.left = '0px'
  ghost.style.top = '0px'
  ghost.style.transform = `translate3d(${touchState.lastX - touchState.offsetX}px, ${touchState.lastY - touchState.offsetY}px, 0) scale(1.03)`
  document.body.appendChild(ghost)
  touchState.ghost = ghost

  emit('drag-start', touchState.card)
  updateTouchTarget(touchState.lastX, touchState.lastY, true)
  startAutoScroll()
}

function flushTouchMove() {
  touchMoveFrame = 0
  if (!touchState?.active) return
  if (touchState.ghost) {
    touchState.ghost.style.transform = `translate3d(${touchState.lastX - touchState.offsetX}px, ${touchState.lastY - touchState.offsetY}px, 0) scale(1.03)`
  }
  updateTouchTarget(touchState.lastX, touchState.lastY, false)
}

function onWindowTouchMove(event) {
  if (!touchState || event.touches.length !== 1) return
  const touch = event.touches[0]
  touchState.lastX = touch.clientX
  touchState.lastY = touch.clientY

  if (!touchState.active) {
    const dx = Math.abs(touch.clientX - touchState.startX)
    const dy = Math.abs(touch.clientY - touchState.startY)
    if (dx > 8 || dy > 8) {
      cleanupTouchDrag(false)
    }
    return
  }

  event.preventDefault()
  // 合并到同一帧更新，避免 120Hz 触控屏每帧重复回流导致卡顿
  if (!touchMoveFrame) {
    touchMoveFrame = requestAnimationFrame(flushTouchMove)
  }
}

function updateTouchTarget(clientX, clientY, force = false) {
  if (!touchState?.active) return
  if (!force && Math.abs(clientX - lastHitX) < 4 && Math.abs(clientY - lastHitY) < 4) {
    return
  }
  lastHitX = clientX
  lastHitY = clientY

  const elements = document.elementsFromPoint(clientX, clientY)
  let hitCard = null
  let hitGrid = null
  let hitPlaceholder = false
  let hitSelf = false

  for (const el of elements) {
    if (touchState.ghost && (el === touchState.ghost || touchState.ghost.contains(el))) continue
    if (!hitPlaceholder && el.closest?.('.card-drop-placeholder')) {
      hitPlaceholder = true
    }
    if (!hitCard) {
      const cardEl = el.closest?.('.nav-card[data-card-id]')
      if (cardEl) {
        if (cardEl.dataset.cardId === touchState.card.id) {
          hitSelf = true
        } else {
          hitCard = cardEl
        }
      }
    }
    if (!hitGrid) {
      const gridEl = el.closest?.('.card-grid[data-group-id]')
      if (gridEl) hitGrid = gridEl
    }
    if (hitCard && hitGrid) break
  }

  // 手指停留在当前占位符或原卡片上时保持落点稳定，防止占位符重排引起的反复闪烁振荡
  if (hitPlaceholder || hitSelf) return

  if (hitCard) {
    const rect = hitCard.getBoundingClientRect()
    const grid = hitCard.parentElement
    const columnCount = getGridColumnCount(grid)
    const after = columnCount === 1
      ? clientY > rect.top + rect.height / 2
      : clientX > rect.left + rect.width / 2
    setTouchPreview(
      hitCard.dataset.groupId || hitGrid?.dataset.groupId || '',
      hitCard.dataset.cardId || '',
      after ? 'after' : 'before',
      false
    )
    return
  }

  if (hitGrid) {
    // 仅在空分组或手指确实位于最后一张卡片之后/下方时落到末尾，经过卡片缝隙时保持当前落点不跳动
    const cards = Array.from(hitGrid.querySelectorAll('.nav-card[data-card-id]'))
      .filter(el => el.dataset.cardId !== touchState.card.id)
    if (cards.length === 0) {
      setTouchPreview(hitGrid.dataset.groupId || '', '', 'before', true)
      return
    }
    const lastRect = cards[cards.length - 1].getBoundingClientRect()
    const pastLast = clientY > lastRect.bottom || (clientY >= lastRect.top && clientX > lastRect.right)
    if (pastLast) {
      setTouchPreview(hitGrid.dataset.groupId || '', '', 'before', true)
    }
    return
  }

  setTouchPreview('', '', 'before', false)
}

function startAutoScroll() {
  cancelAnimationFrame(autoScrollFrame)
  const step = () => {
    if (!touchState?.active) return
    const edge = 72
    const vh = window.innerHeight
    let delta = 0
    if (touchState.lastY < edge) {
      delta = -Math.ceil(((edge - touchState.lastY) / edge) * 14)
    } else if (touchState.lastY > vh - edge) {
      delta = Math.ceil(((touchState.lastY - (vh - edge)) / edge) * 14)
    }
    if (delta !== 0) {
      window.scrollBy(0, delta)
      updateTouchTarget(touchState.lastX, touchState.lastY, true)
    }
    autoScrollFrame = requestAnimationFrame(step)
  }
  autoScrollFrame = requestAnimationFrame(step)
}

function onWindowTouchEnd() {
  cleanupTouchDrag(true)
}

function onWindowTouchCancel() {
  cleanupTouchDrag(false)
}

function cleanupTouchDrag(commitDrop) {
  if (touchTimer) {
    clearTimeout(touchTimer)
    touchTimer = null
  }
  cancelAnimationFrame(autoScrollFrame)
  autoScrollFrame = 0
  cancelAnimationFrame(touchMoveFrame)
  touchMoveFrame = 0
  window.removeEventListener('touchmove', onWindowTouchMove)
  window.removeEventListener('touchend', onWindowTouchEnd)
  window.removeEventListener('touchcancel', onWindowTouchCancel)

  if (!touchState) return
  const wasActive = touchState.active
  if (touchState.ghost) {
    touchState.ghost.remove()
  }
  const targetGroupId = touchPreview.groupId
  const targetCardId = touchPreview.cardId
  const targetPos = touchPreview.position
  const targetAtEnd = touchPreview.atEnd

  touchState = null
  resetTouchPreview()

  if (!wasActive) return
  if (commitDrop && targetGroupId) {
    if (targetCardId) {
      emit('drop-card', { groupId: targetGroupId, cardId: targetCardId, position: targetPos })
    } else if (targetAtEnd) {
      emit('drop-group', targetGroupId)
    } else {
      emit('drag-end')
    }
  } else {
    emit('drag-end')
  }
}

onBeforeUnmount(() => {
  clearLongPressMenu()
  cleanupTouchDrag(false)
})

watch(() => props.editing, value => {
  if (value) {
    clearLongPressMenu()
    contextMenuOpen.value = false
  }
})

watch(() => props.draggedCardId, value => {
  if (!value) clearDropPreview()
})

function cardAccentColor(card) {
  if (card.type === 'system') {
    switch (card.system?.metric) {
      case 'cpu': return '#38bdf8'
      case 'memory': return '#a78bfa'
      case 'network': return '#34d399'
      case 'storage': return '#fbbf24'
      default: return '#60a5fa'
    }
  }
  if (card.type === 'docker') return '#38bdf8'
  if (card.type === 'service') {
    switch ((card.service?.serviceType || '').toLowerCase()) {
      case 'emby': return '#4ade80'
      case 'qbit': return '#60a5fa'
      case 'ani-rss': return '#f472b6'
      case 'openlist': return '#818cf8'
      default: return '#2dd4bf'
    }
  }
  const icon = String(card.icon || '').toLowerCase()
  const title = String(card.title || '').toLowerCase()
  if (icon.includes('youtube') || title.includes('youtube')) return '#f87171'
  if (icon.includes('television') || title.includes('哔哩') || title.includes('bilibili')) return '#fb7185'
  if (icon.includes('robot') || title.includes('chatgpt') || title.includes('openai')) return '#34d399'
  if (icon.includes('cloud') || title.includes('cloudflare')) return '#fb923c'
  if (icon.includes('github') || title.includes('github')) return '#e2e8f0'
  if (icon.includes('alpha-z') || title.includes('知乎')) return '#3b82f6'
  if (icon.includes('email') || icon.includes('mail') || title.includes('邮箱')) return '#38bdf8'
  if (icon.includes('forum') || title.includes('贴吧')) return '#60a5fa'
  if (icon.includes('docker')) return '#38bdf8'
  if (icon.includes('music') || icon.includes('spotify')) return '#4ade80'
  if (icon.includes('movie') || icon.includes('video')) return '#c084fc'
  return '#cbd5e1'
}

function handleCardPointerMove(event) {
  const el = event.currentTarget
  const rect = el.getBoundingClientRect()
  el.style.setProperty('--mx', `${event.clientX - rect.left}px`)
  el.style.setProperty('--my', `${event.clientY - rect.top}px`)
}

function systemMeterPercent(card) {
  const status = props.statuses[card.id]
  if (!status || status.online === false) return null
  switch (card.system?.metric) {
    case 'cpu':
    case 'overview':
      return Math.min(100, Math.max(0, Number(status.cpuPercent ?? 0)))
    case 'memory':
      if (!status.memoryTotal) return null
      return Math.min(100, Math.max(0, (status.memoryUsed / status.memoryTotal) * 100))
    case 'storage':
      if (!status.diskTotal) return null
      return Math.min(100, Math.max(0, (status.diskUsed / status.diskTotal) * 100))
    default:
      return null
  }
}

function networkSplitPercent(card) {
  const status = props.statuses[card.id]
  if (!status || status.online === false || card.system?.metric !== 'network') return null
  const recv = Number(status.networkReceived || 0)
  const sent = Number(status.networkSent || 0)
  const total = recv + sent
  if (total <= 0) return 50
  return Math.min(92, Math.max(8, Math.round((recv / total) * 100)))
}

function meterTone(percent) {
  if (percent >= 85) return 'high'
  if (percent >= 60) return 'mid'
  return 'low'
}

function handleCardClick(card) {
  if (Date.now() < suppressClickUntil) {
    suppressClickUntil = 0
    return
  }
  if (!props.editing) open(card)
}

function openContextMenuAt(x, y, card) {
  if (props.editing) return
  contextMenuOpen.value = false
  contextMenuCard.value = card
  contextMenuTarget.value = [x, y]
  requestAnimationFrame(() => { contextMenuOpen.value = true })
}

function showContextMenu(event, card) {
  if (props.editing) return
  // 刚由触屏长按弹出菜单时，忽略紧随其后的原生 contextmenu 防止闪烁重开
  if (Date.now() - lastLongPressAt < 650) return
  openContextMenuAt(event.clientX, event.clientY, card)
}

function startDrag(event, card) {
  if (!props.editing) return
  event.dataTransfer.effectAllowed = 'move'
  event.dataTransfer.setData('text/plain', card.id)
  emit('drag-start', card)
}

function clearDropPreview() {
  dropTargetCardId.value = ''
  dropPreviewAtEnd.value = false
}

function previewCardDrop(event, card) {
  if (!props.editing || !props.draggedCardId || props.draggedCardId === card.id) return
  const rect = event.currentTarget.getBoundingClientRect()
  const grid = event.currentTarget.parentElement
  const columnCount = getComputedStyle(grid).gridTemplateColumns.split(' ').length
  const after = columnCount === 1
    ? event.clientY > rect.top + rect.height / 2
    : event.clientX > rect.left + rect.width / 2
  dropTargetCardId.value = card.id
  dropPosition.value = after ? 'after' : 'before'
  dropPreviewAtEnd.value = false
}

function previewGroupEnd() {
  if (!props.editing || !props.draggedCardId) return
  dropTargetCardId.value = ''
  dropPreviewAtEnd.value = true
}

function leaveDropArea(event) {
  if (!event.currentTarget.contains(event.relatedTarget)) clearDropPreview()
}

function dropOnCard(card, position = dropPosition.value) {
  emit('drop-card', { groupId: props.group.id, cardId: card.id, position })
  clearDropPreview()
}

function dropIntoGroup() {
  emit('drop-group', props.group.id)
  clearDropPreview()
}

function open(card) {
  const url = cardUrl(card)
  if (card.type === 'system' || !url) return
  openUrl(url, card.openTarget)
}

function openUrl(url, target) {
  if (!url) return
  contextMenuOpen.value = false
  if (target === 'self') window.location.href = url
  else window.open(url, '_blank', 'noopener,noreferrer')
}

function sourceUrl(card, network) {
  return card?.[card.type]?.[`${network}Url`] || ''
}

async function copyUrl(url) {
  if (!url) return
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(url)
    } else {
      const input = document.createElement('textarea')
      input.value = url
      input.style.position = 'fixed'
      input.style.opacity = '0'
      document.body.appendChild(input)
      input.select()
      document.execCommand('copy')
      input.remove()
    }
    contextNotice.value = '地址已复制'
  } catch {
    contextNotice.value = '复制失败，请手动复制'
  }
}

function editFromContextMenu() {
  contextMenuOpen.value = false
  emit('edit-card', contextMenuCard.value)
}

function removeFromContextMenu() {
  contextMenuOpen.value = false
  emit('remove-card', contextMenuCard.value)
}

function cardUrl(card) {
  if (card.resolvedUrl) return card.resolvedUrl
  const source = card[card.type]
  if (!source) return ''
  const externalFirst = appState.network === 'external'
  return externalFirst
    ? source.externalUrl || source.internalUrl || ''
    : source.internalUrl || source.externalUrl || ''
}

function bytes(value) {
  if (!Number.isFinite(value)) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let index = 0
  let size = value
  while (size >= 1024 && index < units.length - 1) { size /= 1024; index++ }
  return `${size.toFixed(index > 1 ? 1 : 0)} ${units[index]}`
}

function systemMetric(card) {
  const status = props.statuses[card.id]
  if (!status) return ''
  if (status.online === false) return status.status || '无法获取系统信息'
  switch (card.system?.metric) {
    case 'cpu': return `使用率 ${status.cpuPercent ?? 0}%`
    case 'memory': return `${bytes(status.memoryUsed)} / ${bytes(status.memoryTotal)}`
    case 'network': return `接收 ${bytes(status.networkReceived)} · 发送 ${bytes(status.networkSent)}`
    case 'storage': return `${bytes(status.diskUsed)} / ${bytes(status.diskTotal)}`
    default: return `CPU ${status.cpuPercent ?? 0}% · 内存 ${bytes(status.memoryUsed)}`
  }
}

function cardIcon(card) {
  return card.icon || 'mdi-web'
}

function serviceMetric(card) {
  return props.statuses[card.id]?.summary || ''
}

function dockerUptime(card) {
  const status = props.statuses[card.id]
  if (!status?.online) return ''
  const seconds = status.uptimeSeconds || 0
  const days = Math.floor(seconds / 86400)
  const hours = Math.floor(seconds % 86400 / 3600)
  const minutes = Math.floor(seconds % 3600 / 60)
  if (days) return `运行 ${days} 天 ${hours} 小时`
  if (hours) return `运行 ${hours} 小时 ${minutes} 分钟`
  return `运行 ${minutes} 分钟`
}

function dockerActions(card) {
  const running = props.statuses[card.id]?.state === 'running'
  return running
    ? [
        { value: 'stop', title: '停止容器', icon: 'mdi-stop' },
        { value: 'restart', title: '重启容器', icon: 'mdi-restart' }
      ]
    : [{ value: 'start', title: '启动容器', icon: 'mdi-play' }]
}

async function controlDocker(card, action) {
  if (!appState.auth.authenticated || dockerActionLoading.value[card.id]) return
  dockerActionLoading.value = { ...dockerActionLoading.value, [card.id]: action }
  actionError.value = ''
  try {
    appState.statuses[card.id] = await api('/api/admin/docker/containers/action', {
      method: 'POST',
      body: JSON.stringify({ containerId: card.docker?.containerId, action })
    })
  } catch (error) {
    actionError.value = error.message
  } finally {
    const next = { ...dockerActionLoading.value }
    delete next[card.id]
    dockerActionLoading.value = next
  }
}
</script>

<template>
  <section class="group-section" :class="{ cover, editing, 'group-disabled': editing && !group.enabled }">
    <header v-if="!hideHeader" class="group-header">
      <span class="group-icon-badge"><v-icon :icon="group.icon" size="18" /></span>
      <h2>{{ group.title }}</h2>
      <span class="group-header-line" aria-hidden="true" />
      <v-btn
        v-if="appState.auth.authenticated"
        icon="mdi-plus"
        variant="text"
        size="x-small"
        class="group-add"
        :aria-label="`向${group.title}添加卡片`"
        :title="`向${group.title}添加卡片`"
        @click.stop="emit('add-card', group.id)"
      />
      <span v-if="editing && !group.enabled" class="hidden-label">已隐藏</span>
    </header>
    <div
      class="card-grid"
      :data-group-id="group.id"
      :class="{
        'icon-grid': group.displayMode === 'icon',
        centered,
        'editing-grid': editing
      }"
      @dragover.prevent.self="previewGroupEnd"
      @dragleave="leaveDropArea"
      @drop="dropIntoGroup"
    >
      <template v-for="card in cards" :key="card.id">
        <div
          v-if="isBeforePlaceholder(card.id)"
          class="card-drop-placeholder"
          :class="{ 'icon-only': group.displayMode === 'icon' }"
          aria-hidden="true"
          @dragover.prevent.stop
          @drop.stop="dropOnCard(card, 'before')"
        />
        <div
          class="nav-card"
          :data-card-id="card.id"
          :data-group-id="group.id"
          :style="{ '--card-accent': cardAccentColor(card) }"
          :class="{
            'icon-only': group.displayMode === 'icon',
            'docker-card': card.type === 'docker',
            'not-clickable': editing || card.type === 'system' || !cardUrl(card),
            'card-hidden': editing && !card.enabled,
            dragging: draggedCardId === card.id
          }"
          :role="!editing && card.type !== 'system' && cardUrl(card) ? 'link' : undefined"
          :tabindex="!editing && card.type !== 'system' && cardUrl(card) ? 0 : undefined"
          :draggable="editing"
          @click="handleCardClick(card)"
          @pointermove="handleCardPointerMove"
          @touchstart.passive="onCardTouchStart($event, card)"
          @contextmenu.prevent.stop="showContextMenu($event, card)"
          @keydown.enter.self="handleCardClick(card)"
          @dragstart="startDrag($event, card)"
          @dragend="emit('drag-end')"
          @dragover.prevent.stop="previewCardDrop($event, card)"
          @drop.stop="dropOnCard(card)"
        >
        <span class="card-icon" :class="{ frameless: card.iconFrameless, 'is-glyph': !card.iconUrl }">
          <img v-if="card.iconUrl" :src="appUrl(card.iconUrl)" alt="" />
          <v-icon v-else :icon="cardIcon(card)" size="26" />
        </span>
        <span v-if="group.displayMode !== 'icon'" class="card-copy">
          <strong>{{ card.title }}</strong>
          <small>{{ card.remark || '打开服务' }}</small>
          <small v-if="card.type === 'system' && statuses[card.id]" class="metric">
            {{ systemMetric(card) }}
          </small>
          <span
            v-if="card.type === 'system' && systemMeterPercent(card) !== null"
            class="system-meter"
            aria-hidden="true"
          >
            <span
              class="system-meter-fill"
              :class="meterTone(systemMeterPercent(card))"
              :style="{ width: `${Math.max(4, Math.round(systemMeterPercent(card)))}%` }"
            />
          </span>
          <span
            v-else-if="card.type === 'system' && networkSplitPercent(card) !== null"
            class="system-meter network-meter"
            aria-hidden="true"
          >
            <span
              class="system-meter-fill network-rx"
              :style="{ width: `${networkSplitPercent(card)}%` }"
            />
          </span>
          <small v-else-if="card.type === 'service' && serviceMetric(card)" class="metric">
            {{ serviceMetric(card) }}
          </small>
          <small v-if="card.type === 'docker' && dockerUptime(card)" class="metric docker-uptime">
            {{ dockerUptime(card) }}
          </small>
        </span>
        <v-icon
          v-if="!editing && group.displayMode !== 'icon' && card.type !== 'system' && cardUrl(card)"
          icon="mdi-arrow-top-right"
          size="15"
          class="card-open-arrow"
          aria-hidden="true"
        />
        <span v-if="!editing && statuses[card.id] && card.type !== 'system'" class="state-dot" :class="{ online: statuses[card.id].online }" :title="statuses[card.id].status" />
        <span v-if="!editing && card.type === 'docker' && appState.auth.authenticated && group.displayMode !== 'icon'" class="docker-actions" @click.stop @keydown.stop>
          <v-tooltip v-for="action in dockerActions(card)" :key="action.value" :text="action.title" location="top">
            <template #activator="{ props: tooltipProps }">
              <v-btn
                v-bind="tooltipProps"
                :icon="action.icon"
                :class="['docker-action-btn', `action-${action.value}`]"
                :loading="dockerActionLoading[card.id] === action.value"
                :disabled="Boolean(dockerActionLoading[card.id])"
                variant="text"
                size="x-small"
                rounded="pill"
                :aria-label="action.title"
                @click.stop="controlDocker(card, action.value)"
              />
            </template>
          </v-tooltip>
        </span>
        <v-menu v-else-if="!editing && card.type === 'docker' && appState.auth.authenticated">
          <template #activator="{ props: menuProps }">
            <v-btn v-bind="menuProps" icon="mdi-dots-horizontal" variant="text" size="x-small" class="docker-menu" aria-label="容器操作" @click.stop />
          </template>
          <v-list density="compact" @click.stop>
            <v-list-item
              v-for="action in dockerActions(card)"
              :key="action.value"
              :prepend-icon="action.icon"
              :title="action.title"
              :disabled="Boolean(dockerActionLoading[card.id])"
              @click="controlDocker(card, action.value)"
            />
          </v-list>
        </v-menu>
        <v-btn
          v-if="editing"
          icon="mdi-close"
          variant="text"
          size="x-small"
          class="card-remove"
          :aria-label="`删除${card.title}`"
          :title="`删除${card.title}`"
          @click.stop="emit('remove-card', card)"
          @mousedown.stop
          @touchstart.stop
        />
        <v-tooltip v-if="group.displayMode === 'icon' && !editing" activator="parent" location="bottom">{{ card.title }}</v-tooltip>
        </div>
        <div
          v-if="isAfterPlaceholder(card.id)"
          class="card-drop-placeholder"
          :class="{ 'icon-only': group.displayMode === 'icon' }"
          aria-hidden="true"
          @dragover.prevent.stop
          @drop.stop="dropOnCard(card, 'after')"
        />
      </template>
      <div
        v-if="isEndPlaceholder"
        class="card-drop-placeholder"
        :class="{ 'icon-only': group.displayMode === 'icon' }"
        aria-hidden="true"
        @dragover.prevent.stop
        @drop.stop="dropIntoGroup"
      />
      <button v-if="editing" type="button" class="add-card-tile" @click="emit('add-card', group.id)" @dragover.prevent.stop="previewGroupEnd" @drop.stop="dropIntoGroup">
        <v-icon icon="mdi-plus" />
        <span>添加卡片</span>
      </button>
    </div>
    <v-menu
      v-model="contextMenuOpen"
      :target="contextMenuTarget"
      location-strategy="connected"
      location="bottom start"
      :offset="4"
      :min-width="contextMenuCard?.type === 'system' ? 196 : 238"
      max-width="278"
    >
      <v-list v-if="contextMenuCard" class="card-context-menu" density="compact" rounded="lg">
        <div class="context-menu-heading">
          <span class="context-menu-icon" :class="{ frameless: contextMenuCard.iconFrameless }">
            <img v-if="contextMenuCard.iconUrl" :src="appUrl(contextMenuCard.iconUrl)" alt="" />
            <v-icon v-else :icon="cardIcon(contextMenuCard)" size="21" />
          </span>
          <span>
            <strong>{{ contextMenuCard.title }}</strong>
            <small>{{ contextMenuCard.remark || '导航卡片' }}</small>
          </span>
        </div>
        <v-divider v-if="cardUrl(contextMenuCard)" />
        <v-list-subheader v-if="cardUrl(contextMenuCard)" class="context-menu-subheader">打开地址</v-list-subheader>
        <v-list-item
          v-if="cardUrl(contextMenuCard)"
          :prepend-icon="contextMenuCard.openTarget === 'self' ? 'mdi-open-in-app' : 'mdi-open-in-new'"
          title="默认地址"
          subtitle="按当前网络环境选择"
          @click="openUrl(cardUrl(contextMenuCard), contextMenuCard.openTarget)"
        >
          <template #append>
            <v-btn icon="mdi-content-copy" variant="text" size="small" aria-label="复制默认地址" title="复制默认地址" @click.stop="copyUrl(cardUrl(contextMenuCard))" />
          </template>
        </v-list-item>
        <v-list-item
          v-if="sourceUrl(contextMenuCard, 'internal')"
          prepend-icon="mdi-lan-connect"
          title="内网地址"
          :subtitle="sourceUrl(contextMenuCard, 'internal')"
          @click="openUrl(sourceUrl(contextMenuCard, 'internal'), contextMenuCard.openTarget)"
        >
          <template #append>
            <v-btn icon="mdi-content-copy" variant="text" size="small" aria-label="复制内网地址" title="复制内网地址" @click.stop="copyUrl(sourceUrl(contextMenuCard, 'internal'))" />
          </template>
        </v-list-item>
        <v-list-item
          v-if="sourceUrl(contextMenuCard, 'external')"
          prepend-icon="mdi-earth"
          title="公网地址"
          :subtitle="sourceUrl(contextMenuCard, 'external')"
          @click="openUrl(sourceUrl(contextMenuCard, 'external'), contextMenuCard.openTarget)"
        >
          <template #append>
            <v-btn icon="mdi-content-copy" variant="text" size="small" aria-label="复制公网地址" title="复制公网地址" @click.stop="copyUrl(sourceUrl(contextMenuCard, 'external'))" />
          </template>
        </v-list-item>
        <template v-if="appState.auth.authenticated">
          <v-divider class="context-menu-divider" />
          <v-list-item prepend-icon="mdi-pencil-outline" title="编辑卡片" @click="editFromContextMenu" />
          <v-list-item prepend-icon="mdi-delete-outline" title="删除卡片" class="context-menu-delete" @click="removeFromContextMenu" />
        </template>
      </v-list>
    </v-menu>
    <v-snackbar :model-value="Boolean(actionError)" color="error" timeout="3500" @update:model-value="value => { if (!value) actionError = '' }">{{ actionError }}</v-snackbar>
    <v-snackbar :model-value="Boolean(contextNotice)" timeout="2200" @update:model-value="value => { if (!value) contextNotice = '' }">{{ contextNotice }}</v-snackbar>
  </section>
</template>

<style scoped>
.group-section { padding-block: 22px 28px; }
.group-section.cover { color: white; text-shadow: 0 1px 8px rgba(0,0,0,.32); }
.group-header { display: flex; align-items: center; gap: 10px; margin-bottom: 15px; }
.group-icon-badge {
  display: grid;
  width: 30px;
  height: 30px;
  flex: 0 0 30px;
  place-items: center;
  border: 1px solid rgba(255,255,255,.18);
  border-radius: 9px;
  background: rgba(var(--v-theme-surface), .24);
  backdrop-filter: blur(10px);
  box-shadow: inset 0 1px 0 rgba(255,255,255,.16);
}
.group-header h2 { margin: 0; font-size: 1.04rem; font-weight: 700; letter-spacing: .01em; }
.group-header-line {
  flex: 1 1 auto;
  height: 1px;
  margin-left: 4px;
  background: linear-gradient(90deg, currentColor, transparent 85%);
  opacity: .16;
}
.group-add { margin-left: 4px; opacity: 0; pointer-events: none; transform: scale(.82); transition: opacity .16s ease, transform .16s ease; }
.group-section:hover .group-add, .group-add:focus-visible { opacity: 1; pointer-events: auto; transform: scale(1); }
.group-section.editing .group-add { opacity: 1; pointer-events: auto; transform: none; }
.group-disabled .group-header { opacity: .58; }
.hidden-label { padding: 2px 7px; border-radius: 999px; background: rgba(var(--v-theme-on-surface), .12); color: currentColor; opacity: .7; font-size: .7rem; }
.card-grid { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 14px; }
.card-grid.icon-grid { grid-template-columns: repeat(auto-fill, minmax(70px, 1fr)); gap: 12px; }
.card-grid.centered { grid-template-columns: repeat(auto-fit, minmax(220px, 270px)); justify-content: center; }
.card-grid.centered.icon-grid { grid-template-columns: repeat(auto-fit, 70px); }
.nav-card {
  position: relative;
  display: flex;
  align-items: center;
  min-width: 0;
  height: 92px;
  gap: 14px;
  padding: 14px 16px;
  overflow: hidden;
  border: 1px solid rgba(var(--v-theme-on-surface), .11);
  border-radius: var(--surface-radius, 14px);
  background: rgba(var(--v-theme-surface), var(--surface-opacity, .74));
  color: rgb(var(--v-theme-on-surface));
  box-shadow:
    inset 0 1px 0 rgba(255,255,255,.24),
    0 6px 20px rgba(10, 16, 14, .09);
  cursor: pointer;
  line-height: normal;
  text-align: left;
  user-select: none;
  -webkit-user-select: none;
  -webkit-touch-callout: none;
  backdrop-filter: blur(20px) saturate(165%);
  transition: transform .24s cubic-bezier(.22, 1, .36, 1), border-color .22s ease, box-shadow .24s ease, background-color .22s ease;
}
/* 鼠标追踪微光层（柔和半透明冰白微光） */
.nav-card::before {
  content: '';
  position: absolute;
  inset: 0;
  background: radial-gradient(240px circle at var(--mx, 50%) var(--my, 50%), rgba(255, 255, 255, .12), transparent 66%);
  opacity: 0;
  pointer-events: none;
  transition: opacity .26s ease;
}
/* 底部悬停极细流光边线 */
.nav-card::after {
  content: '';
  position: absolute;
  left: 16px;
  right: 16px;
  bottom: 0;
  height: 2px;
  border-radius: 999px;
  background: linear-gradient(90deg, transparent, rgba(255, 255, 255, .62), transparent);
  opacity: 0;
  transform: scaleX(.35);
  pointer-events: none;
  transition: opacity .24s ease, transform .28s cubic-bezier(.22, 1, .36, 1);
}
.nav-card:hover::before { opacity: 1; }
.nav-card:hover:not(.not-clickable)::after { opacity: .88; transform: scaleX(1); }
.cover .nav-card {
  border-color: transparent;
  background: transparent;
  color: rgba(var(--v-theme-surface), .84);
  backdrop-filter: none;
  box-shadow: none;
  text-shadow: 0 1px 6px rgba(var(--v-theme-on-surface), .28);
}
.cover .nav-card::before,
.cover .nav-card::after {
  display: none;
}
.cover .nav-card:hover,
.cover .nav-card:hover:not(.not-clickable),
.cover .nav-card:active:not(.not-clickable),
.cover .nav-card.not-clickable:hover {
  transform: none;
  border-color: transparent;
  background: transparent;
  box-shadow: none;
}
.cover .nav-card:hover:not(.not-clickable) .card-icon,
.cover .nav-card:hover:not(.not-clickable) .card-icon.is-glyph {
  transform: none;
  border-color: transparent;
  background: transparent;
  color: rgba(var(--v-theme-surface), .84);
  box-shadow: none;
}
.cover .card-open-arrow { display: none; }
.cover .card-icon.is-glyph {
  border-color: transparent;
  background: transparent;
  color: rgba(var(--v-theme-surface), .84);
  box-shadow: none;
}
.cover .card-open-arrow { color: rgba(var(--v-theme-surface), .86); }
.nav-card:hover {
  transform: translateY(-4px);
  border-color: rgba(var(--v-theme-on-surface), .24);
  box-shadow:
    inset 0 1px 0 rgba(255,255,255,.32),
    0 16px 36px rgba(10, 16, 14, .18);
}
.nav-card:active:not(.not-clickable) {
  transform: translateY(-1px) scale(.985);
}
.card-open-arrow {
  position: absolute;
  right: 11px;
  bottom: 10px;
  opacity: 0;
  transform: translate(-3px, 3px);
  color: rgba(var(--v-theme-on-surface), .76);
  pointer-events: none;
  transition: opacity .2s ease, transform .22s cubic-bezier(.22, 1, .36, 1);
}
.docker-card .card-open-arrow { display: none; }
.nav-card:hover .card-open-arrow {
  opacity: .78;
  transform: translate(0, 0);
}
.system-meter {
  display: block;
  width: 100%;
  height: 4px;
  margin-top: 4px;
  overflow: hidden;
  border-radius: 999px;
  background: rgba(var(--v-theme-on-surface), .12);
}
.cover .system-meter {
  background: rgba(var(--v-theme-surface), .2);
  box-shadow: 0 0 0 1px rgba(var(--v-theme-on-surface), .24);
}
.system-meter-fill {
  display: block;
  height: 100%;
  border-radius: 999px;
  transition: width .45s cubic-bezier(.22, 1, .36, 1);
}
.system-meter-fill.low {
  background: linear-gradient(90deg, #34d399, #22d3ee);
}
.system-meter-fill.mid {
  background: linear-gradient(90deg, #fbbf24, #f97316);
}
.system-meter-fill.high {
  background: linear-gradient(90deg, #f97316, #ef4444);
}
.network-meter {
  background: rgba(167, 139, 250, .42);
}
.system-meter-fill.network-rx {
  background: linear-gradient(90deg, #38bdf8, #2dd4bf);
}
.nav-card[role="link"], .nav-card[role="link"] * { cursor: pointer; }
.nav-card:focus-visible { outline: 2px solid rgb(var(--v-theme-primary)); outline-offset: 2px; }
.nav-card.not-clickable { cursor: default; opacity: 1; }
.nav-card.not-clickable:hover { transform: none; border-color: rgba(var(--v-theme-on-surface), .1); box-shadow: inset 0 1px 0 rgba(255,255,255,.22), 0 4px 16px rgba(12, 18, 16, .08); }
.cover .nav-card.not-clickable:hover { border-color: transparent !important; box-shadow: none !important; }
.nav-card.icon-only { justify-content: center; height: 70px; padding: 8px; }
.nav-card.card-hidden { opacity: .55; border-style: dashed; }
.nav-card.dragging { opacity: .35; }
.editing-grid .nav-card {
  cursor: grab;
  transform-origin: 50% 65%;
  -webkit-touch-callout: none;
  animation: card-sort-wiggle .18s ease-in-out infinite alternate;
}
:global(.touch-drag-ghost) {
  position: fixed !important;
  z-index: 9999 !important;
  margin: 0 !important;
  opacity: .96 !important;
  pointer-events: none !important;
  transition: none !important;
  animation: none !important;
  backdrop-filter: none !important;
  -webkit-backdrop-filter: none !important;
  background: rgba(var(--v-theme-surface), .96) !important;
  box-shadow: 0 18px 40px rgba(0, 0, 0, .32), 0 0 0 1px rgba(var(--v-theme-primary), .55) !important;
  will-change: transform;
  contain: layout style paint;
}
.editing-grid .nav-card:nth-child(2n) { animation-direction: alternate-reverse; animation-delay: -.09s; }
.editing-grid .nav-card.dragging { animation: none; transform: none; }
.card-drop-placeholder { min-width: 0; height: 88px; border: 2px dashed rgba(var(--v-theme-primary), .62); border-radius: var(--surface-radius, 12px); background: rgba(var(--v-theme-primary), .1); box-shadow: inset 0 0 0 1px rgba(var(--v-theme-primary), .08); }
.cover .card-drop-placeholder { border-color: rgba(var(--v-theme-primary), .68); background: rgba(var(--v-theme-primary), .12); box-shadow: inset 0 0 0 1px rgba(var(--v-theme-primary), .1); }
.card-drop-placeholder.icon-only { width: 70px; height: 70px; }
.card-remove { position: absolute; z-index: 3; top: 3px; right: 3px; color: rgba(var(--v-theme-on-surface), .58); background: rgba(var(--v-theme-surface), .7); }
.cover .card-remove { color: rgba(var(--v-theme-on-surface), .82); background: rgba(var(--v-theme-surface), .62); }
.card-remove:hover { color: rgb(var(--v-theme-error)); }
.add-card-tile { display: flex; align-items: center; justify-content: center; min-width: 0; height: 88px; gap: 7px; padding: 12px; border: 1px dashed rgba(var(--v-theme-on-surface), .28); border-radius: var(--surface-radius, 12px); background: rgba(var(--v-theme-surface), .38); color: currentColor; cursor: pointer; backdrop-filter: blur(12px); transition: border-color .18s ease, background-color .18s ease; }
.icon-grid .add-card-tile { width: 70px; height: 70px; padding: 6px; }
.icon-grid .add-card-tile span { display: none; }
.cover .add-card-tile { border-color: rgba(var(--v-theme-on-surface), .3); background: rgba(var(--v-theme-surface), .38); }
.add-card-tile:hover { border-color: rgb(var(--v-theme-primary)); background: rgba(var(--v-theme-surface), .58); }
/* 自定义图片使用柔和浅底避免深色 PNG 发灰；纯矢量图标采用通透毛玻璃底托融入卡片 */
.card-icon {
  display: grid;
  flex: 0 0 48px;
  width: 48px;
  height: 48px;
  place-items: center;
  overflow: hidden;
  border: 1px solid rgba(255,255,255,.38);
  border-radius: 13px;
  background: rgba(255,255,255,.92);
  color: #1a211d;
  box-shadow: 0 4px 12px rgba(0,0,0,.1);
  transition: transform .22s cubic-bezier(.22, 1, .36, 1), box-shadow .22s ease, background-color .22s ease, border-color .22s ease;
}
.card-icon.is-glyph {
  border-color: rgba(var(--v-theme-on-surface), .12);
  background: rgba(var(--v-theme-on-surface), .07);
  color: rgba(var(--v-theme-on-surface), .82);
  box-shadow: inset 0 1px 0 rgba(255,255,255,.16);
}
.nav-card:hover:not(.not-clickable) .card-icon {
  transform: scale(1.06);
  box-shadow: 0 6px 16px rgba(0,0,0,.14);
}
.nav-card:hover:not(.not-clickable) .card-icon.is-glyph {
  border-color: rgba(var(--v-theme-on-surface), .22);
  background: rgba(var(--v-theme-on-surface), .12);
  color: rgba(var(--v-theme-on-surface), .96);
}
.card-icon img { width: 30px; height: 30px; object-fit: contain; pointer-events: none; -webkit-touch-callout: none; }
.card-icon.frameless { overflow: visible; border-color: transparent; background: transparent; color: currentColor; box-shadow: none; }
.nav-card:hover:not(.not-clickable) .card-icon.frameless { box-shadow: none; }
.card-icon.frameless img { width: 48px; height: 48px; border-radius: 22%; }
.card-copy { display: grid; min-width: 0; gap: 3px; }
.card-copy strong, .card-copy small { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.card-copy strong { font-size: .95rem; font-weight: 650; letter-spacing: 0; }
.card-copy small { color: currentColor; opacity: .66; font-size: .76rem; }
.card-copy .metric { opacity: .88; color: currentColor; font-weight: 550; }
.docker-uptime { padding-right: 54px; color: currentColor !important; opacity: .62 !important; font-weight: 450 !important; }
.docker-actions {
  position: absolute;
  z-index: 2;
  right: 7px;
  bottom: 6px;
  display: flex;
  gap: 2px;
  padding: 2px;
  border-radius: 999px;
  background: rgba(var(--v-theme-surface), .78);
  backdrop-filter: blur(10px);
  opacity: 0;
  pointer-events: none;
  transform: translateY(2px);
  transition: opacity .16s ease, transform .16s ease;
}
.cover .docker-actions { background: rgba(var(--v-theme-surface), .72); }
.docker-action-btn {
  border-radius: 999px !important;
  color: rgba(var(--v-theme-on-surface), .68);
  transition: color .16s ease, background-color .16s ease;
}
.docker-action-btn :deep(.v-btn__overlay),
.docker-action-btn :deep(.v-btn__underlay) {
  border-radius: 999px !important;
}
.cover .docker-action-btn { color: rgba(var(--v-theme-on-surface), .76); }
.docker-action-btn.action-stop:hover { background: rgba(var(--v-theme-error), .14); color: rgb(var(--v-theme-error)); }
.docker-action-btn.action-restart:hover { background: rgba(var(--v-theme-warning), .14); color: rgb(var(--v-theme-warning)); }
.docker-action-btn.action-start:hover { background: rgba(var(--v-theme-success), .14); color: rgb(var(--v-theme-success)); }
.docker-menu { position: absolute; right: 3px; bottom: 3px; color: currentColor; opacity: 0; pointer-events: none; transition: opacity .16s ease; }
.docker-card:hover .docker-actions, .docker-card:focus-within .docker-actions,
.docker-card:hover .docker-menu, .docker-card:focus-within .docker-menu { opacity: 1; pointer-events: auto; transform: none; }
.state-dot {
  position: absolute;
  top: 12px;
  right: 12px;
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: rgb(var(--v-theme-error));
  box-shadow: 0 0 0 3px rgba(var(--v-theme-error), .24);
}
.state-dot.online {
  background: rgb(var(--v-theme-success));
  animation: pulse-ring 2.6s ease-out infinite;
}
.card-context-menu {
  padding: 6px;
  border: 1px solid rgba(var(--v-theme-on-surface), .12);
  background: rgba(var(--v-theme-surface), .94);
  box-shadow: 0 16px 42px rgba(10,16,14,.22);
  user-select: none;
  -webkit-user-select: none;
  -webkit-touch-callout: none;
  backdrop-filter: blur(22px) saturate(160%);
}
.context-menu-heading { display: flex; min-width: 0; align-items: center; gap: 9px; padding: 6px 8px 9px; }
.context-menu-heading > span:last-child { display: grid; min-width: 0; gap: 2px; }
.context-menu-heading strong, .context-menu-heading small { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.context-menu-heading strong { font-size: .88rem; }
.context-menu-heading small { color: rgba(var(--v-theme-on-surface), .56); font-size: .7rem; }
.context-menu-icon { display: grid; width: 31px; height: 31px; flex: 0 0 31px; place-items: center; overflow: hidden; border: 1px solid rgba(var(--v-theme-on-surface), .08); border-radius: 6px; background: #fff; color: #1a211d; }
.context-menu-icon img { width: 22px; height: 22px; object-fit: contain; }
.context-menu-icon.frameless { overflow: visible; border-color: transparent; background: transparent; }
.context-menu-icon.frameless img { width: 31px; height: 31px; border-radius: 22%; }
.context-menu-subheader { min-height: 26px; padding-inline: 9px; font-size: .68rem; }
.card-context-menu :deep(.v-list-item) { min-height: 41px; margin-block: 1px; padding-inline: 9px; border-radius: 5px; }
.card-context-menu :deep(.v-list-item__prepend > .v-list-item__spacer) { width: 14px; }
.card-context-menu :deep(.v-list-item-title) { font-size: .84rem; }
.card-context-menu :deep(.v-list-item-subtitle) { max-width: 140px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: .68rem; }
.context-menu-divider { margin-block: 4px; }
.context-menu-delete { color: rgb(var(--v-theme-error)); }
@keyframes card-sort-wiggle {
  from { transform: rotate(-.48deg); }
  to { transform: rotate(.48deg); }
}
@media (prefers-reduced-motion: reduce) {
  .editing-grid .nav-card { animation: none; }
}
@media (max-width: 900px) { .card-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
@media (max-width: 520px) { .card-grid { grid-template-columns: 1fr; } .card-grid.icon-grid { grid-template-columns: repeat(4, 1fr); } }
@media (hover: none), (pointer: coarse) {
  .group-add { opacity: 1; pointer-events: auto; transform: none; }
  .docker-actions, .docker-menu { opacity: 1; pointer-events: auto; }
}
</style>
