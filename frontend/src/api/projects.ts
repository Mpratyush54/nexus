import { apiDownload, apiRequest } from '@/lib/api-client'
import type { ListResponse, Project } from '@/types/api'

export type ResolveProjectInput = {
  folder_name?: string
  canonical_url?: string
  root_commit?: string
}

export type ExportMemory = {
  key: string
  content: string
  level?: string
  scope?: string
  tags?: string[]
  status?: string
  visibility?: string
}

export type ProjectExport = {
  version: number
  exported_at: string
  project?: Project
  memories: ExportMemory[]
}

export type ImportResult = {
  project_id: string
  imported: number
  skipped: number
  errors?: string[]
}

export type ForkResult = {
  project: Project
  source_id: string
  memories_copied: number
  memories_skipped: number
  branches_copied: number
}

export type CreateProjectInput = {
  display_name: string
  /** Put it in this organization; omit for a personal project. */
  org_id?: string
}

export type DeleteProjectResult = { deleted: boolean; project_id: string }

export const projectsApi = {
  list() {
    return apiRequest<ListResponse<Project>>('/projects')
  },

  /** POST /projects: a new project you own, personal or in one of your organizations. */
  create(input: CreateProjectInput) {
    const body: CreateProjectInput = { display_name: input.display_name.trim() }
    if (input.org_id) body.org_id = input.org_id
    return apiRequest<Project>('/projects', { method: 'POST', body })
  },

  /** PATCH /projects/{id}: needs admin or owner. */
  rename(projectId: string, displayName: string) {
    return apiRequest<Project>(`/projects/${encodeURIComponent(projectId)}`, {
      method: 'PATCH',
      body: { display_name: displayName.trim() },
    })
  },

  /** DELETE /projects/{id}: removes it, and everything in it, for everyone. */
  remove(projectId: string) {
    return apiRequest<DeleteProjectResult>(`/projects/${encodeURIComponent(projectId)}`, { method: 'DELETE' })
  },

  /** PUT /projects/{id}/org: move into an organization, or null to make it personal again. */
  setOrg(projectId: string, orgId: string | null) {
    return apiRequest<Project>(`/projects/${encodeURIComponent(projectId)}/org`, {
      method: 'PUT',
      body: { org_id: orgId || null },
    })
  },

  resolve(input: ResolveProjectInput) {
    return apiRequest<Project>('/projects/resolve', {
      method: 'POST',
      body: input,
    })
  },

  exportJson(projectId: string) {
    return apiRequest<ProjectExport>(`/projects/${projectId}/export?format=json`)
  },

  async downloadExport(projectId: string, format: 'json' | 'yaml' | 'markdown') {
    const { blob, filename } = await apiDownload(`/projects/${projectId}/export?format=${format}`)
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = filename
    a.click()
    URL.revokeObjectURL(url)
  },

  importMemories(projectId: string, memories: ExportMemory[]) {
    return apiRequest<ImportResult>(`/projects/${projectId}/import`, {
      method: 'POST',
      body: { memories },
    })
  },

  importMarkdown(projectId: string, markdown: string) {
    return apiRequest<ImportResult>(`/projects/${projectId}/import`, {
      method: 'POST',
      body: { markdown },
    })
  },

  fork(projectId: string, input?: { folder_name?: string; display_name?: string }) {
    return apiRequest<ForkResult>(`/projects/${projectId}/fork`, {
      method: 'POST',
      body: input ?? {},
    })
  },
}
