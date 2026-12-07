<script setup>
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'

const props = defineProps({ engines: { type: Array, default: () => [] }, glass: Boolean })
const query = ref('')
const selected = ref('')
const focused = ref(false)
const inputEl = ref(null)
const engine = computed(() => props.engines.find(item => item.id === selected.value) || props.engines[0])

function search() {
  const value = query.value.trim()
  if (!value || !engine.value) return
  window.open(engine.value.urlTemplate.replace('{query}', encodeURIComponent(value)), '_blank', 'noopener,noreferrer')
}

function handleGlobalKeydown(event) {
  const tag = event.target?.tagName?.toLowerCase()
  const isEditable = tag === 'input' || tag === 'textarea' || event.target?.isContentEditable
  if ((event.key === '/' && !isEditable) || ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k')) {
    event.preventDefault()
    inputEl.value?.focus()
  } else if (event.key === 'Escape' && focused.value) {
    inputEl.value?.blur()
  }
}

onMounted(() => window.addEventListener('keydown', handleGlobalKeydown))
onBeforeUnmount(() => window.removeEventListener('keydown', handleGlobalKeydown))
</script>

<template>
  <form class="search-bar" :class="{ glass, focused }" role="search" @submit.prevent="search">
    <v-menu v-if="engine" location="bottom start" :offset="8">
      <template #activator="{ props: menuProps }">
        <button v-bind="menuProps" type="button" class="engine-trigger" aria-label="切换搜索引擎">
          <v-icon :icon="engine.icon" size="19" />
          <span class="engine-name">{{ engine.name }}</span>
          <v-icon icon="mdi-chevron-down" size="15" class="engine-chevron" />
        </button>
      </template>
      <v-list :class="['engine-menu-list', { glass }]" density="compact" nav min-width="176">
        <v-list-item
          v-for="item in engines"
          :key="item.id"
          :active="engine?.id === item.id"
          :prepend-icon="item.icon"
          :title="item.name"
          @click="selected = item.id"
        />
      </v-list>
    </v-menu>
    <span v-if="engine" class="search-divider" aria-hidden="true" />
    <input
      ref="inputEl"
      v-model="query"
      :placeholder="engine ? `在 ${engine.name} 中探索...` : '输入关键词搜索...'"
      autocomplete="off"
      @focus="focused = true"
      @blur="focused = false"
    />
    <button v-if="query" type="button" class="clear-btn" aria-label="清空" @click="query = ''; inputEl?.focus()">
      <v-icon icon="mdi-close-circle" size="17" />
    </button>
    <button type="submit" class="search-submit" aria-label="搜索">
      <v-icon icon="mdi-magnify" size="20" />
    </button>
  </form>
</template>

