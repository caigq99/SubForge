<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { apiFetch } from '../api'
import PreviewPanel from '../components/PreviewPanel.vue'
import type { Collection } from '../types'

const collections = ref<Collection[]>([])
const selectedId = ref<number | null>(null)
const loading = ref(true)
const error = ref('')

async function load() {
  loading.value = true
  error.value = ''
  try {
    const response = await apiFetch('/api/collections')
    if (!response.ok) throw new Error('集合列表加载失败，请重试。')
    collections.value = await response.json() as Collection[]
    selectedId.value = collections.value[0]?.id ?? null
  } catch (caught) {
    error.value = caught instanceof Error ? caught.message : '无法连接到服务，请稍后重试。'
  } finally { loading.value = false }
}
onMounted(() => { void load() })
</script>

<template>
  <section class="preview-view">
    <div class="view-heading"><div><div class="view-kicker">SUBFORGE / 05</div><h1>预览</h1><p>运行集合的临时 pipeline，查看脱敏节点与输出摘要。</p></div></div>
    <div v-if="loading" class="list-state" role="status"><span class="loading-mark"></span>正在加载集合</div>
    <div v-else-if="error" class="list-state list-error" role="alert">{{ error }} <button class="text-button" type="button" @click="load">重试</button></div>
    <div v-else-if="!collections.length" class="empty-state"><h2>还没有集合</h2><p>先创建集合，再从这里运行预览。</p></div>
    <template v-else>
      <div class="preview-selector"><label for="preview-collection">选择集合</label><select id="preview-collection" v-model="selectedId"><option v-for="item in collections" :key="item.id" :value="item.id">{{ item.name }}</option></select></div>
      <PreviewPanel v-if="selectedId" :collection-id="selectedId" :title="`${collections.find(item => item.id === selectedId)?.name ?? '集合'} 预览`" />
    </template>
  </section>
</template>
