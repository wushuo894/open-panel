<script setup>
import { computed, mergeProps, ref } from 'vue'
import { useRouter } from 'vue-router'
import { appState, changeNetwork } from '../stores/app'

const props = defineProps({ hoverOnly: Boolean, onCover: Boolean, editing: Boolean, editLoading: Boolean, saving: Boolean })
const emit = defineEmits(['edit', 'save', 'cancel'])
const router = useRouter()
const networkMenuOpen = ref(false)
const items = [
  { value: 'auto', title: '自动', icon: 'mdi-access-point-network' },
  { value: 'internal', title: '内网', icon: 'mdi-home-outline' },
  { value: 'external', title: '公网', icon: 'mdi-earth' }
]
const classes = computed(() => ({
  'hover-only': props.hoverOnly,
  'menu-open': networkMenuOpen.value,
  'on-cover': props.onCover,
  editing: props.editing
}))
const networkItem = computed(() => items.find(item => item.value === appState.network) || items[0])
</script>

<template>
  <div class="corner-hotspot" :class="classes">
    <div class="corner-controls">
      <v-menu v-model="networkMenuOpen" location="bottom end">
        <template #activator="{ props: menuProps }">
          <v-tooltip :text="`网络环境：${networkItem.title}`" location="bottom">
            <template #activator="{ props: tooltipProps }">
              <v-btn
                v-bind="mergeProps(menuProps, tooltipProps)"
                :icon="networkItem.icon"
                variant="text"
                size="small"
                :aria-label="`网络环境：${networkItem.title}`"
              />
            </template>
          </v-tooltip>
        </template>
        <v-list density="compact" nav>
          <v-list-item
            v-for="item in items"
            :key="item.value"
            :active="appState.network === item.value"
            :prepend-icon="item.icon"
            :title="item.title"
            @click="changeNetwork(item.value)"
          />
        </v-list>
      </v-menu>
      <template v-if="appState.auth.authenticated">
        <v-tooltip v-if="!editing" text="编辑首页卡片" location="bottom">
          <template #activator="{ props: tooltipProps }">
            <v-btn
              v-bind="tooltipProps"
              icon="mdi-pencil-outline"
              variant="text"
              size="small"
              :loading="editLoading"
              aria-label="编辑首页卡片"
              @click="emit('edit')"
            />
          </template>
        </v-tooltip>
        <template v-else>
          <v-tooltip text="取消编辑" location="bottom">
            <template #activator="{ props: tooltipProps }">
              <v-btn v-bind="tooltipProps" icon="mdi-close" variant="text" size="small" aria-label="取消编辑" :disabled="saving" @click="emit('cancel')" />
            </template>
          </v-tooltip>
          <v-tooltip text="保存卡片布局" location="bottom">
            <template #activator="{ props: tooltipProps }">
              <v-btn v-bind="tooltipProps" icon="mdi-content-save-outline" variant="text" size="small" aria-label="保存卡片布局" :loading="saving" @click="emit('save')" />
            </template>
          </v-tooltip>
        </template>
      </template>
      <v-tooltip :text="appState.auth.authenticated ? '设置' : '登录'" location="bottom">
        <template #activator="{ props: tooltipProps }">
          <v-btn
            v-bind="tooltipProps"
            :icon="appState.auth.authenticated ? 'mdi-cog' : 'mdi-login'"
            variant="text"
            size="small"
            :aria-label="appState.auth.authenticated ? '设置' : '登录'"
            @click="router.push(appState.auth.authenticated ? '/settings' : '/login')"
          />
        </template>
      </v-tooltip>
    </div>
  </div>
</template>

<style scoped>
.corner-hotspot {
  position: fixed;
  z-index: 30;
  top: 0;
  right: 0;
  padding-top: max(16px, env(safe-area-inset-top));
  padding-right: max(16px, env(safe-area-inset-right));
}
.corner-controls {
  display: flex;
  align-items: center;
  gap: 4px;
  padding: 5px 6px;
  border: 1px solid rgba(var(--v-theme-on-surface), .15);
  border-radius: 999px;
  background: rgba(var(--v-theme-surface), .66);
  color: rgb(var(--v-theme-on-surface));
  box-shadow:
    inset 0 1px 0 rgba(255,255,255,.26),
    0 10px 28px rgba(0,0,0,.18);
  backdrop-filter: blur(18px) saturate(160%);
  transition: opacity .22s ease, transform .22s cubic-bezier(.22, 1, .36, 1), border-color .2s ease, background-color .2s ease;
}
.corner-controls:hover {
  border-color: rgba(var(--v-theme-on-surface), .26);
  background: rgba(var(--v-theme-surface), .84);
}
.corner-hotspot.editing .corner-controls {
  border-color: rgba(var(--v-theme-primary), .65);
  box-shadow:
    inset 0 1px 0 rgba(255,255,255,.2),
    0 0 0 2px rgba(var(--v-theme-primary), .2),
    0 10px 28px rgba(0,0,0,.22);
}
.corner-controls :deep(.v-btn) {
  color: currentColor;
  border-radius: 999px !important;
  transition: background-color .16s ease, transform .16s ease;
}
.corner-controls :deep(.v-btn .v-btn__overlay),
.corner-controls :deep(.v-btn .v-btn__underlay) {
  border-radius: 999px !important;
}
.corner-controls :deep(.v-btn:hover) {
  background: rgba(var(--v-theme-on-surface), .1);
  transform: scale(1.06);
}
@media (hover: hover) and (pointer: fine) {
  .corner-hotspot.hover-only .corner-controls { opacity: 0; pointer-events: none; transform: translateY(-6px); }
  .corner-hotspot.hover-only:hover .corner-controls,
  .corner-hotspot.hover-only:focus-within .corner-controls,
  .corner-hotspot.hover-only.menu-open .corner-controls,
  .corner-hotspot.hover-only.editing .corner-controls { opacity: 1; pointer-events: auto; transform: none; }
}
@media (max-width: 600px) { .corner-hotspot { padding-top: 10px; padding-right: 10px; } }
</style>
