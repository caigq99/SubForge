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

export interface APIError {
  error: { code: string; message: string; field?: string }
}
