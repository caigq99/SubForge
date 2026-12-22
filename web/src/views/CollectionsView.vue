<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { apiFetch } from '../api'
import CollectionForm from '../components/CollectionForm.vue'
import PreviewPanel from '../components/PreviewPanel.vue'
import type { APIError, Collection, CollectionSource, ManagedFile, Subscription } from '../types'

const items = ref<Collection[]>([])
const subscriptions = ref<Subscription[]>([])
const files = ref<ManagedFile[]>([])
const loading = ref(true)
const loadError = ref('')
const subscriptionLoadError = ref('')
const fileLoadError = ref('')
const editing = ref<Collection | null>(null)
const creating = ref(false)
const saving = ref(false)
const deleting = ref<number | null>(null)
const fieldErrors = ref<Record<string, string>>({})
const formError = ref('')
const notice = ref('')
const previewItem = ref<Collection | null>(null)

async function load() {
  loading.value = true
  loadError.value = ''
  try {
    const response = await apiFetch('/api/collections')
    if (!response.ok) throw new Error('集合列表加载失败，请重试。')
    items.value = await response.json() as Collection[]
  } catch (error) {
    loadError.value = error instanceof Error ? error.message : '无法连接到服务，请稍后重试。'
  } finally { loading.value = false }
}
async function loadSources() {
  const [subscriptionResult, fileResult] = await Promise.allSettled([apiFetch('/api/subscriptions'), apiFetch('/api/files')])
  if (subscriptionResult.status === 'fulfilled' && subscriptionResult.value.ok) {
    subscriptions.value = await subscriptionResult.value.json() as Subscription[]
    subscriptionLoadError.value = ''
  } else subscriptionLoadError.value = '订阅来源加载失败，请关闭后重试。'
  if (fileResult.status === 'fulfilled' && fileResult.value.ok) {
    files.value = await fileResult.value.json() as ManagedFile[]
    fileLoadError.value = ''
  } else fileLoadError.value = '文件来源加载失败，请关闭后重试。'
}
function openCreate() { editing.value = null; fieldErrors.value = {}; formError.value = ''; creating.value = true; void loadSources() }
function openEdit(item: Collection) { editing.value = item; fieldErrors.value = {}; formError.value = ''; creating.value = true; void loadSources() }
function closeForm() { if (!saving.value) creating.value = false }
function fieldName(field: string) {
  if (field === 'sources') return 'sources'
  const match = field.match(/^sources\[(\d+)\]\.(subscriptionId|fileId|type|options)$/)
  return match ? 'sources' : field
}

async function save(value: { name: string; config: Record<string, unknown>; sources: CollectionSource[] }) {
  if (saving.value) return
  saving.value = true
  fieldErrors.value = {}
  formError.value = ''
  try {
    const current = editing.value
    const response = await apiFetch(current ? `/api/collections/${current.id}` : '/api/collections', {
      method: current ? 'PUT' : 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(value),
    })
    if (!response.ok) {
      const payload = await response.json().catch(() => null) as APIError | null
      const detail = payload?.error
      if (response.status === 409 || (response.status === 400 && detail?.field)) {
        const key = response.status === 409 ? 'name' : fieldName(detail?.field ?? '')
        fieldErrors.value = { [key]: detail?.message ?? '请检查此字段。' }
      } else formError.value = detail?.message ?? '保存失败，请重试。'
      return
    }
    const saved = await response.json() as Collection
    creating.value = false
    notice.value = current ? '集合已更新。' : '集合已创建。'
    items.value = current ? items.value.map(item => item.id === saved.id ? saved : item) : [...items.value, saved]
  } catch { formError.value = '无法连接到服务，请稍后重试。' }
  finally { saving.value = false }
}
async function remove(item: Collection) {
  if (deleting.value !== null || !window.confirm(`确定删除集合“${item.name}”吗？此操作无法撤销。`)) return
  deleting.value = item.id
  notice.value = ''
  try {
    const response = await apiFetch(`/api/collections/${item.id}`, { method: 'DELETE' })
    if (!response.ok) { notice.value = response.status === 404 ? '该集合已不存在，请刷新列表。' : '删除失败，请重试。'; return }
    notice.value = '集合已删除。'
    items.value = items.value.filter(row => row.id !== item.id)
  } catch { notice.value = '无法连接到服务，请稍后重试。' }
  finally { deleting.value = null }
}
function sourceNames(item: Collection) {
  return item.sources.map(source => source.type === 'subscription'
    ? subscriptions.value.find(row => row.id === source.subscriptionId)?.name ?? `订阅 #${source.subscriptionId}`
    : files.value.find(row => row.id === source.fileId)?.name ?? `文件 #${source.fileId}`).join('、')
}
onMounted(() => { void load(); void loadSources() })
</script>

<template>
  <section class="subscriptions-view collections-view">
    <div class="view-heading">
      <div><div class="view-kicker">SUBFORGE / 02</div><h1>集合</h1><p>组合订阅与文件来源，并管理展开顺序。</p></div>
      <button class="primary-button" type="button" @click="openCreate"><span aria-hidden="true">＋</span>新建集合</button>
    </div>
    <p v-if="notice" class="notice" role="status">{{ notice }}</p>
    <div v-if="loading" class="list-state" role="status"><span class="loading-mark"></span>正在加载集合</div>
    <div v-else-if="loadError" class="list-state list-error" role="alert">{{ loadError }} <button class="text-button" type="button" @click="load">重试</button></div>
    <div v-else-if="!items.length" class="empty-state"><span class="empty-mark" aria-hidden="true">＋</span><h2>还没有集合</h2><p>创建集合并按需要排列来源。</p><button class="secondary-button" type="button" @click="openCreate">新建集合</button></div>
    <div v-else class="table-wrap">
      <table class="subscription-table collection-table">
        <thead><tr><th>集合</th><th>来源</th><th>算子</th><th class="row-actions">操作</th></tr></thead>
        <tbody><tr v-for="item in items" :key="item.id">
          <td><strong>{{ item.name }}</strong></td><td>{{ item.sources.length }} 项<span v-if="sourceNames(item)" class="collection-source-names">{{ sourceNames(item) }}</span></td>
          <td>{{ Array.isArray(item.config.operators) ? item.config.operators.length : 0 }}</td>
          <td class="row-actions"><button class="text-button" type="button" @click="previewItem = previewItem?.id === item.id ? null : item">预览</button><button class="text-button" type="button" @click="openEdit(item)">编辑</button><button class="text-button danger-text" type="button" :disabled="deleting === item.id" @click="remove(item)">{{ deleting === item.id ? '正在删除…' : '删除' }}</button></td>
        </tr></tbody>
      </table>
    </div>
    <PreviewPanel v-if="previewItem" :collection-id="previewItem.id" :closable="true" :title="`${previewItem.name} 预览`" @close="previewItem = null" />
    <CollectionForm v-if="creating" :item="editing" :subscriptions="subscriptions" :files="files" :subscription-load-error="subscriptionLoadError" :file-load-error="fileLoadError" :saving="saving" :field-errors="fieldErrors" :error="formError" @save="save" @cancel="closeForm" />
  </section>
</template>
