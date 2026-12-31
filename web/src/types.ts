export interface Me {
  id: string
  email: string
  group_ids: string[]
  is_admin: boolean
  must_change_password?: boolean
}

export interface KBGroup {
  id: string
  name: string
  description?: string
}

export interface AdminUser {
  id: string
  email: string
  display_name: string
  active: boolean
  is_admin: boolean
  groups: string[]
}

export interface AdminGroup extends KBGroup {
  description: string
  members: string[]
}

export interface APITokenInfo {
  id: string
  user_id: string
  name: string
  prefix: string
  created_at: string
  expires_at?: string
  last_used_at?: string
}

export interface GitHubSourceStatus {
  id: string
  display_name: string
  status: string
  branch: string
  domain: string
  owner_group: string
  default_group: string
  reader_group: string
  last_commit: string
  documents: number
  last_synced_at?: string
  last_acl_synced_at?: string
  config?: GitHubSourceConfig
}

export interface GitHubPathTagRule {
  prefix: string
  tags?: string[]
  doc_type?: string
}

export interface GitHubSourceConfig {
  owner?: string
  repo?: string
  branch?: string
  space_name?: string
  domain?: string
  owner_group?: string
  default_group?: string
  reader_group?: string
  allowed_users?: string[]
  include?: string[]
  exclude?: string[]
  default_tags?: string[]
  path_tag_rules?: GitHubPathTagRule[]
}

export interface SourceSyncRun {
  id: string
  status: 'running' | 'success' | 'error'
  started_at: string
  finished_at?: string
  added: number
  updated: number
  deleted: number
  unchanged: number
  error?: string
}

// UserSource is the managed/shared view of a source (stats included);
// discover entries carry only the minimal metadata.
export interface UserSource {
  id: string
  kind: string
  display_name: string
  description: string
  owner_user_id?: string
  created_by: string
  status: string
  last_synced_at?: string
  config?: GitHubSourceConfig
  documents_total: number
  documents_active: number
  indexed: number
  summarized: number
  has_secret: boolean
  last_run?: SourceSyncRun
}

export interface DiscoverSource {
  id: string
  kind: string
  display_name: string
  description: string
  owner_user_id?: string
  status: string
}

export interface AccessRequest {
  id: string
  source_id: string
  source_name: string
  source_kind: string
  requester_user_id: string
  message: string
  status: 'pending' | 'approved' | 'denied'
  created_at: string
  decided_by?: string
  decided_at?: string
}

export interface SourcesResponse {
  managed: UserSource[]
  shared: UserSource[]
  discover: DiscoverSource[]
  access_requests: AccessRequest[]
  my_requests: AccessRequest[]
  secrets_enabled: boolean
  token_configured: boolean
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
  summary_source?: 'existing' | 'human' | 'frontmatter' | 'llm' | ''
  summary_model?: string
  summary_generated_at?: string
  summary_input_hash?: string
  summary_prompt_version?: string
  doc_type: string
  domain: string[]
  audience: string[]
  applies_to: string[]
  tags: string[]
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
  reviewed_at?: string
  review_due_at?: string
}

export interface ReviewQueueItem {
  doc_id: string
  title: string
  owner_type: string
  owner_id: string
  freshness_policy: string
  review_due_at?: string
  reviewed_at?: string
  overdue: boolean
}

export interface TagConfirmItem {
  doc_id: string
  title: string
  owner_type: string
  owner_id: string
  tags: string[]
}

export interface DocFeedback {
  id: string
  doc_id: string
  doc_title: string
  owner_type: string
  owner_id: string
  reporter_user_id: string
  kind: 'wrong' | 'outdated' | 'wrong_perspective' | 'duplicate'
  comment: string
  status: 'open' | 'resolved'
  created_at: string
  resolved_by?: string
  resolved_at?: string
}

export interface DuplicateDoc {
  doc_id: string
  title: string
  owner_type: string
  owner_id: string
  source_id: string
  updated_at: string
}

export interface DuplicateCluster {
  content_hash: string
  docs: DuplicateDoc[]
}

export interface OwnerlessDoc {
  doc_id: string
  title: string
  owner_type: string
  owner_id: string
  reason: 'user_inactive' | 'group_empty'
  updated_at: string
}

export interface WorkspaceResponse {
  reviews: ReviewQueueItem[]
  tag_confirmations: TagConfirmItem[]
  feedback: DocFeedback[]
  duplicates: DuplicateCluster[]
  ownerless?: OwnerlessDoc[]
}

export interface QualityWindow {
  days: number
  queries: number
  no_results: number
  no_result_rate: number
}

export interface TopQuery {
  query: string
  count: number
  no_result: boolean
}

export interface NoResultSample {
  principal_id: string
  query: string
  ts: string
}

export interface QualityStats {
  windows: QualityWindow[]
  top_queries: TopQuery[]
  no_result_samples: NoResultSample[]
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
  relevance?: 'high' | 'medium' | 'low'
  relevance_score?: number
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

export interface SummaryJob {
  id: string
  created_by: string
  status: 'running' | 'succeeded' | 'partial' | 'failed' | 'cancelled'
  model: string
  prompt_version: string
  total: number
  queued: number
  running: number
  succeeded: number
  failed: number
  skipped: number
  created_at: string
  started_at?: string
  finished_at?: string
  last_error?: string
  errors?: { doc_id: string; title: string; error: string; attempts: number }[]
}
