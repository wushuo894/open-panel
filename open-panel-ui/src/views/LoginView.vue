<script setup>
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { api, setToken } from '../lib/api'
import { appUrl } from '../lib/paths'
import { appState, loadAuth } from '../stores/app'

const router = useRouter()
const REMEMBERED_LOGIN_KEY = 'open-panel-remembered-login'
const rememberedLogin = loadRememberedLogin()
const form = ref({ username: rememberedLogin.username || '', password: rememberedLogin.password || '' })
const rememberPassword = ref(Boolean(rememberedLogin.password))
const loading = ref(false)
const error = ref('')
const showPassword = ref(false)
const initialized = computed(() => appState.auth.initialized)
const authPageEl = ref(null)

let targetX = 50
let targetY = 38
let curX = 50
let curY = 38
let rafId = 0

function tickAurora() {
  curX += (targetX - curX) * 0.08
  curY += (targetY - curY) * 0.08
  const el = authPageEl.value
  if (el) {
    const hueA = Math.round(198 + (curX / 100) * 86)
    const hueB = Math.round(288 - (curY / 100) * 64)
    el.style.setProperty('--aurora-x', `${curX.toFixed(2)}%`)
    el.style.setProperty('--aurora-y', `${curY.toFixed(2)}%`)
    el.style.setProperty('--aurora-hue-a', `${hueA}`)
    el.style.setProperty('--aurora-hue-b', `${hueB}`)
  }
  if (Math.abs(targetX - curX) > 0.08 || Math.abs(targetY - curY) > 0.08) {
    rafId = requestAnimationFrame(tickAurora)
  } else {
    rafId = 0
  }
}

function handlePointerMove(event) {
  const width = window.innerWidth || 1
  const height = window.innerHeight || 1
  targetX = Math.max(0, Math.min(100, (event.clientX / width) * 100))
  targetY = Math.max(0, Math.min(100, (event.clientY / height) * 100))
  if (!rafId) rafId = requestAnimationFrame(tickAurora)
}

function loadRememberedLogin() {
  try {
    const value = JSON.parse(localStorage.getItem(REMEMBERED_LOGIN_KEY) || '{}')
    return typeof value === 'object' && value ? value : {}
  } catch {
    localStorage.removeItem(REMEMBERED_LOGIN_KEY)
    return {}
  }
}

function updateRememberPassword(value) {
  rememberPassword.value = value
  if (!value) localStorage.removeItem(REMEMBERED_LOGIN_KEY)
}

function saveRememberedLogin() {
  if (!rememberPassword.value) {
    localStorage.removeItem(REMEMBERED_LOGIN_KEY)
    return
  }
  localStorage.setItem(REMEMBERED_LOGIN_KEY, JSON.stringify({
    username: form.value.username,
    password: form.value.password
  }))
}

onMounted(async () => {
  window.addEventListener('pointermove', handlePointerMove, { passive: true })
  try {
    await loadAuth()
    if (appState.auth.authenticated) router.replace('/settings')
  } catch (e) { error.value = e.message }
})

onBeforeUnmount(() => {
  window.removeEventListener('pointermove', handlePointerMove)
  if (rafId) cancelAnimationFrame(rafId)
})

async function submit() {
  error.value = ''
  loading.value = true
  try {
    const data = await api(initialized.value ? '/api/auth/login' : '/api/auth/setup', {
      method: 'POST', body: JSON.stringify(form.value)
    })
    setToken(data.token)
    saveRememberedLogin()
    appState.auth.authenticated = true
    router.replace('/settings')
  } catch (e) { error.value = e.message }
  finally { loading.value = false }
}
</script>

