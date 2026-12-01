// Shared wording and helpers for projects, organizations, sharing and invites.
// Pure functions only, so tests can exercise them without a browser.

import { ApiError, type Project } from '@/types/api'

/** "OWNER" / "owner" → "Owner". Roles arrive in either case. */
export function roleLabel(role: string | undefined | null): string {
  const r = (role ?? '').trim().toLowerCase()
  return r ? r[0].toUpperCase() + r.slice(1) : ''
}

const ROLE_RANK: Record<string, number> = { viewer: 1, editor: 2, member: 2, admin: 3, owner: 4 }

/** True when `role` is at least `min` (custom roles count as editors). */
export function roleAtLeast(role: string | undefined | null, min: 'VIEWER' | 'EDITOR' | 'ADMIN' | 'OWNER'): boolean {
  const r = (role ?? '').trim().toLowerCase()
  if (!r) return false
  return (ROLE_RANK[r] ?? 2) >= ROLE_RANK[min.toLowerCase()]
}

/** What you may do with a project, from its my_role. The server has the final say. */
export function projectAbilities(p: Pick<Project, 'my_role'> | null | undefined) {
  const role = p?.my_role
  return {
    rename: roleAtLeast(role, 'ADMIN'),
    move: roleAtLeast(role, 'ADMIN'),
    share: roleAtLeast(role, 'ADMIN'),
    remove: roleAtLeast(role, 'ADMIN'),
  }
}

/** Friendly sentences for the server's error.reason values. */
const REASON_TEXT: Record<string, string> = {
  invite_not_found: 'That code doesn’t match an invite. Check that you copied all of it.',
  invite_revoked: 'This invite was cancelled. Ask whoever invited you for a new one.',
  invite_expired: 'This invite has expired. Invites last 14 days; ask for a new one.',
  invite_used: 'This invite has already been used. If you accepted it, you’re already in.',
  last_owner: 'You’re the only owner. Make someone else an owner first, or delete the organization.',
  not_org_member: 'You’re not a member of that organization.',
  not_project_member: 'You don’t have access to this project. Ask its owner to add you.',
  insufficient_role: 'Your role doesn’t allow this. Ask an owner or admin.',
  project_not_found: 'This project no longer exists.',
  org_not_found: 'This organization no longer exists.',
  account_lookup_unavailable: 'Nexus can’t look up email addresses right now. Try again in a minute.',
  unsupported: 'This server doesn’t support this yet.',
}

/**
 * One readable sentence for a failed teams & projects request. Uses the
 * server's reason when it sent one; the email-mismatch message keeps the
 * server's text because it names (masked) the address the invite went to.
 */
export function teamErrorText(err: unknown, fallback = 'Something went wrong. Try again.'): string {
  if (err instanceof ApiError) {
    if (err.reason === 'invite_email_mismatch') {
      return err.message || 'This invite was sent to a different email. Sign in with that email to accept it.'
    }
    if (err.reason === 'invalid_request') return err.message || fallback
    if (err.reason && REASON_TEXT[err.reason]) return REASON_TEXT[err.reason]
    if (err.status === 403) return 'You don’t have access to this. Ask an owner or admin.'
    if (err.status === 404) return 'Not found. It may have been removed.'
    if (err.status === 410) return 'This invite is no longer valid. Ask for a new one.'
    if (err.status === 501) return REASON_TEXT.unsupported
    return err.message || fallback
  }
  if (err instanceof TypeError) return 'Can’t reach Nexus. Check your connection and try again.'
  return err instanceof Error && err.message ? err.message : fallback
}

/** The link a teammate opens to accept an invite (the same one invite emails use). */
export function inviteLink(token: string, origin = typeof window === 'undefined' ? '' : window.location.origin): string {
  return `${origin}/app/org?invite=${encodeURIComponent(token)}`
}

/** Pending = not accepted, not cancelled, not expired. */
export function isPendingInvite(
  inv: { accepted_at?: string; revoked_at?: string; expires_at?: string },
  now = Date.now(),
): boolean {
  if (inv.accepted_at || inv.revoked_at) return false
  if (inv.expires_at && new Date(inv.expires_at).getTime() < now) return false
  return true
}

/** Outcome of "add by email": they were added, or they got an invite to pass on. */
export type AddOutcome =
  | { kind: 'added'; role: string }
  | { kind: 'invited'; email: string; token: string; emailSent: boolean }

export function addOutcome(
  res:
    | { added?: boolean; invited?: boolean; role?: string; email_sent?: boolean; invite?: { email: string; token?: string } }
    | null
    | undefined,
  fallbackEmail = '',
): AddOutcome {
  if (res?.invited && res.invite) {
    return { kind: 'invited', email: res.invite.email || fallbackEmail, token: res.invite.token ?? '', emailSent: Boolean(res.email_sent) }
  }
  return { kind: 'added', role: res?.role ?? '' }
}

const EMAIL = /^[^\s@]+@[^\s@]+\.[^\s@]+$/

export function looksLikeEmail(v: string): boolean {
  return EMAIL.test(v.trim())
}

export type ProjectGroup = {
  /** "personal" or the organization ID. */
  key: string
  label: string
  orgId: string | null
  projects: Project[]
}

/**
 * Personal projects first, then one group per organization (A→Z). Names come
 * from the project's org_name, else the organizations list.
 */
export function groupProjects(projects: Project[], orgs: { id: string; name: string }[] = []): ProjectGroup[] {
  const personal: Project[] = []
  const byOrg = new Map<string, ProjectGroup>()
  for (const p of projects) {
    if (!p.org_id) {
      personal.push(p)
      continue
    }
    let g = byOrg.get(p.org_id)
    if (!g) {
      const name = p.org_name?.trim() || orgs.find((o) => o.id === p.org_id)?.name || 'Organization'
      g = { key: p.org_id, label: name, orgId: p.org_id, projects: [] }
      byOrg.set(p.org_id, g)
    }
    g.projects.push(p)
  }
  const groups = [...byOrg.values()].sort((a, b) => a.label.localeCompare(b.label))
  return personal.length ? [{ key: 'personal', label: 'Personal', orgId: null, projects: personal }, ...groups] : groups
}

/** "C:\\src\\app" → "app"; keeps the whole path for the tooltip. */
export function folderName(path: string): string {
  const parts = path.split(/[\\/]+/).filter(Boolean)
  return parts[parts.length - 1] ?? path
}

/** "3 people", "Just you"; empty when the server didn't say. */
export function peopleCount(n: number | undefined): string {
  if (n == null) return ''
  if (n <= 1) return 'Just you'
  return `${n} people`
}

/**
 * The invite code from what someone pasted: the code itself, or a whole
 * invite link (…/app/org?invite=<code>).
 */
export function extractInviteCode(input: string): string {
  const v = input.trim()
  const m = /[?&](?:invite|code)=([^&#\s]+)/.exec(v)
  if (m) {
    try {
      return decodeURIComponent(m[1]).trim()
    } catch {
      return m[1].trim()
    }
  }
  return v
}
