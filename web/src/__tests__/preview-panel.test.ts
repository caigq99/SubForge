import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import PreviewPanel from '../components/PreviewPanel.vue'

const response = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status })
afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals() })

describe('PreviewPanel', () => {
  it('renders redacted node results, source reports, and output summaries without secrets', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(response({
      preview: true, collectionId: 3,
      nodes: [{ id: 'n1', name: 'Edge node', protocol: 'ss', server: 'edge.example.invalid', port: 8388, source: { type: 'subscription', id: 'sub-1', name: 'Fixture source' }, auth: { password: 'should-never-render' } }],
      sources: [{ position: 0, type: 'subscription', id: 'sub-1', name: 'Fixture source', status: 'ok', nodeCount: 1 }],
      outputs: [{ target: 'clash', contentType: 'text/yaml; charset=utf-8', nodeCount: 1 }, { target: 'v2rayn', contentType: 'text/plain; charset=utf-8', nodeCount: 1 }],
    })))
    const wrapper = mount(PreviewPanel, { props: { collectionId: 3 } })
    await wrapper.get('button[aria-label="运行预览"]').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('预览成功')
    expect(wrapper.text()).toContain('Edge node')
    expect(wrapper.text()).toContain('Fixture source')
    expect(wrapper.text()).toContain('Clash')
    expect(wrapper.text()).not.toContain('should-never-render')
    expect(wrapper.text()).not.toContain('password')
  })

  it('renders structured errors with stage and safe source/operator location', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(response({ error: {
      code: 'preview_expand_failed', message: 'collection expansion failed', stage: 'expand', position: 1, type: 'subscription', sourceId: 'sub-2',
    } }, 422)))
    const wrapper = mount(PreviewPanel, { props: { collectionId: 3 } })
    await wrapper.get('button[aria-label="运行预览"]').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('预览失败')
    expect(wrapper.text()).toContain('展开阶段')
    expect(wrapper.text()).toContain('来源 sub-2')
    expect(wrapper.text()).toContain('第 2 项')
    expect(wrapper.text()).not.toContain('secret')
  })
})
