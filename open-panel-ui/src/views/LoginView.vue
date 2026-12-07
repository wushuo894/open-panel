<script setup>
import { computed, onMounted, ref } from 'vue'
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
  try {
    await loadAuth()
    if (appState.auth.authenticated) router.replace('/settings')
  } catch (e) { error.value = e.message }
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
  <main class="auth-page">
    <div class="auth-aurora" aria-hidden="true" />
    <router-link class="back-link" to="/" aria-label="返回导航页">
      <v-icon icon="mdi-arrow-left" size="20" />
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
          <span><v-icon icon="mdi-docker" size="15" /> Docker 实时掌控</span>
          <span><v-icon icon="mdi-lan-connect" size="15" /> 内外网智能切换</span>
          <span><v-icon icon="mdi-shield-check-outline" size="15" /> 精细安全策略</span>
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
              color="primary"
              density="compact"
              hide-details
              @update:model-value="updateRememberPassword"
            />
          </div>
          <v-btn block color="secondary" size="large" type="submit" class="submit-btn" :loading="loading">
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
  inset: -20%;
  background:
    radial-gradient(circle at 22% 24%, rgba(var(--v-theme-primary), .24), transparent 36%),
    radial-gradient(circle at 78% 72%, rgba(var(--v-theme-info), .22), transparent 38%),
    radial-gradient(circle at 54% 90%, rgba(var(--v-theme-secondary), .14), transparent 34%);
  filter: blur(42px);
  pointer-events: none;
  animation: aurora-drift 16s ease-in-out infinite;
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
  padding: 0 14px;
  border: 1px solid rgba(var(--v-theme-on-surface),.12);
  border-radius: 999px;
  background: rgba(var(--v-theme-surface), .74);
  color: inherit;
  font-size: .86rem;
  font-weight: 560;
  text-decoration: none;
  backdrop-filter: blur(16px);
  box-shadow: 0 6px 20px rgba(0, 0, 0, .08);
  transition: transform .18s ease, border-color .18s ease, background-color .18s ease;
}
.back-link:hover {
  transform: translateX(-2px);
  border-color: rgba(var(--v-theme-primary), .45);
  background: rgba(var(--v-theme-surface), .94);
}
.auth-shell {
  position: relative;
  z-index: 2;
  display: grid;
  grid-template-columns: 1.05fr 1fr;
  width: min(860px, 100%);
  overflow: hidden;
  border: 1px solid rgba(var(--v-theme-on-surface), .11);
  border-radius: 24px;
  background: rgba(var(--v-theme-surface), .84);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, .24),
    0 32px 90px rgba(8, 14, 12, .22);
  backdrop-filter: blur(26px) saturate(165%);
  animation: panel-fade-up .45s cubic-bezier(.22, 1, .36, 1) both;
}
.auth-showcase {
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  gap: 28px;
  padding: 38px 36px;
  color: #f4f7f5;
  background:
    radial-gradient(circle at 15% 15%, rgba(var(--v-theme-secondary), .32), transparent 52%),
    radial-gradient(circle at 90% 85%, rgba(var(--v-theme-info), .35), transparent 55%),
    linear-gradient(155deg, #131c1e 0%, #0e1417 100%);
}
.showcase-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}
.showcase-logo {
  width: 52px;
  height: 52px;
  border-radius: 14px;
  box-shadow: 0 10px 26px rgba(0, 0, 0, .32);
}
.showcase-badge {
  padding: 5px 12px;
  border: 1px solid rgba(255, 255, 255, .18);
  border-radius: 999px;
  background: rgba(255, 255, 255, .08);
  font-size: .74rem;
  font-weight: 600;
  letter-spacing: .04em;
  color: rgba(255, 255, 255, .86);
}
.showcase-copy h2 {
  margin: 0;
  font-size: 2rem;
  font-weight: 780;
  letter-spacing: -.02em;
}
.showcase-copy p {
  margin: 12px 0 0;
  color: rgba(255, 255, 255, .72);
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
  padding: 6px 11px;
  border: 1px solid rgba(255, 255, 255, .14);
  border-radius: 999px;
  background: rgba(255, 255, 255, .07);
  font-size: .76rem;
  color: rgba(255, 255, 255, .88);
}
.auth-panel {
  display: grid;
  align-content: center;
  gap: 20px;
  padding: 40px 36px;
}
.mobile-logo {
  display: none;
  width: 48px;
  height: 48px;
  margin-bottom: 12px;
  border-radius: 12px;
}
.panel-heading h1 { margin: 0; font-size: 1.62rem; font-weight: 760; letter-spacing: -.015em; }
.panel-heading p { margin: 7px 0 0; color: rgba(var(--v-theme-on-surface),.58); font-size: .88rem; line-height: 1.5; }
form { display: grid; gap: 6px; }
.form-options { margin: -4px 0 8px; }
.submit-btn {
  height: 48px !important;
  font-size: .95rem;
  box-shadow: 0 8px 24px rgba(var(--v-theme-secondary), .32);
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
