import { apiRequest } from '@/lib/api-client'
import type { ListResponse } from '@/types/api'

export type ProjectMember = {
  user_id: string
  role?: string
}

export type ProjectRole = {
  id: string
  project_id?: string
  name: string
  description?: string
  permissions?: string[]
  is_builtin?: boolean
}

export type GitHubStatus = {
  connected: boolean
  project_id: string
  owner?: string
  repo?: string
  html_url?: string
  sync_mode?: string
  connected_by?: string
  connected_at?: string
  last_import_at?: string | null
  has_token?: boolean
  suggested_owner?: string
  suggested_repo?: string
  oauth_configured?: boolean
  oauth_linked?: boolean
}

export type GitHubRepo = {
  id: number
  full_name: string
  name: string
  owner: string
  private: boolean
  html_url: string
  default_branch?: string
  description?: string
}

export type PresencePerson = {
  user_id: string
  status: string
}

export type GitHubImportItem = {
  login: string
  github_permission: string
  mapped_role: string
  user_id?: string
  status: 'granted' | 'updated' | 'invite' | 'skipped' | string
  invite_hint?: string
  matched_by?: string
}

export type GitHubImportResult = {
  project_id: string
  owner: string
  repo: string
  imported: number
  invites: number
  count: number
  items: GitHubImportItem[]
}

export type ActiveWorkspace = {
  id?: string
  project_id?: string
  machine_id?: string
  path?: string
  user_id?: string
  branch?: string
  last_seen?: string
  is_online?: boolean
}

export type ProjectInvite = {
  id: string
  project_id?: string
  email: string
  role: string
  /** Only in the response that created it. */
  token?: string
  invited_by?: string
  created_at?: string
  expires_at?: string
  accepted_at?: string
  revoked_at?: string
}

/** POST /projects/{id}/members: the person had an account (added) or got an invite. */
export type AddProjectMemberResult =
  | { added: true; invited: false; project_id: string; user_id: string; role: string }
  | { added: false; invited: true; email_sent: boolean; invite: ProjectInvite }

export type AddProjectMemberInput = { email: string; role?: string } | { user_id: string; role?: string }

export const teamApi = {
  listMembers(projectId: string) {
    return apiRequest<ListResponse<ProjectMember>>(`/projects/${projectId}/members`)
  },
  /** Adds someone by email (an invite when they have no account yet) or by user ID. */
  addMember(projectId: string, input: AddProjectMemberInput) {
    const body: Record<string, string> = {}
    if ('email' in input) body.email = input.email.trim()
    else body.user_id = input.user_id.trim()
    if (input.role) body.role = input.role.toUpperCase()
    return apiRequest<AddProjectMemberResult>(`/projects/${projectId}/members`, { method: 'POST', body })
  },
  listInvites(projectId: string) {
    return apiRequest<ListResponse<ProjectInvite>>(`/projects/${projectId}/invites`)
  },
  revokeInvite(projectId: string, inviteId: string) {
    return apiRequest<{ revoked: boolean }>(`/projects/${projectId}/invites/${inviteId}`, { method: 'DELETE' })
  },
  revokeMember(projectId: string, userId: string) {
    return apiRequest<{ project_id: string; user_id: string; revoked: boolean }>(
      `/projects/${projectId}/members`,
      { method: 'DELETE', body: { user_id: userId } },
    )
  },
  setMemberRole(projectId: string, userId: string, role: string) {
    return apiRequest(`/projects/${projectId}/members/${userId}/role`, {
      method: 'PUT',
      body: { role },
    })
  },
  listRoles(projectId: string) {
    return apiRequest<ListResponse<ProjectRole>>(`/projects/${projectId}/roles`)
  },
  githubStatus(projectId: string) {
    return apiRequest<GitHubStatus>(`/projects/${projectId}/github/status`)
  },
  githubConnect(
    projectId: string,
    input: { owner: string; repo: string; access_token?: string; sync_mode?: string },
  ) {
    return apiRequest(`/projects/${projectId}/github/connect`, {
      method: 'POST',
      body: input,
    })
  },
  githubImport(projectId: string) {
    return apiRequest<GitHubImportResult>(`/projects/${projectId}/github/import`, {
      method: 'POST',
      body: {},
    })
  },
  githubDisconnect(projectId: string) {
    return apiRequest(`/projects/${projectId}/github/disconnect`, { method: 'DELETE' })
  },
  githubOAuthStart(projectId: string) {
    return apiRequest<{ authorize_url: string }>(
      `/projects/${projectId}/github/oauth/start?format=json`,
    )
  },
  githubRepos(projectId: string) {
    return apiRequest<ListResponse<GitHubRepo>>(`/projects/${projectId}/github/repos`)
  },
  presence(projectId: string) {
    return apiRequest<ListResponse<PresencePerson>>(`/projects/${projectId}/presence`)
  },
  activeWorkspaces(projectId: string) {
    return apiRequest<ListResponse<ActiveWorkspace> | ActiveWorkspace | ActiveWorkspace[]>(
      `/workspaces/${projectId}/active`,
    )
  },
}
