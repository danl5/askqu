export interface Me {
  id: string
  email: string
  group_ids: string[]
  is_admin: boolean
}

export interface KBGroup {
  id: string
  name: string
  description?: string
}

export interface DocumentRecord {
  id: string
  space_id: string
  source_connection_id?: string
  external_id?: string
  source_url: string
  source_version?: string
  source_updated_at?: string
  title: string
  summary: string
  doc_type: string
  domain: string[]
  audience: string[]
  applies_to: string[]
  owner_type: string
  owner_id: string
  creator_id: string
  status: string
  acl_mode: string
  freshness_policy: string
  content_hash?: string
  indexed_version?: string
  updated_at: string
  lock_version: number
}

export interface DocumentDetail extends DocumentRecord {
  content_markdown?: string
  current_version?: number
  can_manage: boolean
  is_native: boolean
  allowed_groups?: string[]
  allowed_users?: string[]
  space_default_groups?: string[]
}

export interface SearchSection {
  anchor: string
  heading_path: string[]
  snippet: string
  match_reason: string
}

export interface SearchResult {
  document: DocumentRecord
  sections: SearchSection[]
  match_reason: string
}

export interface SearchResponse {
  results: SearchResult[]
  count: number
  channels?: string[] | null
  degraded?: boolean
  fallback?: FallbackInfo
}

export interface GleanResult {
  title: string
  url: string
  snippet?: string
  datasource?: string
  document_id?: string
}

export interface FallbackInfo {
  provider: string
  available: boolean
  triggered: boolean
  reason?: string
  results?: GleanResult[]
  error?: string
}

export interface ApiErrorBody {
  error?: { code?: string; message?: string }
}
