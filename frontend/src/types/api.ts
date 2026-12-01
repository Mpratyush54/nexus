export type ApiErrorBody = {
  error: {
    code: number
    message: string
    /** Stable machine reason on the teams & projects routes, e.g. "invite_expired". */
    reason?: string
    /** Same as the X-Request-ID header; matches the server log line. */
    request_id?: string
  }
}

export class ApiError extends Error {
  status: number
  code: number
  /** The server's request ID ("ref ABC123"), when the API returned one. */
  requestId?: string
  /** error.reason from the server, when it sent one ("invite_email_mismatch", …). */
  reason?: string

  constructor(status: number, message: string, code?: number, requestId?: string, reason?: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code ?? status
    this.requestId = requestId || undefined
    this.reason = reason || undefined
  }
}

export type LoginResponse = {
  token: string
  username: string
  user_id: string
}

export type MemoryItem = {
  id: string
  project_id?: string
  user_id?: string
  session_id?: string
  org_id?: string
  key: string
  content: string
  context_snippet?: string
  level: string
  scope: string
  tags?: string[]
  confidence: number
  status: 'PROPOSED' | 'CONFIRMED' | 'REJECTED' | 'SUPERSEDED' | string
  source?: string
  proposed_by?: string
  confirmed_by?: string
  superseded_by?: string
  category?: 'architecture' | 'infrastructure' | 'auth' | 'api' | 'conventions' | 'dependencies' | string
  files_affected?: string[]
  tools_used?: string[]
  supersedes_key?: string
  outcome?: 'active' | 'superseded' | 'deprecated' | 'resolved' | string
  week_bucket?: string
  use_count: number
  visibility?: MemoryShareVisibility | string
  created_at: string
  updated_at: string
}

/** Partial update body for PUT /memory/{id}. */
export type MemoryUpdatePayload = {
  key?: string
  content?: string
  tags?: string[]
  level?: string
  scope?: string
  context_snippet?: string
}

export type MemoryVersion = {
  id?: string | number
  memory_id?: string
  version: number
  key: string
  content: string
  tags?: string[]
  level?: string
  scope?: string
  edited_by?: string
  created_at: string
}

export type MemoryHistory = {
  current: MemoryVersion | null
  items: MemoryVersion[]
}

export type ProjectEvent = {
  id: number
  project_id: string
  session_id?: string
  user_id?: string
  agent_id?: string
  event_type: string
  payload?: Record<string, unknown>
  created_at: string
}

export type MemoryShareVisibility = 'private' | 'shared' | 'project' | 'public'

export type ListResponse<T> = {
  items: T[]
  count: number
  total?: number
  limit?: number
  offset?: number
  has_more?: boolean
}

export type Project = {
  id: string
  folder_name?: string
  display_name?: string
  canonical_url?: string
  root_commit?: string
  org_id?: string
  created_by?: string
  created_at?: string
  /** The organization's name; absent for personal projects. */
  org_name?: string
  /** Your effective role: OWNER, ADMIN, EDITOR, VIEWER or a custom role. */
  my_role?: string
  /** Everyone who can open it: creator, members and the organization's people. */
  member_count?: number
  /** Your own folders linked to this project, one per machine. */
  workspaces?: ProjectWorkspace[]
}

export type ProjectWorkspace = {
  machine_id: string
  path: string
}

export type Organization = {
  id: string
  name: string
  slug?: string
  created_by?: string
  created_at: string
}

export type OrganizationMember = {
  org_id: string
  user_id: string
  role: 'ADMIN' | 'MEMBER' | string
  /** Display name (GET /orgs/{id} only). */
  name?: string
  granted_by?: string
  created_at?: string
}

export type WsEnvelope = {
  type: string
  event_type?: string
  user_id?: string
  project_id?: string
  session_id?: string
  payload?: unknown
  item?: MemoryItem
  action?: 'proposed' | 'confirmed' | 'rejected' | string
  status?: 'online' | 'typing' | 'idle' | 'offline' | string
  message?: string
}
