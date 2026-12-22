import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import PipelineEditor from '../components/PipelineEditor.vue'
import type { CollectionOperator } from '../types'

const props = (modelValue: CollectionOperator[] = []) => ({ modelValue, saving: false, fieldErrors: {} })

describe('PipelineEditor', () => {
  it('renders only each registered operator parameter form', async () => {
    const wrapper = mount(PipelineEditor, { props: props() })
    const add = wrapper.get('#pipeline-add-type')
    for (const [type, label] of [['filter', '规则逻辑'], ['rename', '名称模板'], ['dedupe', '比较方式'], ['sort', '排序字段']]) {
      await add.setValue(type)
      expect(wrapper.text()).toContain(label)
    }
    expect(wrapper.text()).not.toContain('脚本')
    expect(wrapper.find('textarea').exists()).toBe(false)
  })

  it('serializes filter, rename, dedupe and sort using backend params contracts', async () => {
    const wrapper = mount(PipelineEditor, { props: props() })
    const add = wrapper.get('#pipeline-add-type')
    for (const type of ['filter', 'rename', 'dedupe', 'sort']) await add.setValue(type)
    const steps = wrapper.emitted('update:modelValue')?.at(-1)?.[0] as CollectionOperator[]
    expect(steps).toEqual([
      { type: 'filter', version: 1, params: { logic: 'all', rules: [{ field: 'name', match: 'contains', value: 'example', caseSensitive: false, invert: false }] } },
      { type: 'rename', version: 1, params: { mode: 'template', template: '{name}', prefix: '', suffix: '', trim: true } },
      { type: 'dedupe', version: 1, params: { mode: 'connection', keep: 'first' } },
      { type: 'sort', version: 1, params: { keys: [{ field: 'name', order: 'asc' }] } },
    ])
  })

  it('reorders supported pipeline steps and preserves unsupported steps read-only', async () => {
    const original = [
      { type: 'sort', version: 1, params: { keys: [{ field: 'name', order: 'asc' }] } },
      { type: 'dedupe', version: 1, params: { mode: 'name', keep: 'last' } },
    ]
    const wrapper = mount(PipelineEditor, { props: props(original) })
    await wrapper.get('[aria-label="上移算子 2"]').trigger('click')
    expect(wrapper.emitted('update:modelValue')?.at(-1)?.[0]).toEqual([...original].reverse())

    const opaque = { type: 'future', version: 7, params: { opaque: ['keep', 3] } }
    const readOnly = mount(PipelineEditor, { props: props([opaque]) })
    expect(readOnly.text()).toContain(JSON.stringify(opaque, null, 2))
    expect(readOnly.get('[aria-label="移除算子 1"]').attributes('disabled')).toBeDefined()
    expect(readOnly.emitted('update:modelValue')).toBeUndefined()
  })

  it('keeps future versions read-only', () => {
    const wrapper = mount(PipelineEditor, { props: props([{ type: 'sort', version: 2, params: { opaque: true } }]) })
    expect(wrapper.text()).toContain('只读保留')
    expect(wrapper.text()).toContain('"version": 2')
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
  })
})
