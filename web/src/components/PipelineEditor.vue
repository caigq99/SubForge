<script setup lang="ts">
import { computed, reactive, watch } from 'vue'
import type { CollectionOperator } from '../types'

type Step = CollectionOperator
type Rule = { field: string; match: string; value: string; caseSensitive: boolean; invert: boolean }
type SortKey = { field: string; order: string }
const props = defineProps<{ modelValue: Step[]; saving: boolean; fieldErrors: Record<string, string> }>()
const emit = defineEmits<{ 'update:modelValue': [steps: Step[]]; validation: [message: string] }>()
const supported = ['filter', 'rename', 'dedupe', 'sort']
const cloneJSON = <T,>(value: T): T => JSON.parse(JSON.stringify(value)) as T
const steps = reactive<Step[]>([])
const localError = computed(() => validate())
const unsupported = computed(() => steps.some(step => !known(step)))
watch(() => props.modelValue, value => { steps.splice(0, steps.length, ...cloneJSON(value)) }, { immediate: true, deep: true })
watch(localError, message => emit('validation', message), { immediate: true })

function defaultStep(type: string): Step {
  if (type === 'filter') return { type, version: 1, params: { logic: 'all', rules: [{ field: 'name', match: 'contains', value: 'example', caseSensitive: false, invert: false }] } }
  if (type === 'rename') return { type, version: 1, params: { mode: 'template', template: '{name}', prefix: '', suffix: '', trim: true } }
  if (type === 'dedupe') return { type, version: 1, params: { mode: 'connection', keep: 'first' } }
  return { type: 'sort', version: 1, params: { keys: [{ field: 'name', order: 'asc' }] } }
}
function params(step: Step): Record<string, any> { return step.params as Record<string, any> }
function rules(step: Step): Rule[] { return Array.isArray(params(step).rules) ? params(step).rules as Rule[] : [] }
function keys(step: Step): SortKey[] { return Array.isArray(params(step).keys) ? params(step).keys as SortKey[] : [] }
function add(type: string) { if (steps.length < 32) { steps.push(defaultStep(type)); publish() } }
function remove(index: number) { if (known(steps[index])) { steps.splice(index, 1); publish() } }
function move(index: number, delta: number) {
  const target = index + delta
  if (target < 0 || target >= steps.length || !known(steps[index]) || !known(steps[target])) return
  const [step] = steps.splice(index, 1); steps.splice(target, 0, step); publish()
}
function known(step: Step) {
  if (!step || typeof step !== 'object' || Array.isArray(step) || typeof step.type !== 'string') return false
  const type = step.type as string
  if (!supported.includes(type) || step.version !== 1) return false
  if (step.params !== undefined && (!step.params || typeof step.params !== 'object' || Array.isArray(step.params))) return false
  const p = (step.params ?? {}) as Record<string, unknown>
  if (type === 'filter') return Array.isArray(p.rules) && p.rules.every(rule => rule && typeof rule === 'object' && !Array.isArray(rule))
  if (type === 'rename') return p.mode === undefined || p.mode === 'template' ? (p.template === undefined || typeof p.template === 'string') : p.mode === 'replace' && (p.pattern === undefined || typeof p.pattern === 'string') && (p.replacement === undefined || typeof p.replacement === 'string')
  if (type === 'dedupe') return true
  return p.keys === undefined || (Array.isArray(p.keys) && p.keys.every(key => key && typeof key === 'object' && !Array.isArray(key)))
}
function publish() { emit('update:modelValue', cloneJSON(steps)) }
function validate(): string {
  if (steps.length > 32) return '最多可配置 32 个算子。'
  for (let i = 0; i < steps.length; i++) {
    const step = steps[i]; if (!known(step)) continue
    const p = params(step)
    if (step.type === 'filter') {
      if (!['all', 'any'].includes(p.logic) || !p.rules?.length || p.rules.length > 64) return `算子 ${i + 1}：筛选逻辑无效，且规则数须为 1–64。`
      for (const rule of p.rules) if (!['name', 'protocol', 'server', 'sourceName', 'sourceType'].includes(rule.field) || !['contains', 'prefix', 'suffix', 'equals', 'regex'].includes(rule.match) || !rule.value || [...rule.value].length > 512 || /[\x00-\x1f\x7f]/.test(rule.value)) return `算子 ${i + 1}：筛选规则字段、匹配方式或值无效。`
    } else if (step.type === 'rename') {
      if (p.mode === 'template' && (!p.template?.trim() || [...p.template].length > 256 || /\{(?!name\}|index\}|index0\}|protocol\}|server\}|port\}|sourceName\}|sourceType\})|(?<!\{)\}/.test(p.template))) return `算子 ${i + 1}：模板必填且占位符须受支持。`
      if (p.mode === 'replace' && (p.pattern === undefined || p.replacement === undefined || [...p.pattern].length > 512)) return `算子 ${i + 1}：正则模式必填且最多 512 字符。`
      if (!['template', 'replace'].includes(p.mode)) return `算子 ${i + 1}：重命名模式无效。`
    } else if (step.type === 'dedupe' && (!['connection', 'name', 'connectionAndName'].includes(p.mode) || !['first', 'last'].includes(p.keep))) return `算子 ${i + 1}：去重参数无效。`
    else if (step.type === 'sort' && (!p.keys?.length || p.keys.length > 8 || p.keys.some((key: SortKey, index: number) => !['name', 'protocol', 'server', 'port', 'sourceName', 'sourceType', 'sourceIndex'].includes(key.field) || !['asc', 'desc'].includes(key.order) || p.keys.findIndex((other: SortKey) => other.field === key.field) !== index))) return `算子 ${i + 1}：排序字段须唯一，且排序键数须为 1–8。`
  }
  return ''
}
function errorFor(index: number) {
  const prefix = `config.operators[${index}]`
  const found = Object.entries(props.fieldErrors).find(([field]) => field === prefix || field.startsWith(`${prefix}.`))
  return found?.[1] ?? ''
}
function addRule(step: Step) { if (rules(step).length < 64) { rules(step).push({ field: 'name', match: 'contains', value: 'example', caseSensitive: false, invert: false }); publish() } }
function addKey(step: Step) { const used = new Set(keys(step).map(key => key.field)); const field = ['name', 'protocol', 'server', 'port', 'sourceName', 'sourceType', 'sourceIndex'].find(item => !used.has(item)); if (field && keys(step).length < 8) { keys(step).push({ field, order: 'asc' }); publish() } }
</script>

