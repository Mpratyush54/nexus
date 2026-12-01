import { apiRequest } from '@/lib/api-client'
import type { Project } from '@/types/api'

/** POST /invites/accept: what the code was for. */
export type InviteAcceptResult =
  | {
      kind: 'org'
      org_id: string
      org_name?: string
      user_id: string
      role: string
      granted_by?: string
      created_at?: string
    }
  | {
      kind: 'project'
      project_id: string
      project_name?: string
      user_id: string
      role: string
      project?: Project
    }

export const invitesApi = {
  /**
   * Accepts an organization or a project invite. When the invite names an
   * email it must be the signed-in account's, else the server answers with
   * error.reason "invite_email_mismatch".
   */
  accept(token: string) {
    return apiRequest<InviteAcceptResult>('/invites/accept', { method: 'POST', body: { token: token.trim() } })
  },
}
