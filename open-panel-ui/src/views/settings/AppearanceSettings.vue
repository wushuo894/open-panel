<script setup>
import { computed, ref } from 'vue'
import { api } from '../../lib/api'
import { appUrl } from '../../lib/paths'

const props = defineProps({
  config: { type: Object, required: true }
})
const emit = defineEmits(['message', 'error'])

const uploadingBackground = ref(false)

const sortedGroups = computed(() => [...(props.config.groups || [])]
  .sort((left, right) => (left.sort ?? 0) - (right.sort ?? 0)))
const coverGroupId = computed({
  get: () => props.config.page.cover.groupIds?.[0] || null,
  set: value => { props.config.page.cover.groupIds = value ? [value] : [] }
})
const wallpaperText = computed({
  get: () => props.config.page.cover.wallpapers.join('\n') || '',
  set: value => { props.config.page.cover.wallpapers = value.split('\n').map(item => item.trim()).filter(Boolean) }
})
const previewWallpaper = computed(() => appUrl(props.config.page.cover.wallpapers?.[0] || props.config.site.background || ''))
const footerText = computed({
  get: () => props.config.page.footer.lines.join('\n') || '',
  set: value => { props.config.page.footer.lines = value.split('\n').slice(0, 4) }
})

// 上传背景图并将新资源放到壁纸列表首位。
async function uploadBackground(value) {
  const file = Array.isArray(value) ? value[0] : value
  if (!file) return
  uploadingBackground.value = true
  const body = new FormData()
  body.append('file', file)
  try {
    const result = await api('/api/admin/assets/background', { method: 'POST', body })
    props.config.page.cover.wallpapers = [result.url, ...props.config.page.cover.wallpapers.filter(url => url !== result.url)]
    props.config.site.background = result.url
    emit('message', '背景图片已上传并设为当前壁纸，点击保存后生效')
  } catch (requestError) {
    emit('error', requestError.message)
  } finally {
    uploadingBackground.value = false
  }
}
</script>