<template>
  <section class="pipeline-editor" aria-labelledby="pipeline-title">
    <div class="collection-source-heading"><span id="pipeline-title">算子 pipeline</span><span>{{ steps.length }} / 32</span></div>
    <p v-if="unsupported" class="notice notice-error" role="alert">包含当前界面不支持的算子类型、版本或参数结构。步骤以原始 JSON 只读保留；当前后端拒绝此类配置的 PUT，请先由兼容版本迁移。</p>
    <p v-if="localError" class="field-error" role="alert">{{ localError }}</p>
    <div class="pipeline-add">
      <label for="pipeline-add-type">添加算子</label>
      <select id="pipeline-add-type" :disabled="saving || steps.length >= 32" @change="add(($event.target as HTMLSelectElement).value); ($event.target as HTMLSelectElement).value = ''">
        <option value="">选择类型…</option><option value="filter">筛选</option><option value="rename">重命名</option><option value="dedupe">去重</option><option value="sort">排序</option>
      </select>
    </div>
    <ol class="pipeline-list" aria-label="算子顺序">
      <li v-for="(step, index) in steps" :key="index" class="pipeline-step">
        <header><strong>{{ String(index + 1).padStart(2, '0') }} · {{ String(step.type ?? '未知类型') }} <small>v{{ String(step.version ?? '未知') }}</small></strong><div class="source-actions"><button class="icon-button" type="button" :aria-label="`上移算子 ${index + 1}`" :disabled="saving || !known(step) || index === 0 || !known(steps[index - 1])" @click="move(index, -1)">↑</button><button class="icon-button" type="button" :aria-label="`下移算子 ${index + 1}`" :disabled="saving || !known(step) || index === steps.length - 1 || !known(steps[index + 1])" @click="move(index, 1)">↓</button><button class="icon-button danger-text" type="button" :aria-label="`移除算子 ${index + 1}`" :disabled="saving || !known(step)" @click="remove(index)">×</button></div></header>
        <pre v-if="!known(step)" class="pipeline-raw">{{ JSON.stringify(step, null, 2) }}</pre>
        <div v-else class="pipeline-fields" @input="publish" @change="publish">
          <template v-if="step.type === 'filter'">
            <label :for="`logic-${index}`">规则逻辑</label><select :id="`logic-${index}`" v-model="params(step).logic"><option value="all">全部匹配</option><option value="any">任一匹配</option></select>
            <div v-for="(rule, ri) in rules(step)" :key="ri" class="pipeline-rule">
              <label :for="`filter-field-${index}-${ri}`">字段</label><select :id="`filter-field-${index}-${ri}`" v-model="rule.field"><option v-for="field in ['name','protocol','server','sourceName','sourceType']" :key="field">{{ field }}</option></select>
              <label :for="`filter-match-${index}-${ri}`">匹配方式</label><select :id="`filter-match-${index}-${ri}`" v-model="rule.match"><option v-for="match in ['contains','prefix','suffix','equals','regex']" :key="match">{{ match }}</option></select>
              <label :for="`filter-value-${index}-${ri}`">匹配值</label><input :id="`filter-value-${index}-${ri}`" v-model="rule.value" maxlength="512" required />
              <label><input v-model="rule.caseSensitive" type="checkbox" />区分大小写</label><label><input v-model="rule.invert" type="checkbox" />反转匹配</label>
              <button class="text-button danger-text" type="button" :disabled="saving || rules(step).length === 1" @click="rules(step).splice(ri, 1); publish()">移除规则</button>
            </div><button class="secondary-button" type="button" :disabled="saving || rules(step).length >= 64" @click="addRule(step)">添加规则</button>
          </template>
          <template v-else-if="step.type === 'rename'">
            <label :for="`rename-mode-${index}`">模式</label><select :id="`rename-mode-${index}`" v-model="params(step).mode"><option value="template">模板</option><option value="replace">正则替换</option></select>
            <template v-if="params(step).mode === 'template'"><label :for="`rename-template-${index}`">名称模板</label><input :id="`rename-template-${index}`" v-model="params(step).template" maxlength="256" required /></template>
            <template v-else><label :for="`rename-pattern-${index}`">正则模式</label><input :id="`rename-pattern-${index}`" v-model="params(step).pattern" maxlength="512" required /><label :for="`rename-replacement-${index}`">替换内容</label><input :id="`rename-replacement-${index}`" v-model="params(step).replacement" required /><label><input v-model="params(step).caseSensitive" type="checkbox" />区分大小写</label></template>
            <label :for="`rename-prefix-${index}`">前缀</label><input :id="`rename-prefix-${index}`" v-model="params(step).prefix" /><label :for="`rename-suffix-${index}`">后缀</label><input :id="`rename-suffix-${index}`" v-model="params(step).suffix" /><label><input v-model="params(step).trim" type="checkbox" />去除首尾空白</label>
          </template>
          <template v-else-if="step.type === 'dedupe'"><label :for="`dedupe-mode-${index}`">比较方式</label><select :id="`dedupe-mode-${index}`" v-model="params(step).mode"><option value="connection">连接信息</option><option value="name">名称</option><option value="connectionAndName">连接信息与名称</option></select><label :for="`dedupe-keep-${index}`">保留项</label><select :id="`dedupe-keep-${index}`" v-model="params(step).keep"><option value="first">第一项</option><option value="last">最后一项</option></select></template>
          <template v-else><div v-for="(key, ki) in keys(step)" :key="ki" class="pipeline-key"><label :for="`sort-field-${index}-${ki}`">排序字段</label><select :id="`sort-field-${index}-${ki}`" v-model="key.field"><option v-for="field in ['name','protocol','server','port','sourceName','sourceType','sourceIndex']" :key="field">{{ field }}</option></select><label :for="`sort-order-${index}-${ki}`">方向</label><select :id="`sort-order-${index}-${ki}`" v-model="key.order"><option value="asc">升序</option><option value="desc">降序</option></select><button class="text-button danger-text" type="button" :disabled="saving || keys(step).length === 1" @click="keys(step).splice(ki, 1); publish()">移除键</button></div><button class="secondary-button" type="button" :disabled="saving || keys(step).length >= 8" @click="addKey(step)">添加排序键</button></template>
        </div>
        <p v-if="errorFor(index)" class="field-error" role="alert">{{ errorFor(index) }}</p>
      </li>
    </ol>
    <div v-if="!steps.length" class="source-empty">未配置算子，集合来源将直接通过。</div>
  </section>
</template>
