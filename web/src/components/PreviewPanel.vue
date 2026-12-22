<script setup lang="ts">
import { onBeforeUnmount, ref } from 'vue'
import { apiFetch } from '../api'
import type { CollectionOperator, PreviewError, PreviewResponse } from '../types'

const props = defineProps<{
  collectionId: number
  operators?: CollectionOperator[] | null
  title?: string
  closable?: boolean
}>()
const emit = defineEmits<{ close: [] }>()

type PreviewState = 'idle' | 'loading' | 'success' | 'error'
const state = ref<PreviewState>('idle')
const result = ref<PreviewResponse | null>(null)
const error = ref<PreviewError | null>(null)
let controller: AbortController | null = null

const stageLabels: Record<string, string> = { expand: '展开', pipeline: 'pipeline', render: '渲染' }
const targetLabels: Record<string, string> = { clash: 'Clash', v2rayn: 'V2RayN' }
const sourceTypeLabels: Record<string, string> = { subscription: '订阅', file: '文件' }

function sourceLabel(source: PreviewResponse['sources'][number]) {
  const type = sourceTypeLabels[source.type] ?? source.type
  return `${type} ${source.name || source.id || '未知来源'}`
}
function formatContentType(value: string) {
  return value.split(';', 1)[0] || value
}
function formatErrorLocation(detail: PreviewError) {
  if (detail.stage === 'expand') {
    const source = detail.sourceId ? `来源 ${detail.sourceId}` : '来源'
    const position = detail.position === undefined ? '' : `，第 ${detail.position + 1} 项`
    return `${source}${position}${detail.type ? `（${sourceTypeLabels[detail.type] ?? detail.type}）` : ''}`
  }
  if (detail.stage === 'pipeline') {
    const operator = detail.index === undefined ? '算子' : `算子 ${detail.index + 1}`
    return `${operator}${detail.type ? `（${detail.type}）` : ''}`
  }
  if (detail.stage === 'render') return detail.type ? `输出 ${targetLabels[detail.type] ?? detail.type}` : '输出渲染'
  return detail.field ? `字段 ${detail.field}` : ''
}

async function run() {
  if (state.value === 'loading') return
  controller?.abort()
  controller = new AbortController()
  state.value = 'loading'
  error.value = null
  try {
    const body = props.operators == null ? {} : { operators: props.operators }
    const response = await apiFetch(`/api/collections/${props.collectionId}/preview`, {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body), signal: controller.signal,
    })
    const payload = await response.json().catch(() => null) as PreviewResponse | { error?: PreviewError } | null
    if (!response.ok) {
      error.value = payload && 'error' in payload && payload.error ? payload.error : { code: 'request_failed', message: response.status === 401 ? '登录状态已失效，请重新登录。' : '预览失败，请重试。' }
      state.value = 'error'
      return
    }
    result.value = payload as PreviewResponse
    state.value = 'success'
  } catch (caught) {
    if (caught instanceof DOMException && caught.name === 'AbortError') return
    error.value = { code: 'network_error', message: '无法连接到服务，请重试。' }
    state.value = 'error'
  } finally {
    controller = null
  }
}
function cancel() {
  controller?.abort()
  controller = null
  state.value = 'idle'
}
onBeforeUnmount(() => controller?.abort())
</script>

<template>
  <section class="preview-panel" :class="{ 'preview-panel-success': state === 'success', 'preview-panel-error': state === 'error' }" role="region" aria-label="集合预览">
    <header class="preview-heading">
      <div><div class="view-kicker">PREVIEW</div><h2>{{ title ?? '集合预览' }}</h2></div>
      <div class="preview-heading-actions">
        <button v-if="state === 'loading'" class="secondary-button" type="button" aria-label="取消预览" @click="cancel">取消预览</button>
        <button v-else-if="state === 'error'" class="secondary-button" type="button" aria-label="重试预览" @click="run">重试预览</button>
        <button v-else-if="state === 'idle'" class="primary-button" type="button" aria-label="运行预览" @click="run">运行预览</button>
        <button v-if="closable" class="icon-button" type="button" aria-label="关闭预览" @click="emit('close')">×</button>
      </div>
    </header>
    <p v-if="state === 'idle'" class="preview-hint">预览只在内存中运行，不发布快照。节点凭据不会显示。</p>
    <div v-else-if="state === 'loading'" class="preview-loading" role="status"><span class="loading-mark"></span>正在展开来源并渲染输出…</div>
    <template v-else-if="state === 'error' && error">
      <div class="preview-status preview-status-error" role="alert"><strong>预览失败</strong><span>{{ stageLabels[error.stage ?? ''] ?? '请求' }}阶段</span></div>
      <div class="preview-error-detail">
        <strong>{{ error.message }}</strong>
        <span v-if="formatErrorLocation(error)">{{ formatErrorLocation(error) }}</span>
        <code>{{ error.code }}</code>
      </div>
    </template>
    <template v-else-if="state === 'success' && result">
      <div class="preview-status preview-status-success" role="status"><strong>预览成功</strong><span>{{ result.nodes.length }} 个节点可用</span></div>
      <div class="preview-summary-grid">
        <div><span>节点总数</span><strong>{{ result.nodes.length }}</strong></div>
        <div><span>来源数</span><strong>{{ result.sources.length }}</strong></div>
        <div><span>双输出</span><strong>{{ result.outputs.length }} 种</strong></div>
      </div>
      <div class="preview-section">
        <div class="preview-section-heading"><h3>节点结果</h3><span>{{ result.nodes.length }} 项</span></div>
        <div v-if="!result.nodes.length" class="preview-empty">来源成功但没有节点结果。</div>
        <div v-else class="table-wrap preview-table-wrap">
          <table class="subscription-table preview-table">
            <thead><tr><th>名称</th><th>协议</th><th>服务器</th><th>端口</th><th>来源</th></tr></thead>
            <tbody><tr v-for="(node, index) in result.nodes" :key="node.id || `${node.name}-${index}`">
              <td><strong>{{ node.name }}</strong></td><td><span class="protocol-badge">{{ node.protocol }}</span></td><td>{{ node.server }}</td><td>{{ node.port }}</td><td>{{ node.source?.name || node.source?.id || '—' }}</td>
            </tr></tbody>
          </table>
        </div>
      </div>
      <div class="preview-section">
        <div class="preview-section-heading"><h3>来源报告</h3><span>{{ result.sources.length }} 项</span></div>
        <div v-if="!result.sources.length" class="preview-empty">没有来源报告。</div>
        <ul v-else class="preview-source-list">
          <li v-for="source in result.sources" :key="`${source.position}-${source.type}-${source.id}`"><span><strong>{{ sourceLabel(source) }}</strong><small>第 {{ source.position + 1 }} 项</small></span><span class="preview-source-result" :class="`source-status-${source.status}`">{{ source.status === 'ok' ? '成功' : source.status === 'skipped_disabled' ? '已跳过' : source.status }} · {{ source.nodeCount }} 节点</span></li>
        </ul>
      </div>
      <div class="preview-section">
        <div class="preview-section-heading"><h3>输出摘要</h3><span>不展示输出正文</span></div>
        <ul class="preview-output-list"><li v-for="output in result.outputs" :key="output.target"><strong>{{ targetLabels[output.target] ?? output.target }}</strong><span>{{ formatContentType(output.contentType) }}</span><span>{{ output.nodeCount }} 节点</span></li></ul>
      </div>
    </template>
  </section>
</template>