<template>
  <section class="settings-section">
    <div class="section-heading"><div><h2>站点与页面</h2><p>名称、主题与首页呈现方式</p></div></div>
    <div class="form-grid">
      <v-text-field v-model="config.site.title" label="网站标题" />
      <v-text-field v-model="config.site.icon" label="网站图标 URL" />
      <v-select v-model="config.site.theme" label="主题" :items="[{title:'跟随系统',value:'system'},{title:'浅色',value:'light'},{title:'深色',value:'dark'}]" />
      <v-select v-model="config.page.mode" label="页面模式" :items="[{title:'大封面模式',value:'cover'},{title:'列表模式',value:'list'}]" />
      <v-select v-model="config.page.groupLayout" label="卡片组布局" :items="[{title:'纵向分组',value:'sections'},{title:'Tabs 切换',value:'tabs'}]" />
      <v-select v-model="config.page.snowEffect" label="节日雪花" :items="[{title:'自动（12/1 – 1/1）',value:'auto'},{title:'始终开启',value:'on'},{title:'关闭',value:'off'}]" />
      <div class="site-page-switches">
        <v-switch v-if="config.page.groupLayout === 'tabs'" v-model="config.page.tabsShowAll" label="显示“全部”标签" color="primary" hide-details />
        <v-switch v-model="config.site.cornerControlsHoverOnly" label="右上角按钮仅悬停时显示" color="primary" hide-details />
      </div>
    </div>
  </section>

  <section class="settings-section">
    <div class="section-heading"><div><h2>卡片与搜索框</h2><p>统一调整首页导航控件的外观</p></div><v-switch v-model="config.page.searchVisible" label="显示搜索框" color="primary" hide-details /></div>
    <div class="form-grid">
      <v-slider v-model="config.page.surfaceTransparency" label="透明度" :min="0" :max="0.9" :step="0.05" thumb-label />
      <v-slider v-model="config.page.surfaceRadius" label="圆角（px）" :min="0" :max="32" :step="1" thumb-label />
    </div>
  </section>

  <section class="settings-section">
    <div class="section-heading"><div><h2>Banner</h2><p>首页时间、标题和一句话</p></div><v-switch v-model="config.page.banner.visible" label="显示" color="primary" hide-details /></div>
    <div class="form-grid">
      <v-switch v-model="config.page.banner.showTime" label="显示时间" color="primary" hide-details />
      <v-switch v-model="config.page.banner.showSeconds" label="精确到秒" color="primary" hide-details />
      <v-switch v-model="config.page.banner.showDate" label="显示日期" color="primary" hide-details />
      <v-switch v-model="config.page.banner.showWeekday" label="显示周几" color="primary" hide-details />
      <v-switch v-model="config.page.banner.showTitle" label="显示自定义标题" color="primary" hide-details />
      <v-switch v-model="config.page.banner.showQuote" label="显示自定义一句话" color="primary" hide-details />
      <v-text-field v-model="config.page.banner.title" label="Banner 标题" />
      <v-text-field v-model="config.page.banner.quote" label="自定义一句话" />
    </div>
  </section>

  <section class="settings-section">
    <div class="section-heading"><div><h2>壁纸</h2><p>上传图片或每行填写一个 URL，多张时自动轮换</p></div></div>
    <div class="background-upload">
      <span
        class="background-preview"
        :style="{
          backgroundImage: `linear-gradient(rgba(8, 12, 11, ${config.site.backgroundOverlay}), rgba(8, 12, 11, ${config.site.backgroundOverlay})), url(${previewWallpaper})`
        }"
      />
      <v-file-input
        label="上传背景图片"
        accept=".avif,.png,.webp,.jpg,.jpeg,.gif"
        prepend-icon="mdi-image-plus-outline"
        :loading="uploadingBackground"
        hint="AVIF、PNG、WebP、JPG、JPEG 或 GIF，最大 20 MB"
        persistent-hint
        @update:model-value="uploadBackground"
      />
    </div>
    <v-textarea v-model="wallpaperText" label="壁纸列表" rows="4" />
    <div class="form-grid">
      <v-slider v-model="config.site.backgroundOverlay" label="壁纸遮罩" :min="0" :max="0.9" :step="0.05" thumb-label />
      <v-number-input v-model="config.page.cover.intervalSeconds" label="轮换间隔（秒）" :min="5" :max="3600" />
      <v-select v-model="coverGroupId" label="封面中显示的分组" :items="sortedGroups" item-title="title" item-value="id" clearable />
    </div>
  </section>

  <section class="settings-section">
    <div class="section-heading"><div><h2>页脚</h2><p>最多显示四行文字</p></div><v-switch v-model="config.page.footer.visible" label="显示" color="primary" hide-details /></div>
    <v-textarea v-model="footerText" label="页脚文字" rows="4" counter="4" />
  </section>
</template>

<style scoped>
.settings-section { padding-block: 28px; border-bottom: 1px solid rgba(var(--v-theme-on-surface),.09); }
.section-heading { display: flex; align-items: center; justify-content: space-between; gap: 20px; margin-bottom: 22px; }
.section-heading h2 { margin: 0; font-size: 1.08rem; letter-spacing: 0; }
.section-heading p { margin: 5px 0 0; color: rgba(var(--v-theme-on-surface),.56); font-size: .84rem; }
.form-grid { display: grid; grid-template-columns: repeat(2, minmax(0,1fr)); gap: 4px 16px; }
.site-page-switches { display: grid; grid-column: 1 / -1; grid-template-columns: repeat(2, minmax(0, 1fr)); align-items: center; gap: 8px 24px; }
.background-upload { display: grid; grid-template-columns: minmax(180px, 320px) 1fr; align-items: center; gap: 18px; margin-bottom: 18px; }
.background-preview { width: 100%; aspect-ratio: 16 / 9; border-radius: 8px; background-color: rgba(var(--v-theme-on-surface),.08); background-position: center; background-size: cover; }
@media (max-width: 820px) {
  .form-grid { grid-template-columns: minmax(0, 1fr); }
  .background-upload { grid-template-columns: minmax(0, 1fr); }
  .site-page-switches { grid-template-columns: minmax(0, 1fr); }
}
@media (max-width: 540px) {
  .section-heading { align-items: flex-start; flex-direction: column; }
  .theme-color-control { grid-template-columns: 44px minmax(0,1fr); }
  .theme-color-swatch { width: 44px; height: 44px; }
  .theme-color-control .v-btn { grid-column: 1 / -1; }
}
</style>
