<script setup lang="ts">
import { reactive, ref, watch } from 'vue'
import type { Subscription } from '../types'

const props = defineProps<{ item: Subscription | null; saving: boolean; fieldErrors: Record<string, string>; error: string }>()
const emit = defineEmits<{ save: [value: Pick<Subscription, 'name' | 'sourceType' | 'url' | 'content' | 'parseOptions' | 'enabled'>]; cancel: [] }>()
const form = reactive({ name: '', sourceType: 'remote' as 'remote' | 'text', url: '', content: '', parseOptions: '{}', enabled: true })
const localParseError = ref('')

watch(() => props.item, item => {
  form.name = item?.name ?? ''
  form.sourceType = item?.sourceType ?? 'remote'
  form.url = item?.url ?? ''
  form.content = item?.content ?? ''
  form.parseOptions = JSON.stringify(item?.parseOptions ?? {}, null, 2)
  localParseError.value = ''
  form.enabled = item?.enabled ?? true
}, { immediate: true })

function submit() {
  let parseOptions: Record<string, unknown>
  try {
    const parsed: unknown = JSON.parse(form.parseOptions)
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) throw new Error()
    parseOptions = parsed as Record<string, unknown>
  } catch {
    localParseError.value = '必须是有效的 JSON 对象。'
    return
  }
  localParseError.value = ''
  const value = {
    name: form.name,
    sourceType: form.sourceType,
    url: form.sourceType === 'remote' ? form.url : null,
    content: form.sourceType === 'text' ? form.content : null,
    parseOptions,
    enabled: form.enabled,
  }
  emit('save', value)
}
</script>

<template>
  <div class="dialog-backdrop" @click.self="!saving && emit('cancel')">
    <section class="editor-dialog" role="dialog" aria-modal="true" :aria-labelledby="'subscription-editor-title'">
      <header class="dialog-heading">
        <div><div class="view-kicker">SUBSCRIPTION</div><h2 id="subscription-editor-title">{{ item ? '编辑订阅' : '新建订阅' }}</h2></div>
        <button class="icon-button" type="button" aria-label="关闭" :disabled="saving" @click="emit('cancel')">×</button>
      </header>
      <form class="subscription-form" @submit.prevent="submit">
        <p v-if="error" class="notice notice-error" role="alert">{{ error }}</p>
        <label for="sub-name">名称</label>
        <input id="sub-name" v-model="form.name" autocomplete="off" :aria-invalid="!!fieldErrors.name" :aria-describedby="fieldErrors.name ? 'sub-name-error' : undefined" />
        <p v-if="fieldErrors.name" id="sub-name-error" class="field-error">{{ fieldErrors.name }}</p>

        <label for="sub-source">来源类型</label>
        <select id="sub-source" v-model="form.sourceType">
          <option value="remote">远程 URL</option><option value="text">文本内容</option>
        </select>
        <template v-if="form.sourceType === 'remote'">
          <label for="sub-url">订阅 URL</label>
          <input id="sub-url" v-model="form.url" type="url" autocomplete="url" :aria-invalid="!!fieldErrors.url" :aria-describedby="fieldErrors.url ? 'sub-url-error' : undefined" />
          <p v-if="fieldErrors.url" id="sub-url-error" class="field-error">{{ fieldErrors.url }}</p>
        </template>
        <template v-else>
          <label for="sub-content">订阅内容</label>
          <textarea id="sub-content" v-model="form.content" rows="9" spellcheck="false" :aria-invalid="!!fieldErrors.content" :aria-describedby="fieldErrors.content ? 'sub-content-error' : undefined"></textarea>
          <p v-if="fieldErrors.content" id="sub-content-error" class="field-error">{{ fieldErrors.content }}</p>
        </template>
        <p v-if="fieldErrors.sourceType" class="field-error">{{ fieldErrors.sourceType }}</p>
        <label for="sub-options">解析选项（JSON）</label>
        <textarea id="sub-options" v-model="form.parseOptions" rows="4" spellcheck="false" :aria-invalid="!!fieldErrors.parseOptions || !!localParseError" aria-describedby="sub-options-error"></textarea>
        <p v-if="fieldErrors.parseOptions || localParseError" id="sub-options-error" class="field-error">{{ fieldErrors.parseOptions || localParseError }}</p>
        <label class="toggle-row"><input v-model="form.enabled" type="checkbox" />启用订阅</label>
        <footer class="dialog-actions">
          <button class="secondary-button" type="button" :disabled="saving" @click="emit('cancel')">取消</button>
          <button class="primary-button" type="submit" :disabled="saving">{{ saving ? '正在保存…' : '保存订阅' }}</button>
        </footer>
      </form>
    </section>
  </div>
</template>
