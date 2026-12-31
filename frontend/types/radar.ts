export type UpdateStatus = 'to_check' | 'in_progress' | 'done' | 'wont_do'
export type Severity = 'unknown' | 'low' | 'medium' | 'high' | 'critical'
export type Confidence = 'unmatched' | 'low' | 'medium' | 'high'

export interface User {
  id: string
  email: string
  name?: string
  collectionName?: string
}

export interface Subscription {
  id: string
  enabled: boolean
  include_prereleases: boolean
  release_notifications: boolean
  security_notifications: boolean
  baseline_version?: string
  current_version?: string
  ignore_terms?: string
  debian_release?: string
  created: string
  updated: string
}

export interface Product {
  id: string
  name: string
  slug: string
  vendor: string
  description: string
  homepage: string
  repository_owner: string
  repository_name: string
  package_names: string[]
  debian_source_package: string
  cpe: string
  purl: string
  ecosystem: 'semver' | 'debian'
  custom: boolean
  vulnerability_matching: Record<string, unknown>
  cve_ids: string[]
  review_count: number
  subscription: Subscription | null
  created: string
  updated: string
}

export interface Evidence {
  kind: string
  source: string
  source_id: string
  title?: string
  url?: string
  confidence: Confidence
  summary?: string
  affected_range?: string
  fixed_version?: string
  release?: string
  status?: string
  urgency?: string
  repositories?: Record<string, string>
  source_time?: string
  payload_hash?: string
}

export interface HostImpact {
  host_id: string
  display_name: string
  installed_version: string
  affected: boolean
  applicability_status: 'unknown' | 'affected' | 'not_affected' | 'review'
  applicability_note: string
  confidence: Confidence
  report_generated: string
  last_import: string
}

export interface UpdateSummary {
  id: string
  product: Pick<Product, 'id' | 'name' | 'vendor' | 'ecosystem'>
  title: string
  previous_version: string
  target_version: string
  kind: 'release' | 'security' | 'review'
  severity: Severity
  first_seen: string
  last_seen: string
  status: UpdateStatus
  note: string
  status_updated: string
  evidence: Evidence[]
  inventory: HostImpact[]
}

export interface Release {
  id: string
  source: string
  source_id: string
  tag: string
  normalized_version: string
  title: string
  notes: string
  published: string
  prerelease: boolean
  draft: boolean
  url: string
  payload_hash: string
}

export interface Vulnerability {
  id: string
  cve_id: string
  summary: string
  published: string
  modified: string
  cvss_version: string
  cvss_vector: string
  cvss_score: number
  severity: Severity
  references: string[]
  source: string
  source_url: string
  confidence?: Confidence
  source_reference?: string
  mapping_id?: string
  affected_range?: string
  fixed_version?: string
  matching_confidence?: Confidence
}

export interface DebianFinding {
  id: string
  finding_id: string
  cve_id: string
  dsa_id: string
  description: string
  release: string
  status: string
  urgency: string
  repositories: Record<string, string>
  fixed_version: string
  fixed_version_zero: boolean
  tracker_url: string
  source_url: string
  source_time: string
  payload_hash: string
}

export interface Assessment {
  id: string
  model: string
  prompt_version: string
  input_hash: string
  urgency: 'low' | 'medium' | 'high' | 'critical'
  confidence: 'low' | 'medium' | 'high'
  rationale: string
  recommended_action: string
  evidence_refs: string[]
  timestamp: string
  label: 'AI analysis'
  advisory: true
}

export interface HistoryItem {
  id: string
  previous_status: UpdateStatus | ''
  new_status: UpdateStatus
  note: string
  timestamp: string
}

export interface SourceHealth {
  name: string
  last_success?: string
  last_attempt?: string
  next_run?: string
  state: 'pending' | 'healthy' | 'running' | 'stale' | 'failed' | 'disabled' | 'not_configured'
  error?: string
}

export interface QueueResponse {
  updates: UpdateSummary[]
  total: number
  sources: SourceHealth[]
  products?: number
}

export interface UpdateDetailResponse {
  update: UpdateSummary
  release: Release | null
  vulnerabilities: Vulnerability[]
  debian: DebianFinding[]
  assessment: Assessment | null
  history: HistoryItem[]
}

export interface ImportPackage {
  name: string
  version: string
  manager: 'dpkg' | 'rpm' | 'pacman' | 'snap' | 'flatpak'
}

export interface ImportMatch {
  package: ImportPackage
  product_id: string
  product_name: string
  confidence: Confidence
  subscribable: boolean
  selected: boolean
}

export interface ImportPreview {
  filename: string
  content_hash: string
  preview_token: string
  schema_version: string
  report_id: string
  generated_at: string
  hostname: string
  os: string
  architecture: string
  script_version: string
  package_count: number
  matches: ImportMatch[]
  match_summary: Record<Confidence, number>
  duplicate: boolean
  existing_import_id: string
  hosts: Array<{ id: string; display_name: string; hostname: string; last_import: string }>
}

export interface HostSnapshot {
  id: string
  display_name: string
  hostname: string
  os: string
  architecture: string
  script_version: string
  report_generated: string
  last_import: string
  source_content_hash: string
  import_method: 'manual_file'
  report_id: string
  package_count: number
  matched_count: number
  unmatched_count: number
  affected_count: number
  manual_import: true
}

export interface ImportRecord {
  id: string
  host_id: string
  importing_user: string
  original_filename: string
  content_hash: string
  schema_version: string
  report_generated: string
  status: 'pending' | 'imported' | 'rejected'
  match_summary: Record<string, number>
  redacted_error: string
  confirmation_event: string
  created: string
}

export interface HostsResponse {
  hosts: HostSnapshot[]
  imports: ImportRecord[]
  external_url: string
}

export interface NotificationChannel {
  id: string
  name: string
  type: 'ntfy' | 'gotify'
  server_url: string
  destination: string
  enabled: boolean
  priority: number
  tags: string
  markdown: boolean
  event_policies: Record<string, boolean>
  secret_configured: boolean
  created: string
  updated: string
}

export interface Delivery {
  id: string
  channel_id: string
  update_id: string
  event_type: string
  status: 'pending' | 'delivered' | 'failed' | 'retrying'
  response_code: number
  redacted_error: string
  timestamp: string
}

export interface Integrations {
  github_token_configured: boolean
  mistral_configured: boolean
  mistral_model: string
  openai_configured: boolean
  encryption_configured: boolean
  private_notification_targets: boolean
  external_url: string
  scheduler_paused: boolean
  sources: SourceHealth[]
}