<style scoped>
.search-bar {
  position: relative;
  display: flex;
  align-items: center;
  width: min(700px, 100%);
  height: 60px;
  margin-inline: auto;
  padding: 6px 7px 6px 8px;
  gap: 6px;
  border: 1px solid rgba(var(--v-theme-on-surface), .13);
  border-radius: calc(var(--surface-radius, 14px) + 4px);
  background: rgba(var(--v-theme-surface), var(--surface-opacity, .92));
  color: rgb(var(--v-theme-on-surface));
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, .32),
    0 14px 40px rgba(10, 16, 14, .14);
  backdrop-filter: blur(24px) saturate(175%);
  transition: transform .24s cubic-bezier(.22, 1, .36, 1), border-color .22s ease, box-shadow .24s ease, background-color .22s ease;
}
.search-bar:hover {
  border-color: rgba(var(--v-theme-primary), .36);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, .42),
    0 18px 46px rgba(10, 16, 14, .18);
}
.search-bar.focused {
  transform: translateY(-2px);
  border-color: rgba(var(--v-theme-primary), .78);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, .5),
    0 0 0 4px rgba(var(--v-theme-primary), .2),
    0 24px 56px rgba(10, 16, 14, .22);
}
.search-bar.glass {
  border-color: rgba(var(--v-theme-on-surface), .16);
  background: rgba(var(--v-theme-surface), var(--surface-opacity, .76));
  color: rgb(var(--v-theme-on-surface));
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, .36),
    0 18px 48px rgba(0, 0, 0, .2);
  backdrop-filter: blur(28px) saturate(185%);
}
.search-bar.glass.focused {
  border-color: rgba(var(--v-theme-on-surface), .34);
  background: rgba(var(--v-theme-surface), min(.94, calc(var(--surface-opacity, .76) + .14)));
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, .44),
    0 0 0 3px rgba(var(--v-theme-on-surface), .12),
    0 24px 56px rgba(0, 0, 0, .26);
}
.engine-trigger {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 44px;
  padding: 0 10px 0 12px;
  border: 0;
  border-radius: calc(var(--surface-radius, 12px));
  background: rgba(128, 128, 128, .08);
  color: inherit;
  font: inherit;
  font-size: .86rem;
  font-weight: 620;
  cursor: pointer;
  white-space: nowrap;
  transition: background-color .16s ease, transform .16s ease;
}
.engine-trigger:hover {
  background: rgba(128, 128, 128, .15);
}
.engine-chevron { opacity: .55; }
.search-divider {
  width: 1px;
  height: 24px;
  flex: 0 0 1px;
  margin-inline: 2px 4px;
  background: currentColor;
  opacity: .12;
}
input {
  width: 100%;
  min-width: 0;
  border: 0;
  outline: 0;
  background: transparent;
  color: inherit;
  font: inherit;
  font-size: .98rem;
  letter-spacing: 0;
}
input::placeholder {
  color: currentColor;
  opacity: .68;
}
.clear-btn {
  display: grid;
  width: 30px;
  height: 30px;
  flex: 0 0 30px;
  place-items: center;
  border: 0;
  border-radius: 999px;
  background: transparent;
  color: inherit;
  opacity: .56;
  cursor: pointer;
  transition: opacity .15s ease, transform .15s ease;
}
.clear-btn:hover { opacity: .9; transform: scale(1.08); }
:global(.engine-menu-list) {
  padding: 5px !important;
  border: 1px solid rgba(var(--v-theme-on-surface), .16) !important;
  border-radius: 14px !important;
  background: rgba(var(--v-theme-surface), .94) !important;
  box-shadow: 0 18px 44px rgba(0, 0, 0, .28) !important;
  backdrop-filter: blur(22px) saturate(165%);
}
:global(.engine-menu-list .v-list-item),
:global(.engine-menu-list .v-list-item__overlay) {
  border-radius: 9px !important;
  color: rgba(var(--v-theme-on-surface), .9) !important;
}
:global(.engine-menu-list .v-list-item__prepend .v-icon) {
  opacity: .9 !important;
}
:global(.engine-menu-list.glass) {
  border-color: rgba(var(--v-theme-on-surface), .16) !important;
  background: rgba(var(--v-theme-surface), .88) !important;
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, .32),
    0 18px 44px rgba(0, 0, 0, .2) !important;
  backdrop-filter: blur(26px) saturate(180%);
}
:global(.engine-menu-list.glass .v-list-item) {
  color: rgba(var(--v-theme-on-surface), .9) !important;
}
:global(.engine-menu-list.glass .v-list-item--active) {
  background: rgba(var(--v-theme-on-surface), .09) !important;
  color: rgb(var(--v-theme-on-surface)) !important;
}
.search-submit {
  display: grid;
  width: 44px;
  height: 44px;
  flex: 0 0 44px;
  place-items: center;
  border: 0;
  border-radius: calc(var(--surface-radius, 12px));
  background: rgba(var(--v-theme-on-surface), .09);
  color: inherit;
  cursor: pointer;
  transition: transform .18s cubic-bezier(.22, 1, .36, 1), background-color .18s ease;
}
.search-submit:hover {
  transform: scale(1.04);
  background: rgba(var(--v-theme-on-surface), .16);
}
.search-submit:active {
  transform: scale(.96);
}
@media (max-width: 540px) {
  .engine-name { display: none; }
  .engine-trigger { padding-inline: 9px; }
}
</style>