<template>
  <main ref="authPageEl" class="auth-page">
    <div class="auth-aurora" aria-hidden="true" />
    <div class="auth-grid" aria-hidden="true" />
    <router-link class="back-link" to="/" aria-label="返回导航页">
      <v-icon icon="mdi-arrow-left" size="18" />
      <span>返回首页</span>
    </router-link>

    <section class="auth-shell">
      <aside class="auth-showcase">
        <div class="showcase-top">
          <img :src="appUrl('icons/icon.svg')" alt="" class="showcase-logo" />
          <span class="showcase-badge">Self-Hosted Console</span>
        </div>
        <div class="showcase-copy">
          <h2>Open Panel</h2>
          <p>把常用服务、容器状态与系统监控凝聚在一处轻盈优雅的控制台中。</p>
        </div>
        <div class="showcase-chips">
          <span><v-icon icon="mdi-docker" size="15" class="chip-sky" /> Docker 实时掌控</span>
          <span><v-icon icon="mdi-lan-connect" size="15" class="chip-violet" /> 内外网智能切换</span>
          <span><v-icon icon="mdi-shield-check-outline" size="15" class="chip-emerald" /> 精细安全策略</span>
        </div>
      </aside>

      <div class="auth-panel">
        <div class="panel-heading">
          <img :src="appUrl('icons/icon.svg')" alt="" class="mobile-logo" />
          <h1>{{ initialized ? '欢迎回来' : '初始化 Open Panel' }}</h1>
          <p>{{ initialized ? '登录管理员账号以管理导航、外观与系统服务' : '创建你的第一个管理员账号即可开启面板' }}</p>
        </div>
        <v-alert v-if="error" type="error" variant="tonal" density="compact">{{ error }}</v-alert>
        <form autocomplete="on" @submit.prevent="submit">
          <v-text-field
            v-model="form.username"
            label="用户名"
            name="username"
            autocomplete="username"
            prepend-inner-icon="mdi-account-outline"
            required
          />
          <v-text-field
            v-model="form.password"
            label="密码"
            name="password"
            :type="showPassword ? 'text' : 'password'"
            :autocomplete="initialized ? 'current-password' : 'new-password'"
            prepend-inner-icon="mdi-lock-outline"
            :append-inner-icon="showPassword ? 'mdi-eye-off-outline' : 'mdi-eye-outline'"
            required
            @click:append-inner="showPassword = !showPassword"
          />
          <div class="form-options">
            <v-checkbox
              :model-value="rememberPassword"
              label="记住登录凭据"
              density="compact"
              hide-details
              @update:model-value="updateRememberPassword"
            />
          </div>
          <v-btn block size="large" type="submit" class="submit-btn" :loading="loading">
            {{ initialized ? '进入控制台' : '创建管理员' }}
            <v-icon icon="mdi-arrow-right" end size="18" />
          </v-btn>
        </form>
      </div>
    </section>
  </main>
</template>

