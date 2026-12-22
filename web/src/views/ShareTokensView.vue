<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { apiFetch } from '../api'
import type { Collection, CreatedShareToken, ShareToken } from '../types'

const collections = ref<Collection[]>([])
const selectedId = ref<number | null>(null)
const tokens = ref<ShareToken[]>([])
const loadingCollections = ref(true)
const loadingTokens = ref(false)
const error = ref('')
const collectionError = ref('')
const creating = ref(false)
const revoking = ref<number | null>(null)
const expiresAt = ref('')
const oneTimeToken = ref<CreatedShareToken | null>(null)
const copied = ref('')
const baseURL = window.location.origin
const tokenLinks = computed(() => oneTimeToken.value ? [
  { name: 'Clash', url: `${baseURL}/share/${oneTimeToken.value.token}/clash` },
  { name: 'V2RayN', url: `${baseURL}/share/${oneTimeToken.value.token}/v2rayn` },
] : [])

async function loadCollections() {
  loadingCollections.value = true
  collectionError.value = ''
  try {
    const response = await apiFetch('/api/collections')
    if (!response.ok) throw new Error('集合列表加载失败，请重试。')
    collections.value = await response.json() as Collection[]
    if (selectedId.value === null && collections.value.length) selectedId.value = collections.value[0].id
  } catch (cause) { collectionError.value = cause instanceof Error ? cause.message : '无法连接到服务，请稍后重试。' }
  finally { loadingCollections.value = false }
}
async function loadTokens() {
  if (selectedId.value === null) { tokens.value = []; return }
  loadingTokens.value = true
  error.value = ''
  try {
    const response = await apiFetch(`/api/collections/${selectedId.value}/share-tokens`)
    if (!response.ok) throw new Error('分享 token 加载失败，请重试。')
    tokens.value = await response.json() as ShareToken[]
  } catch (cause) { error.value = cause instanceof Error ? cause.message : '无法连接到服务，请稍后重试。' }
  finally { loadingTokens.value = false }
}
watch(selectedId, () => { oneTimeToken.value = null; void loadTokens() })
onMounted(() => { void loadCollections() })
function isExpired(item: ShareToken) { return item.expiresAt !== null && Date.parse(item.expiresAt) <= Date.now() }
function status(item: ShareToken) { return item.revokedAt ? '已撤销' : isExpired(item) ? '已过期' : '有效' }
function formatDate(value: string | null) { return value ? new Date(value).toLocaleString() : '永不过期' }
async function createToken() {
  if (creating.value || selectedId.value === null) return
  creating.value = true; error.value = ''; oneTimeToken.value = null; copied.value = ''
  try {
    const response = await apiFetch(`/api/collections/${selectedId.value}/share-tokens`, {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ expiresAt: expiresAt.value ? new Date(expiresAt.value).toISOString() : null }),
    })
    if (!response.ok) {
      const payload = await response.json().catch(() => null)
      error.value = payload?.error?.message ?? '创建 token 失败，请重试。'; return
    }
    oneTimeToken.value = await response.json() as CreatedShareToken
    expiresAt.value = ''
    await loadTokens()
  } catch { error.value = '无法连接到服务，请稍后重试。' }
  finally { creating.value = false }
}
function closeOneTime() { oneTimeToken.value = null; copied.value = '' }
async function copyLink(name: string, url: string) {
  try { await navigator.clipboard.writeText(url); copied.value = name }
  catch { error.value = '复制失败，请检查浏览器剪贴板权限。' }
}
async function revoke(item: ShareToken) {
  if (revoking.value !== null || !window.confirm('撤销此 token 后，相关分享链接将立即失效。继续？')) return
  revoking.value = item.id; error.value = ''
  try {
    const response = await apiFetch(`/api/collections/${item.collectionId}/share-tokens/${item.id}`, { method: 'DELETE' })
    if (!response.ok) { error.value = response.status === 404 ? '该 token 已不存在，请刷新列表。' : '撤销失败，请重试。'; return }
    await loadTokens()
  } catch { error.value = '无法连接到服务，请稍后重试。' }
  finally { revoking.value = null }
}
</script>

<template>
  <section class="subscriptions-view token-view">
    <div class="view-heading"><div><div class="view-kicker">SUBFORGE / 04</div><h1>分享 token</h1><p>为集合创建可撤销的只读分享链接。</p></div></div>
    <p v-if="error" class="notice notice-error" role="alert">{{ error }} <button class="text-button" type="button" @click="loadTokens">重试</button></p>
    <div v-if="loadingCollections" class="list-state" role="status"><span class="loading-mark"></span>正在加载集合</div>
    <div v-else-if="collectionError" class="list-state list-error" role="alert">{{ collectionError }} <button class="text-button" type="button" @click="loadCollections">重试</button></div>
    <div v-else-if="!collections.length" class="empty-state"><h2>还没有集合</h2><p>先创建集合，再为其生成分享链接。</p></div>
    <template v-else>
      <div class="token-toolbar"><label for="token-collection">集合</label><select id="token-collection" v-model.number="selectedId"><option v-for="item in collections" :key="item.id" :value="item.id">{{ item.name }}</option></select></div>
      <form class="token-create" @submit.prevent="createToken"><label for="token-expiry">过期时间 <span>留空表示永不过期</span></label><div><input id="token-expiry" v-model="expiresAt" type="datetime-local" /><button class="primary-button" type="submit" :disabled="creating || selectedId === null">{{ creating ? '正在创建…' : '创建 token' }}</button></div></form>
      <section v-if="oneTimeToken" class="one-time-panel" aria-label="一次性分享链接"><header><div><h2>分享链接已创建</h2><p>完整链接仅显示这一次。关闭后无法再次查看。</p></div><button class="icon-button" type="button" aria-label="关闭一次性链接" @click="closeOneTime">×</button></header><div v-for="link in tokenLinks" :key="link.name" class="token-link"><label>{{ link.name }}</label><code>{{ link.url }}</code><button class="secondary-button" type="button" @click="copyLink(link.name, link.url)">{{ copied === link.name ? '已复制' : '复制' }}</button></div></section>
      <div v-if="loadingTokens" class="list-state" role="status"><span class="loading-mark"></span>正在加载 token</div>
      <div v-else-if="!tokens.length" class="empty-state token-empty"><h2>还没有 token</h2><p>创建后可在此管理有效期与撤销状态。</p></div>
      <div v-else class="table-wrap"><table class="subscription-table token-table"><thead><tr><th>创建时间</th><th>过期时间</th><th>状态</th><th class="row-actions">操作</th></tr></thead><tbody><tr v-for="item in tokens" :key="item.id"><td>{{ formatDate(item.createdAt) }}</td><td>{{ formatDate(item.expiresAt) }}</td><td><span class="token-status" :class="`token-${status(item)}`">{{ status(item) }}</span></td><td class="row-actions"><button class="text-button danger-text" type="button" :disabled="status(item) !== '有效' || revoking === item.id" @click="revoke(item)">{{ revoking === item.id ? '正在撤销…' : '撤销' }}</button></td></tr></tbody></table></div>
    </template>
  </section>
</template>
