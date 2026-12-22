<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import type { Collection, CollectionOperator, CollectionSource, ManagedFile, Subscription } from '../types'
import PipelineEditor from './PipelineEditor.vue'
import PreviewPanel from './PreviewPanel.vue'

const props = defineProps<{
  item: Collection | null
  subscriptions: Subscription[]
  files: ManagedFile[]
  saving: boolean
  fieldErrors: Record<string, string>
  error: string
  subscriptionLoadError: string
  fileLoadError: string
}>()
const emit = defineEmits<{
  save: [value: { name: string; config: Record<string, unknown>; sources: CollectionSource[] }]
  cancel: []
}>()
const cloneJSON = <T,>(value: T): T => JSON.parse(JSON.stringify(value)) as T
const form = reactive({ name: '', sources: [] as CollectionSource[], operators: [] as CollectionOperator[] })
const pipelineError = ref('')
const previewVisible = ref(false)
const availableSubscriptions = computed(() => props.subscriptions.filter(item => !form.sources.some(source => source.type === 'subscription' && source.subscriptionId === item.id)))
const availableFiles = computed(() => props.files.filter(item => !form.sources.some(source => source.type === 'file' && source.fileId === item.id)))

watch(() => props.item, item => {
  form.name = item?.name ?? ''
  form.sources = (item?.sources ?? []).map(source => ({ ...source, options: { ...source.options } }))
  form.operators = Array.isArray(item?.config.operators) ? cloneJSON(item.config.operators as CollectionOperator[]) : []
}, { immediate: true })

function addSubscription(event: Event) {
  const id = Number((event.target as HTMLSelectElement).value)
  if (!id) return
  form.sources.push({ type: 'subscription', subscriptionId: id, fileId: null, position: form.sources.length, options: {} })
  ;(event.target as HTMLSelectElement).value = ''
}
function addFile(event: Event) {
  const id = Number((event.target as HTMLSelectElement).value)
  if (!id) return
  form.sources.push({ type: 'file', subscriptionId: null, fileId: id, position: form.sources.length, options: {} })
  ;(event.target as HTMLSelectElement).value = ''
}
function move(index: number, delta: number) {
  const target = index + delta
  if (target < 0 || target >= form.sources.length) return
  const [source] = form.sources.splice(index, 1)
  form.sources.splice(target, 0, source)
}
function sourceName(source: CollectionSource) {
  return source.type === 'subscription'
    ? props.subscriptions.find(item => item.id === source.subscriptionId)?.name ?? `订阅 #${source.subscriptionId}`
    : props.files.find(item => item.id === source.fileId)?.name ?? `文件 #${source.fileId}`
}
function submit() {
  if (pipelineError.value) return
  const name = form.name.trim()
  if (!name) return
  emit('save', {
    name,
    config: { ...(props.item?.config ?? {}), operators: cloneJSON(form.operators) },
    sources: form.sources.map((source, position) => ({ ...source, position })),
  })
}
</script>

