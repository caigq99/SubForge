export interface Subscription {
  id: number
  name: string
  sourceType: 'remote' | 'text'
  url: string | null
  content: string | null
  parseOptions: Record<string, unknown>
  enabled: boolean
  createdAt: string
  updatedAt: string
}

export interface ManagedFile {
  id: number
  name: string
  content: string
  createdAt: string
  updatedAt: string
}

export interface CollectionSource {
  type: 'subscription' | 'file'
  subscriptionId: number | null
  fileId: number | null
  position: number
  options: Record<string, unknown>
}

export interface Collection {
  id: number
  name: string
  config: Record<string, unknown>
  sources: CollectionSource[]
  createdAt: string
  updatedAt: string
}

export interface APIError {
  error: { code: string; message: string; field?: string }
}
export interface AuthStatus {
  authenticated: boolean
  csrfToken?: string
}

export interface CollectionOperator {
  type?: unknown
  version?: unknown
  params?: unknown
  [key: string]: unknown
}

export interface ShareToken {
  id: number
  collectionId: number
  createdAt: string
  expiresAt: string | null
  revokedAt: string | null
}

export interface CreatedShareToken extends ShareToken {
  token: string
}

export interface PreviewNode {
  id?: string
  name: string
  protocol: string
  server: string
  port: number
  source?: { type?: string; id?: string; name?: string; index?: number }
}

export interface PreviewSourceReport {
  position: number
  type: string
  id: string
  name: string
  status: string
  nodeCount: number
}

export interface PreviewOutput {
  target: string
  contentType: string
  nodeCount: number
}

export interface PreviewResponse {
  preview: boolean
  collectionId: number
  nodes: PreviewNode[]
  sources: PreviewSourceReport[]
  outputs: PreviewOutput[]
}

export interface PreviewError {
  code: string
  message: string
  stage?: string
  field?: string
  position?: number
  index?: number
  type?: string
  sourceId?: string
}
