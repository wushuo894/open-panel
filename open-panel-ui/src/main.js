import { createApp } from 'vue'
import { registerSW } from 'virtual:pwa-register'
import App from './App.vue'
import router from './router'
import vuetify from './plugins/vuetify'
import './styles/main.css'

// 异步资源因版本升级 404 时自动刷新恢复
window.addEventListener('vite:preloadError', () => {
  window.location.reload()
})

// 旧 SW 切换至新 SW 时自动刷新，避免新旧版本资源混用
if ('serviceWorker' in navigator) {
  const hadController = Boolean(navigator.serviceWorker.controller)
  let reloading = false
  navigator.serviceWorker.addEventListener('controllerchange', () => {
    if (!hadController || reloading) return
    reloading = true
    window.location.reload()
  })
}

registerSW({ immediate: true })
createApp(App).use(router).use(vuetify).mount('#app')