<template>
  <div class="dialog-backdrop" @click.self="!saving && emit('cancel')">
    <section class="editor-dialog collection-dialog" role="dialog" aria-modal="true" aria-labelledby="collection-editor-title">
      <header class="dialog-heading">
        <div><div class="view-kicker">COLLECTION</div><h2 id="collection-editor-title">{{ item ? '编辑集合' : '新建集合' }}</h2></div>
        <button class="icon-button" type="button" aria-label="关闭" :disabled="saving" @click="emit('cancel')">×</button>
      </header>
      <form class="subscription-form" @submit.prevent="submit">
        <p v-if="error" class="notice notice-error" role="alert">{{ error }}</p>
        <label for="collection-name">名称</label>
        <input id="collection-name" v-model="form.name" autocomplete="off" required :aria-invalid="!!fieldErrors.name" aria-describedby="collection-name-error" />
        <p v-if="fieldErrors.name" id="collection-name-error" class="field-error">{{ fieldErrors.name }}</p>

        <label for="add-subscription">添加订阅来源</label>
        <select id="add-subscription" :disabled="!!subscriptionLoadError || !availableSubscriptions.length" @change="addSubscription">
          <option value="">{{ subscriptionLoadError ? '订阅列表不可用' : availableSubscriptions.length ? '选择订阅…' : '没有可添加的订阅' }}</option>
          <option v-for="source in availableSubscriptions" :key="source.id" :value="source.id">{{ source.name }}（{{ source.sourceType === 'remote' ? '远程' : '文本' }}）</option>
        </select>
        <p v-if="subscriptionLoadError" class="field-error">{{ subscriptionLoadError }}</p>
        <label for="add-file">添加文件来源</label>
        <select id="add-file" :disabled="!!fileLoadError || !availableFiles.length" @change="addFile">
          <option value="">{{ fileLoadError ? '文件列表不可用' : availableFiles.length ? '选择文件…' : '没有可添加的文件' }}</option>
          <option v-for="source in availableFiles" :key="source.id" :value="source.id">{{ source.name }}</option>
        </select>
        <p v-if="fileLoadError" class="field-error">{{ fileLoadError }}</p>

        <div class="collection-source-heading"><span>来源顺序</span><span>{{ form.sources.length }} 项</span></div>
        <p v-if="fieldErrors.sources" class="field-error" role="alert">{{ fieldErrors.sources }}</p>
        <ol v-if="form.sources.length" class="collection-source-list" aria-label="集合来源顺序">
          <li v-for="(source, index) in form.sources" :key="`${source.type}:${source.subscriptionId ?? source.fileId}`">
            <span class="source-position">{{ String(index + 1).padStart(2, '0') }}</span>
            <span class="source-kind">{{ source.type === 'subscription' ? '订阅' : '文件' }}</span>
            <strong>{{ sourceName(source) }}</strong>
            <div class="source-actions">
              <button class="icon-button" type="button" :aria-label="`上移 ${sourceName(source)}`" :disabled="index === 0" @click="move(index, -1)">↑</button>
              <button class="icon-button" type="button" :aria-label="`下移 ${sourceName(source)}`" :disabled="index === form.sources.length - 1" @click="move(index, 1)">↓</button>
              <button class="icon-button danger-text" type="button" :aria-label="`移除 ${sourceName(source)}`" @click="form.sources.splice(index, 1)">×</button>
            </div>
          </li>
        </ol>
        <div v-else class="source-empty">尚未添加来源</div>
        <p v-if="pipelineError" class="field-error" role="alert">{{ pipelineError }}</p>
        <PipelineEditor v-model="form.operators" :saving="saving" :field-errors="fieldErrors" @validation="pipelineError = $event" />
        <div class="draft-preview-entry">
          <div>
            <strong>预览</strong>
            <p v-if="item">使用当前未保存的算子草稿预览，不会修改集合。</p>
            <p v-else>新集合尚未保存，保存后才能运行预览。</p>
          </div>
          <button v-if="item" class="secondary-button" type="button" @click="previewVisible = !previewVisible">{{ previewVisible ? '收起预览' : '预览当前草稿' }}</button>
        </div>
        <PreviewPanel v-if="item && previewVisible" :collection-id="item.id" :operators="form.operators" :closable="true" title="当前草稿预览" @close="previewVisible = false" />
        <footer class="dialog-actions">
          <button class="secondary-button" type="button" :disabled="saving" @click="emit('cancel')">取消</button>
          <button class="primary-button" type="submit" :disabled="saving || !form.name.trim() || !!pipelineError || form.operators.some(step => !['filter','rename','dedupe','sort'].includes(String(step.type)) || step.version !== 1)">{{ saving ? '正在保存…' : '保存集合' }}</button>
        </footer>
      </form>
    </section>
  </div>
</template>
