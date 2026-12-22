<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { apiFetch, refreshSession, setUnauthorizedHandler } from './api'
import SubscriptionsView from './views/SubscriptionsView.vue'
import CollectionsView from './views/CollectionsView.vue'
import ShareTokensView from './views/ShareTokensView.vue'
import PreviewView from './views/PreviewView.vue'

const sections = ['订阅', '集合', '算子', '分享 token', '预览']
const activeSection = ref(sections[0])
const authenticated = ref(false)
const checking = ref(true)
const password = ref('')
const submitting = ref(false)
const error = ref('')

setUnauthorizedHandler(() => {
  authenticated.value = false
  activeSection.value = sections[0]
})

async function checkSession() {
  checking.value = true
  try {
    const status = await refreshSession()
    authenticated.value = status.authenticated
  } catch {
    authenticated.value = false
    error.value = '无法连接到服务，请稍后重试。'
  } finally {
    checking.value = false
  }
}

async function login() {
  submitting.value = true
  error.value = ''
  try {
    const response = await apiFetch('/api/auth/login', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ password: password.value }),
    })
    if (!response.ok) {
      error.value = response.status === 401 ? '密码不正确。' : '登录失败，请重试。'
      return
    }
    password.value = ''
    const status = await refreshSession()
    authenticated.value = status.authenticated
    if (!authenticated.value) error.value = '登录状态未能建立，请重试。'
  } catch {
    error.value = '无法连接到服务，请稍后重试。'
  } finally {
    submitting.value = false
  }
}

async function logout() {
  try {
    const response = await apiFetch('/api/auth/logout', { method: 'POST' })
    if (response.ok) {
      authenticated.value = false
      activeSection.value = sections[0]
    } else {
      error.value = '注销失败，请重试。'
    }
  } catch {
    error.value = '无法连接到服务，请稍后重试。'
  }
}

onMounted(checkSession)
</script>

<template>
  <div class="app-shell">
    <header class="topbar">
      <a class="brand" href="/" aria-label="SubForge 首页"><span class="brand-mark">S</span>SubForge</a>
      <div class="topbar-end">
        <span v-if="authenticated" class="session-label"><span class="status-dot"></span>已登录</span>
        <button v-if="authenticated" class="logout-button" type="button" @click="logout">注销</button>
      </div>
    </header>

    <template v-if="authenticated">
      <aside class="sidebar" aria-label="主导航">
        <div class="nav-caption">工作区</div>
        <button
          v-for="(section, index) in sections"
          :key="section"
          class="nav-item"
          :class="{ active: activeSection === section }"
          type="button"
          @click="activeSection = section"
        >
          <span class="nav-index">0{{ index + 1 }}</span>
          <span>{{ section }}</span>
        </button>
        <div class="sidebar-foot"><span class="status-dot"></span>服务运行中</div>
      </aside>
      <main class="main-content">
        <div class="breadcrumb">工作区 <span>/</span> {{ activeSection }}</div>
        <SubscriptionsView v-if="activeSection === '订阅'" />
        <CollectionsView v-else-if="activeSection === '集合'" />
        <ShareTokensView v-else-if="activeSection === '分享 token'" />
        <PreviewView v-else-if="activeSection === '预览'" />
        <section v-else class="placeholder-view">
          <div class="view-kicker">SUBFORGE / {{ String(sections.indexOf(activeSection) + 1).padStart(2, '0') }}</div>
          <h1>{{ activeSection }}</h1>
          <p>此视图将在后续任务中实现。</p>
          <div class="placeholder-line"></div>
        </section>
      </main>
    </template>

    <main v-else class="login-stage">
      <section v-if="checking" class="login-panel status-panel">
        <span class="loading-mark"></span><p>正在检查登录状态</p>
      </section>
      <section v-else class="login-panel">
        <div class="view-kicker">ADMIN ACCESS</div>
        <h1>登录 SubForge</h1>
        <p class="login-copy">输入管理员密码以继续。</p>
        <form class="login-form" @submit.prevent="login">
          <label for="password">管理员密码</label>
          <input id="password" v-model="password" type="password" autocomplete="current-password" required />
          <p v-if="error" class="form-error" role="alert">{{ error }}</p>
          <button class="submit-button" type="submit" :disabled="submitting || !password">
            {{ submitting ? '正在登录…' : '登录' }}<span aria-hidden="true">→</span>
          </button>
        </form>
      </section>
      <div class="login-aside"><span>SUBFORGE</span><span>订阅管理与输出控制台</span></div>
    </main>
  </div>
</template>
