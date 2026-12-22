import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import SubscriptionForm from '../components/SubscriptionForm.vue'
import SubscriptionsView from '../views/SubscriptionsView.vue'
import type { Subscription } from '../types'

const row: Subscription = {
  id: 7, name: 'Primary feed', sourceType: 'remote', url: 'https://example.test/sub?token=private', content: null,
  parseOptions: { format: 'auto' }, enabled: true, createdAt: '2026-01-01T00:00:00.000Z', updatedAt: '2026-02-01T00:00:00.000Z',
}
const response = (body: unknown, status = 200) => new Response(body === null ? null : JSON.stringify(body), { status })
afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals() })

describe('SubscriptionsView', () => {
  it('renders subscription metadata without exposing URL or text content', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(response([row])))
    const wrapper = mount(SubscriptionsView)
    await flushPromises()
    expect(wrapper.text()).toContain('Primary feed')
    expect(wrapper.text()).toContain('远程')
    expect(wrapper.text()).toContain('已启用')
    expect(wrapper.text()).not.toContain('private')
    expect(wrapper.text()).not.toContain('example.test')
  })
  it('shows API field validation errors on the matching field', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValueOnce(response([])).mockResolvedValueOnce(response({ error: { code: 'validation_error', message: 'is required', field: 'url' } }, 400)))
    const wrapper = mount(SubscriptionsView)
    await flushPromises()
    await wrapper.get('button').trigger('click')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.get('#sub-url').attributes('aria-invalid')).toBe('true')
    expect(wrapper.text()).toContain('is required')
  })
  it('requires confirmation before deleting', async () => {
    const fetch = vi.fn().mockResolvedValue(response([row]))
    vi.stubGlobal('fetch', fetch)
    const confirm = vi.fn().mockReturnValue(false)
    vi.stubGlobal('confirm', confirm)
    const wrapper = mount(SubscriptionsView)
    await flushPromises()
    await wrapper.get('.danger-text').trigger('click')
    expect(confirm).toHaveBeenCalledOnce()
    expect(fetch).toHaveBeenCalledOnce()
  })
  it('sends the full API payload when saving a new text subscription', async () => {
    const fetch = vi.fn().mockResolvedValueOnce(response([])).mockResolvedValueOnce(response({ ...row, sourceType: 'text', url: null, content: 'node text', name: 'Text feed' }, 201)).mockResolvedValueOnce(response([]))
    vi.stubGlobal('fetch', fetch)
    const wrapper = mount(SubscriptionsView)
    await flushPromises()
    await wrapper.get('button').trigger('click')
    await wrapper.get('#sub-name').setValue('Text feed')
    await wrapper.get('#sub-source').setValue('text')
    await wrapper.get('#sub-content').setValue('node text')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    const init = fetch.mock.calls[1][1] as RequestInit
    expect(init.method).toBe('POST')
    expect(JSON.parse(String(init.body))).toEqual({ name: 'Text feed', sourceType: 'text', url: null, content: 'node text', parseOptions: {}, enabled: true })
  })
})
describe('SubscriptionForm', () => {
  it('returns API data unchanged when editing, including sensitive source value', async () => {
    const wrapper = mount(SubscriptionForm, { props: { item: row, saving: false, fieldErrors: {}, error: '' } })
    expect((wrapper.get('#sub-url').element as HTMLInputElement).value).toBe(row.url)
    await wrapper.get('form').trigger('submit')
    expect(wrapper.emitted('save')?.[0]?.[0]).toEqual({ name: row.name, sourceType: 'remote', url: row.url, content: null, parseOptions: row.parseOptions, enabled: true })
  })
})
