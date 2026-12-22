import { expect, test } from '@playwright/test'

const password = 'e2e-admin-password'
const secret = 'fixture-password-must-not-leak'

test('production binary: import, operators, preview, dual output, share, revoke, logout', async ({ page }) => {
  await page.goto('/')
  await page.getByLabel('管理员密码').fill(password)
  await page.getByRole('button', { name: '登录' }).click()
  await expect(page.getByText('已登录')).toBeVisible()

  const api = page.context().request
  const sessionResponse = await api.get('/api/auth/session')
  expect(sessionResponse.status()).toBe(200)
  const session = await sessionResponse.json() as { authenticated: boolean; csrfToken: string }
  expect(session.authenticated).toBe(true)
  expect(session.csrfToken).toBeTruthy()
  const jsonHeaders = { 'X-CSRF-Token': session.csrfToken }

  const imported = await api.post('/api/subscriptions', {
    headers: jsonHeaders,
    data: {
      name: 'Acceptance text import',
      sourceType: 'text',
      content: `ss://${Buffer.from(`aes-128-gcm:${secret}`).toString('base64')}@beta.example.invalid:8388#Node%20Z\nss://${Buffer.from(`aes-128-gcm:${secret}`).toString('base64')}@alpha.example.invalid:8388#Node%20A\nss://${Buffer.from(`aes-128-gcm:${secret}`).toString('base64')}@alpha.example.invalid:8388#Node%20A%20duplicate`,
    },
  })
  expect(imported.status()).toBe(201)
  const subscription = await imported.json() as { id: number; name: string; sourceType: string }
  expect(subscription.name).toBe('Acceptance text import')
  expect(subscription.sourceType).toBe('text')

  const remoteImport = await api.post('/api/subscriptions', {
    headers: jsonHeaders,
    data: {
      name: 'Acceptance remote golden fixture',
      sourceType: 'remote',
      url: 'https://raw.githubusercontent.com/caigq99/SubForge/1e8cdc7d147241b564c056d606783f27b8dd74d7/testdata/golden/minimal-v1/input.yaml',
    },
  })
  expect(remoteImport.status()).toBe(201)
  const remote = await remoteImport.json() as { id: number }

  const remoteCollectionResponse = await api.post('/api/collections', {
    headers: jsonHeaders,
    data: { name: 'Acceptance remote import', config: {}, sources: [{ type: 'subscription', subscriptionId: remote.id }] },
  })
  expect(remoteCollectionResponse.status()).toBe(201)
  const remoteCollection = await remoteCollectionResponse.json() as { id: number }
  const remotePreviewResponse = await api.post(`/api/collections/${remoteCollection.id}/preview`, { headers: jsonHeaders, data: {} })
  expect(remotePreviewResponse.status()).toBe(200)
  const remotePreview = await remotePreviewResponse.json() as { nodes: Array<{ name: string }> }
  expect(remotePreview.nodes.map(node => node.name)).toEqual(['Forge SS', 'Forge VLESS'])

  const privateImport = await api.post('/api/subscriptions', {
    headers: jsonHeaders,
    data: { name: 'Blocked private fixture', sourceType: 'remote', url: 'http://127.0.0.1:1/fixture' },
  })
  expect(privateImport.status()).toBe(201)
  const privateFixture = await privateImport.json() as { id: number }

  const operators = [
    { type: 'filter', version: 1, params: { rules: [{ field: 'name', match: 'contains', value: 'Node' }] } },
    { type: 'rename', version: 1, params: { mode: 'template', template: 'Acceptance {name}' } },
    { type: 'dedupe', version: 1, params: { mode: 'connection', keep: 'first' } },
    { type: 'sort', version: 1, params: { keys: [{ field: 'name', order: 'asc' }] } },
  ]
  const collectionResponse = await api.post('/api/collections', {
    headers: jsonHeaders,
    data: {
      name: 'Acceptance full flow',
      config: { operators },
      sources: [{ type: 'subscription', subscriptionId: subscription.id }],
    },
  })
  expect(collectionResponse.status()).toBe(201)
  const collection = await collectionResponse.json() as { id: number; config: { operators: unknown[] }; sources: unknown[] }
  expect(collection.config.operators).toHaveLength(4)
  expect(collection.sources).toHaveLength(1)

  const previewResponse = await api.post(`/api/collections/${collection.id}/preview`, {
    headers: jsonHeaders,
    data: {},
  })
  expect(previewResponse.status()).toBe(200)
  const preview = await previewResponse.json() as { preview: boolean; nodes: Array<{ name: string; auth: { password?: string } }>; outputs: Array<{ target: string; nodeCount: number }> }
  expect(preview.preview).toBe(true)
  expect(preview.nodes).toHaveLength(2)
  expect(preview.nodes.map(node => node.name)).toEqual(['Acceptance Node A', 'Acceptance Node Z'])
  expect(JSON.stringify(preview)).not.toContain(secret)
  expect(preview.nodes[0].auth.password).toBe('***')
  expect(preview.outputs.map(item => item.target).sort()).toEqual(['clash', 'v2rayn'])

  const clashResponse = await api.get(`/api/collections/${collection.id}/output/clash`)
  expect(clashResponse.status()).toBe(200)
  const clash = await clashResponse.text()
  expect(clash).toContain('Acceptance Node A')
  expect(clash).toContain(secret)

  const v2rayResponse = await api.get(`/api/collections/${collection.id}/output/v2rayn`)
  expect(v2rayResponse.status()).toBe(200)
  const encoded = (await v2rayResponse.text()).trim()
  const decoded = Buffer.from(encoded, 'base64').toString('utf8')
  expect(decoded).toContain('ss://')
  expect(decoded).toContain('Acceptance%20Node%20A')
  expect(decoded).toContain('Acceptance%20Node%20Z')
  expect(decoded).toContain(Buffer.from(`aes-128-gcm:${secret}`).toString('base64'))

  const shareResponse = await api.post(`/api/collections/${collection.id}/share-tokens`, {
    headers: jsonHeaders,
    data: {},
  })
  expect(shareResponse.status()).toBe(201)
  const share = await shareResponse.json() as { id: number; token: string; collectionId: number }
  expect(share.collectionId).toBe(collection.id)
  expect(share.token.length).toBeGreaterThanOrEqual(40)
  for (const format of ['clash', 'v2rayn']) {
    const shared = await api.get(`/share/${share.token}/${format}`)
    expect(shared.status()).toBe(200)
    const content = await shared.text()
    const visibleContent = format === 'v2rayn' ? Buffer.from(content.trim(), 'base64').toString('utf8') : content
    expect(visibleContent).toContain(format === 'clash' ? 'Acceptance Node A' : 'Acceptance%20Node%20A')
  }

  const revoked = await api.delete(`/api/collections/${collection.id}/share-tokens/${share.id}`, { headers: jsonHeaders })
  expect(revoked.status()).toBe(204)
  expect((await api.get(`/share/${share.token}/clash`)).status()).toBe(404)
  expect((await api.get(`/share/${share.token}/v2rayn`)).status()).toBe(404)

  const privateCollection = await api.post('/api/collections', {
    headers: jsonHeaders,
    data: { name: 'Private fixture SSRF boundary', config: {}, sources: [{ type: 'subscription', subscriptionId: privateFixture.id }] },
  })
  expect(privateCollection.status()).toBe(201)
  const blockedID = (await privateCollection.json() as { id: number }).id
  const blockedPreview = await api.post(`/api/collections/${blockedID}/preview`, { headers: jsonHeaders, data: {} })
  expect(blockedPreview.status()).toBe(422)
  const blockedText = await blockedPreview.text()
  expect(blockedText).toContain('preview_expand_failed')
  expect(blockedText).not.toContain('127.0.0.1')

  const logout = await api.post('/api/auth/logout', { headers: jsonHeaders })
  expect(logout.status()).toBe(204)
  const unauthorized = await api.get('/api/subscriptions')
  expect(unauthorized.status()).toBe(401)
  expect(await unauthorized.text()).toContain('unauthorized')
})
