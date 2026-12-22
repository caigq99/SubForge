<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { apiFetch } from '../api'
import SubscriptionForm from '../components/SubscriptionForm.vue'
import type { APIError, Subscription } from '../types'

const items = ref<Subscription[]>([])
const loading = ref(true)
const loadError = ref('')
const editing = ref<Subscription | null>(null)
const creating = ref(false)
const saving = ref(false)
const fieldErrors = ref<Record<string, string>>({})
const formError = ref('')
const notice = ref('')

async function load() {
  loading.value = true
  loadError.value = ''
  try {
    const response = await apiFetch('/api/subscriptions')
    if (!response.ok) throw new Error('订阅列表加载失败，请重试。')
    items.value = await response.json() as Subscription[]
  } catch (error) {
    loadError.value = error instanceof Error ? error.message : '无法连接到服务，请稍后重试。'
  } finally {
    loading.value = false
  }
}

function openCreate() { editing.value = null; creating.value = true; fieldErrors.value = {}; formError.value = '' }
function openEdit(item: Subscription) { editing.value = item; creating.value = true; fieldErrors.value = {}; formError.value = '' }
function closeForm() { if (!saving.value) creating.value = false }

async function save(value: Omit<Subscription, 'id' | 'createdAt' | 'updatedAt'>) {
  if (saving.value) return
  saving.value = true
  fieldErrors.value = {}
  formError.value = ''
  try {
    const current = editing.value
    const response = await apiFetch(current ? `/api/subscriptions/${current.id}` : '/api/subscriptions', {
      method: current ? 'PUT' : 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(value),
    })
    if (!response.ok) {
      const payload = await response.json().catch(() => null) as APIError | null
      const detail = payload?.error
      if (response.status === 409) {
        fieldErrors.value = { name: detail?.message ?? '订阅名称已存在。' }
      } else if (response.status === 400 && detail?.field && ['name', 'sourceType', 'url', 'content', 'parseOptions'].includes(detail.field)) {
        fieldErrors.value = { [detail.field]: detail.message }
      } else {
        formError.value = detail?.message ?? '保存失败，请重试。'
      }
      return
    }
    creating.value = false
    notice.value = current ? '订阅已更新。' : '订阅已创建。'
    await load()
  } catch {
    formError.value = '无法连接到服务，请稍后重试。'
  } finally {
    saving.value = false
  }
}

async function remove(item: Subscription) {
  if (!window.confirm(`确定删除订阅“${item.name}”吗？此操作无法撤销。`)) return
  notice.value = ''
  try {
    const response = await apiFetch(`/api/subscriptions/${item.id}`, { method: 'DELETE' })
    if (!response.ok) {
      notice.value = response.status === 404 ? '该订阅已不存在，请刷新列表。' : '删除失败，请重试。'
      return
    }
    notice.value = '订阅已删除。'
    await load()
  } catch { notice.value = '无法连接到服务，请稍后重试。' }
}

async function toggle(item: Subscription) {
  notice.value = ''
  try {
    const response = await apiFetch(`/api/subscriptions/${item.id}`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ name: item.name, sourceType: item.sourceType, url: item.url, content: item.content, parseOptions: item.parseOptions, enabled: !item.enabled }),
    })
    if (!response.ok) { notice.value = response.status === 409 ? '订阅名称已存在。' : '状态更新失败，请重试。'; return }
    const updated = await response.json() as Subscription
    items.value = items.value.map(row => row.id === updated.id ? updated : row)
  } catch { notice.value = '无法连接到服务，请稍后重试。' }
}

function timestamp(value: string) {
  const date = new Date(value)
  return Number.isNaN(date.valueOf()) ? value : new Intl.DateTimeFormat('zh-CN', { dateStyle: 'medium', timeStyle: 'short' }).format(date)
}

onMounted(load)
</script>

<template>
  <section class="subscriptions-view">
    <div class="view-heading">
      <div><div class="view-kicker">SUBFORGE / 01</div><h1>订阅</h1><p>管理远程来源与文本订阅。</p></div>
      <button class="primary-button" type="button" @click="openCreate"><span aria-hidden="true">＋</span>新建订阅</button>
    </div>
    <p v-if="notice" class="notice" role="status">{{ notice }}</p>
    <div v-if="loading" class="list-state" role="status"><span class="loading-mark"></span>正在加载订阅</div>
    <div v-else-if="loadError" class="list-state list-error" role="alert">{{ loadError }} <button class="text-button" type="button" @click="load">重试</button></div>
    <div v-else-if="items.length === 0" class="empty-state"><span class="empty-mark" aria-hidden="true">＋</span><h2>还没有订阅</h2><p>创建一个远程 URL 或文本来源。</p><button class="secondary-button" type="button" @click="openCreate">创建订阅</button></div>
    <div v-else class="table-wrap">
      <table class="subscription-table">
        <thead><tr><th>名称</th><th>来源</th><th>状态</th><th>更新时间</th><th><span class="sr-only">操作</span></th></tr></thead>
        <tbody>
          <tr v-for="item in items" :key="item.id">
            <td><strong>{{ item.name }}</strong></td>
            <td><span class="source-badge" :class="`source-${item.sourceType}`">{{ item.sourceType === 'remote' ? '远程' : '文本' }}</span></td>
            <td><button class="status-toggle" :class="{ enabled: item.enabled }" type="button" :aria-label="`${item.enabled ? '禁用' : '启用'} ${item.name}`" @click="toggle(item)"><span></span>{{ item.enabled ? '已启用' : '已禁用' }}</button></td>
            <td class="updated-cell">{{ timestamp(item.updatedAt) }}</td>
            <td class="row-actions"><button class="text-button" type="button" @click="openEdit(item)">编辑</button><button class="text-button danger-text" type="button" @click="remove(item)">删除</button></td>
          </tr>
        </tbody>
      </table>
    </div>
    <SubscriptionForm v-if="creating" :item="editing" :saving="saving" :field-errors="fieldErrors" :error="formError" @save="save" @cancel="closeForm" />
  </section>
</template>
