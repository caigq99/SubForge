import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import ShareTokensView from '../views/ShareTokensView.vue'

const response = (body: unknown, status = 200) => new Response(body === null ? null : JSON.stringify(body), { status })
const collection = { id: 4, name: 'Test collection', config: {}, sources: [], createdAt: '', updatedAt: '' }
const created = { id: 12, collectionId: 4, createdAt: '2026-01-01T00:00:00Z', expiresAt: null, revokedAt: null, token: 'one-time-secret' }
const active = { id: 12, collectionId: 4, createdAt: '2026-01-01T00:00:00Z', expiresAt: null, revokedAt: null }
afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals() })

describe('ShareTokensView', () => {
  it('shows creation secret once, clears it on close, and refreshes metadata', async () => {
    const fetch = vi.fn().mockResolvedValueOnce(response([collection])).mockResolvedValueOnce(response([])).mockResolvedValueOnce(response(created, 201)).mockResolvedValueOnce(response([active]))
    vi.stubGlobal('fetch', fetch)
    const wrapper = mount(ShareTokensView)
    await flushPromises()
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.text()).toContain('/share/one-time-secret/clash')
    expect(wrapper.text()).toContain('/share/one-time-secret/v2rayn')
    expect(wrapper.text()).toContain('仅显示这一次')
    expect(wrapper.text()).toContain('有效')
    await wrapper.get('[aria-label="关闭一次性链接"]').trigger('click')
    expect(wrapper.text()).not.toContain('one-time-secret')
    expect(wrapper.text()).not.toContain('/share/')
  })

  it('confirms revocation and reflects the server-refreshed revoked status', async () => {
    const revoked = { ...active, revokedAt: '2026-02-01T00:00:00Z' }
    const fetch = vi.fn().mockResolvedValueOnce(response([collection])).mockResolvedValueOnce(response([active])).mockResolvedValueOnce(response(null, 204)).mockResolvedValueOnce(response([revoked]))
    vi.stubGlobal('fetch', fetch)
    const confirm = vi.fn().mockReturnValue(true)
    vi.stubGlobal('confirm', confirm)
    const wrapper = mount(ShareTokensView)
    await flushPromises()
    await wrapper.get('button.danger-text').trigger('click')
    await flushPromises()
    expect(confirm).toHaveBeenCalledOnce()
    expect(wrapper.text()).toContain('已撤销')
    expect(wrapper.get('button.danger-text').element.hasAttribute('disabled')).toBe(true)
  })

  it('marks expired tokens from service metadata', async () => {
    const expired = { ...active, expiresAt: '2020-01-01T00:00:00Z' }
    vi.stubGlobal('fetch', vi.fn().mockResolvedValueOnce(response([collection])).mockResolvedValueOnce(response([expired])))
    const wrapper = mount(ShareTokensView)
    await flushPromises()
    expect(wrapper.text()).toContain('已过期')
  })
})
