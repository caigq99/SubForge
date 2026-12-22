import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import CollectionForm from '../components/CollectionForm.vue'
import CollectionsView from '../views/CollectionsView.vue'
import type { Collection, Subscription } from '../types'

const sub = (id: number, name: string): Subscription => ({ id, name, sourceType: 'text', url: null, content: 'fixture', parseOptions: {}, enabled: true, createdAt: '', updatedAt: '' })
const collection: Collection = {
  id: 9, name: 'Existing', config: { operators: [{ type: 'sort', version: 1, params: { keys: [{ field: 'name', order: 'asc' }] } }] },
  sources: [
    { type: 'subscription', subscriptionId: 1, fileId: null, position: 0, options: {} },
    { type: 'subscription', subscriptionId: 2, fileId: null, position: 1, options: { tag: 'kept' } },
  ], createdAt: '', updatedAt: '',
}
const response = (body: unknown, status = 200) => new Response(body === null ? null : JSON.stringify(body), { status })
afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals() })

describe('CollectionForm', () => {
  it('adds, removes, and reorders sources and emits indexed API order with existing config', async () => {
    const wrapper = mount(CollectionForm, { props: { item: collection, subscriptions: [sub(1, 'Alpha'), sub(2, 'Beta'), sub(3, 'Gamma')], files: [], saving: false, fieldErrors: {}, error: '', subscriptionLoadError: '', fileLoadError: '' } })
    await wrapper.get('button[aria-label="上移 Beta"]').trigger('click')
    await wrapper.get('#add-subscription').setValue('3')
    await wrapper.get('button[aria-label="移除 Alpha"]').trigger('click')
    await wrapper.get('form').trigger('submit')
    const value = wrapper.emitted('save')?.[0]?.[0] as { config: unknown; sources: { subscriptionId: number | null; position: number }[] }
    expect(value.config).toEqual(collection.config)
    expect(value.sources.map(source => [source.subscriptionId, source.position])).toEqual([[2, 0], [3, 1]])
  })
})

describe('CollectionsView', () => {
  it('posts sources in requested order and uses the service response order', async () => {
    const serverOrder = { ...collection, name: 'New collection', sources: [...collection.sources].reverse().map((source, position) => ({ ...source, position })) }
    const fetch = vi.fn()
      .mockResolvedValueOnce(response([])).mockResolvedValueOnce(response([sub(1, 'Alpha'), sub(2, 'Beta')])).mockResolvedValueOnce(response([]))
      .mockResolvedValueOnce(response([sub(1, 'Alpha'), sub(2, 'Beta')])).mockResolvedValueOnce(response([]))
      .mockResolvedValueOnce(response(serverOrder, 201))
    vi.stubGlobal('fetch', fetch)
    const wrapper = mount(CollectionsView)
    await flushPromises()
    await wrapper.get('button').trigger('click')
    await flushPromises()
    await wrapper.get('#collection-name').setValue('New collection')
    await wrapper.get('#add-subscription').setValue('1')
    await wrapper.get('#add-subscription').setValue('2')
    await wrapper.get('button[aria-label="上移 Beta"]').trigger('click')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    const request = JSON.parse(String((fetch.mock.calls[5][1] as RequestInit).body))
    expect(request.sources.map((source: { subscriptionId: number }) => source.subscriptionId)).toEqual([2, 1])
    expect(wrapper.text()).toContain('Beta、Alpha')
  })

  it('shows conflict and invalid-reference errors at the collection fields', async () => {
    const fetch = vi.fn()
      .mockResolvedValueOnce(response([])).mockResolvedValueOnce(response([])).mockResolvedValueOnce(response([]))
      .mockResolvedValueOnce(response([])).mockResolvedValueOnce(response([]))
      .mockResolvedValueOnce(response({ error: { code: 'conflict', message: 'collection name already exists', field: 'name' } }, 409))
      .mockResolvedValueOnce(response({ error: { code: 'validation_error', message: 'subscription not found', field: 'sources[0].subscriptionId' } }, 400))
    vi.stubGlobal('fetch', fetch)
    const wrapper = mount(CollectionsView)
    await flushPromises()
    await wrapper.get('button').trigger('click')
    await flushPromises()
    await wrapper.get('#collection-name').setValue('Taken')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.get('#collection-name-error').text()).toContain('already exists')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toContain('subscription not found')
  })
})