<style scoped>
.auth-page {
  --aurora-x: 50%;
  --aurora-y: 38%;
  --aurora-hue-a: 214;
  --aurora-hue-b: 282;
  --brand-accent: #0ea5e9;
  --brand-accent-2: #8b5cf6;
  position: relative;
  min-height: 100svh;
  display: grid;
  place-items: center;
  padding: 24px;
  overflow: hidden;
  background: rgb(var(--v-theme-background));
}
.auth-aurora {
  position: fixed;
  z-index: 0;
  inset: -12%;
  pointer-events: none;
  background:
    radial-gradient(640px circle at var(--aurora-x) var(--aurora-y), hsla(var(--aurora-hue-a), 92%, 62%, .22), transparent 62%),
    radial-gradient(760px circle at calc(100% - var(--aurora-x)) calc(100% - var(--aurora-y)), hsla(var(--aurora-hue-b), 86%, 64%, .18), transparent 64%),
    radial-gradient(520px circle at 16% 84%, hsla(332, 84%, 64%, .13), transparent 60%);
  filter: blur(44px);
}
.auth-grid {
  position: fixed;
  z-index: 0;
  inset: 0;
  pointer-events: none;
  background-image: radial-gradient(rgba(var(--v-theme-on-surface), .08) 1px, transparent 1px);
  background-size: 24px 24px;
  mask-image: radial-gradient(ellipse 80% 72% at 50% 45%, #000 35%, transparent 100%);
}
.back-link {
  position: fixed;
  z-index: 5;
  top: 20px;
  left: 20px;
  display: inline-flex;
  align-items: center;
  gap: 8px;
  height: 40px;
  padding: 0 15px;
  border: 1px solid rgba(var(--v-theme-on-surface), .11);
  border-radius: 999px;
  background: rgba(var(--v-theme-surface), .52);
  color: rgb(var(--v-theme-on-surface));
  font-size: .86rem;
  font-weight: 560;
  text-decoration: none;
  backdrop-filter: blur(20px) saturate(165%);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, .24), 0 8px 24px rgba(0, 0, 0, .06);
  transition: transform .18s ease, border-color .18s ease, background-color .18s ease;
}
.back-link:hover {
  transform: translateX(-2px);
  border-color: rgba(var(--v-theme-on-surface), .24);
  background: rgba(var(--v-theme-surface), .76);
}
.auth-shell {
  position: relative;
  z-index: 2;
  display: grid;
  grid-template-columns: 1.04fr 1fr;
  width: min(860px, 100%);
  overflow: hidden;
  border: 1px solid rgba(var(--v-theme-on-surface), .11);
  border-radius: 24px;
  background: rgba(var(--v-theme-surface), .52);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, .28),
    0 28px 80px rgba(8, 14, 24, .14);
  backdrop-filter: blur(28px) saturate(170%);
  animation: panel-fade-up .45s cubic-bezier(.22, 1, .36, 1) both;
}
.auth-showcase {
  position: relative;
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  gap: 28px;
  padding: 38px 36px;
  color: rgb(var(--v-theme-on-surface));
  border-right: 1px solid rgba(var(--v-theme-on-surface), .08);
  background:
    radial-gradient(circle at 12% 14%, rgba(14, 165, 233, .14), transparent 54%),
    radial-gradient(circle at 90% 88%, rgba(139, 92, 246, .14), transparent 56%),
    radial-gradient(circle at 74% 18%, rgba(236, 72, 153, .08), transparent 46%),
    rgba(var(--v-theme-on-surface), .025);
}
.showcase-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}
.showcase-logo {
  width: 54px;
  height: 54px;
  border-radius: 15px;
  box-shadow: 0 10px 26px rgba(15, 23, 42, .14);
}
.showcase-badge {
  padding: 5px 12px;
  border: 1px solid rgba(var(--v-theme-on-surface), .12);
  border-radius: 999px;
  background: rgba(var(--v-theme-surface), .54);
  font-size: .74rem;
  font-weight: 600;
  letter-spacing: .04em;
  color: rgba(var(--v-theme-on-surface), .74);
  backdrop-filter: blur(12px);
}
.showcase-copy h2 {
  margin: 0;
  font-size: 2.05rem;
  font-weight: 780;
  letter-spacing: -.025em;
}
.showcase-copy p {
  margin: 12px 0 0;
  color: rgba(var(--v-theme-on-surface), .66);
  font-size: .92rem;
  line-height: 1.65;
}
.showcase-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.showcase-chips span {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 6px 12px;
  border: 1px solid rgba(var(--v-theme-on-surface), .1);
  border-radius: 999px;
  background: rgba(var(--v-theme-surface), .48);
  font-size: .76rem;
  font-weight: 540;
  color: rgba(var(--v-theme-on-surface), .82);
  backdrop-filter: blur(10px);
}
.chip-sky { color: #0ea5e9; }
.chip-violet { color: #8b5cf6; }
.chip-emerald { color: #10b981; }
.auth-panel {
  display: grid;
  align-content: center;
  gap: 20px;
  padding: 40px 36px;
}
.mobile-logo {
  display: none;
  width: 50px;
  height: 50px;
  margin-bottom: 12px;
  border-radius: 14px;
  box-shadow: 0 8px 20px rgba(15, 23, 42, .12);
}
.panel-heading h1 { margin: 0; font-size: 1.64rem; font-weight: 760; letter-spacing: -.018em; }
.panel-heading p { margin: 7px 0 0; color: rgba(var(--v-theme-on-surface), .58); font-size: .88rem; line-height: 1.5; }
form { display: grid; gap: 6px; }
form :deep(.v-field--focused .v-field__outline) {
  color: var(--brand-accent-2) !important;
}
form :deep(.v-field--focused .v-label) {
  color: var(--brand-accent-2) !important;
}
.form-options { margin: -4px 0 8px; }
.form-options :deep(.v-selection-control--dirty .v-selection-control__input > .v-icon) {
  color: var(--brand-accent-2) !important;
}
.submit-btn {
  height: 48px !important;
  border: 0 !important;
  background: linear-gradient(135deg, var(--brand-accent), var(--brand-accent-2)) !important;
  color: #ffffff !important;
  font-size: .95rem;
  font-weight: 640;
  letter-spacing: .01em;
  box-shadow: 0 10px 26px rgba(99, 102, 241, .3) !important;
  transition: transform .18s ease, box-shadow .18s ease, filter .18s ease;
}
.submit-btn:hover {
  transform: translateY(-1px);
  filter: brightness(1.05);
  box-shadow: 0 14px 32px rgba(99, 102, 241, .38) !important;
}
@media (max-width: 780px) {
  .auth-shell { grid-template-columns: 1fr; width: min(440px, 100%); }
  .auth-showcase { display: none; }
  .mobile-logo { display: block; }
  .auth-panel { padding: 32px 24px; }
  .back-link span { display: none; }
  .back-link { width: 40px; padding: 0; justify-content: center; }
}
</style>
