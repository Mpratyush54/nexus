import { Building2, FolderInput, FolderPlus, KeyRound, LogOut, Pencil, Plus, RefreshCw, Trash2, UserPlus } from 'lucide-react'
import { useEffect, useMemo, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { useLocation, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { PageHeader } from '@/components/PageHeader'
import { TeamTabs } from '@/components/TeamTabs'
import { InviteResult } from '@/components/projects/InviteResult'
import { ConfirmDialog, Dialog, inputClass } from '@/components/projects/ProjectDialogs'
import { ProjectMeta } from '@/components/projects/ProjectMeta'
import { Button } from '@/components/ui/Button'
import { GlassPanel } from '@/components/ui/GlassPanel'
import { StatusPill } from '@/components/ui/StatusPill'
import { useToast } from '@/components/ui/Toast'
import { orgsApi, type OrgInvite } from '@/api/orgs'
import {
  useAcceptInvite,
  useAddOrgMember,
  useAttachOrgProject,
  useCreateOrg,
  useCreateOrgProject,
  useDeleteOrg,
  useLeaveOrg,
  useOrg,
  useOrgs,
  useRemoveOrgMember,
  useRenameOrg,
  useSetOrgMemberRole,
} from '@/hooks/useOrgs'
import { useProjects } from '@/hooks/useProjects'
import { initialsOf, usePeople } from '@/hooks/usePeople'
import { queryKeys } from '@/lib/query-keys'
import { projectLabel } from '@/lib/project-label'
import {
  addOutcome,
  extractInviteCode,
  isPendingInvite,
  looksLikeEmail,
  projectAbilities,
  roleLabel,
  teamErrorText,
  type AddOutcome,
} from '@/lib/teams'
import { useAuth } from '@/providers/AuthProvider'
import { formatRelative } from '@/utils/format'

const ROLE_HELP: Record<string, string> = {
  OWNER: 'Full control, including other owners',
  ADMIN: 'Adds people and manages every project here',
  MEMBER: 'Opens and edits the organization’s projects',
}

const errorText = teamErrorText

function Section({
  title,
  description,
  aside,
  children,
  id,
}: {
  id?: string
  title: string
  description?: string
  aside?: ReactNode
  children: ReactNode
}) {
  return (
    <GlassPanel id={id} className="scroll-mt-24 space-y-4 p-5">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0 flex-1 basis-60">
          <h2 className="text-sm font-medium text-fg">{title}</h2>
          {description ? <p className="mt-0.5 text-xs text-fg-dim">{description}</p> : null}
        </div>
        {aside}
      </div>
      {children}
    </GlassPanel>
  )
}

export function OrgPage() {
  const { orgId: orgIdParam } = useParams()
  const navigate = useNavigate()
  const { push } = useToast()
  const orgs = useOrgs()
  const [selected, setSelected] = useState<string | null>(orgIdParam ?? null)
  // Invite emails link to /app/org?invite=<code>: open "Join with a code" filled in.
  const [params, setParams] = useSearchParams()
  const [inviteCode] = useState(() => params.get('invite') ?? '')
  const [panel, setPanel] = useState<'none' | 'create' | 'join'>(() => (inviteCode ? 'join' : 'none'))
  useEffect(() => {
    if (params.has('invite')) setParams({}, { replace: true })
  }, [params, setParams])

  useEffect(() => {
    if (orgIdParam) {
      setSelected(orgIdParam)
      return
    }
    const list = orgs.data ?? []
    if ((!selected || !list.some((o) => o.id === selected)) && list.length > 0) {
      setSelected(list[0].id)
    }
  }, [orgIdParam, orgs.data, selected])

  const list = orgs.data ?? []
  const choose = (id: string) => {
    setSelected(id)
    navigate(`/app/org/${id}`)
  }

  return (
    <div className="space-y-8">
      <TeamTabs />
      <PageHeader
        title="Team & org"
        description="An organization groups people and projects. Everyone in it can open its projects’ chats and memory."
        actions={
          <>
            <Button
              type="button"
              size="sm"
              variant={panel === 'join' ? 'primary' : 'secondary'}
              onClick={() => setPanel((p) => (p === 'join' ? 'none' : 'join'))}
            >
              <KeyRound className="h-3.5 w-3.5" />
              Join with a code
            </Button>
            <Button
              type="button"
              size="sm"
              variant={panel === 'create' ? 'primary' : 'secondary'}
              onClick={() => setPanel((p) => (p === 'create' ? 'none' : 'create'))}
            >
              <Plus className="h-3.5 w-3.5" />
              New organization
            </Button>
          </>
        }
      >
        {list.length > 1 ? (
          <label className="flex max-w-sm items-center gap-2">
            <span className="text-xs text-fg-dim">Organization</span>
            <select
              value={selected ?? ''}
              onChange={(e) => choose(e.target.value)}
              className="h-9 flex-1 rounded-lg border border-border bg-raised px-2 text-sm text-fg outline-none focus:border-amber"
            >
              {list.map((o) => (
                <option key={o.id} value={o.id}>
                  {o.name}
                </option>
              ))}
            </select>
          </label>
        ) : null}
      </PageHeader>

      {panel === 'create' ? (
        <CreateOrgForm
          onDone={(id) => {
            setPanel('none')
            choose(id)
            push({ title: 'Organization created', tone: 'teal' })
          }}
          onCancel={() => setPanel('none')}
        />
      ) : null}
      {panel === 'join' ? (
        <JoinForm
          initialCode={inviteCode}
          onJoinedOrg={(orgId) => {
            setPanel('none')
            choose(orgId)
          }}
          onJoinedProject={() => setPanel('none')}
          onCancel={() => setPanel('none')}
        />
      ) : null}

      {orgs.isLoading ? (
        <GlassPanel className="p-6">
          <p className="text-sm text-muted" role="status">
            Loading your organizations…
          </p>
        </GlassPanel>
      ) : orgs.isError ? (
        <GlassPanel className="flex flex-wrap items-center justify-between gap-3 p-5">
          <p className="text-sm text-danger">Couldn’t load organizations. {errorText(orgs.error)}</p>
          <Button type="button" size="sm" variant="secondary" onClick={() => void orgs.refetch()}>
            <RefreshCw className="h-3.5 w-3.5" />
            Try again
          </Button>
        </GlassPanel>
      ) : list.length === 0 ? (
        <GlassPanel className="space-y-3 p-6">
          <Building2 className="h-5 w-5 text-amber" aria-hidden />
          <h2 className="text-base font-medium text-fg">You’re not in an organization yet</h2>
          <p className="max-w-lg text-sm text-fg-dim">
            Your own projects work without one, and you can share any project with people directly. Create an
            organization when a group of people should open the same projects, or join one with an invite code.
          </p>
          <div className="flex flex-wrap gap-2">
            <Button type="button" size="sm" onClick={() => setPanel('create')}>
              New organization
            </Button>
            <Button type="button" size="sm" variant="secondary" onClick={() => setPanel('join')}>
              Join with a code
            </Button>
          </div>
        </GlassPanel>
      ) : selected ? (
        <OrgDetail
          orgId={selected}
          onGone={() => {
            setSelected(null)
            navigate('/app/org', { replace: true })
          }}
        />
      ) : null}
    </div>
  )
}

function CreateOrgForm({ onDone, onCancel }: { onDone: (id: string) => void; onCancel: () => void }) {
  const createOrg = useCreateOrg()
  const [name, setName] = useState('')
  const [slug, setSlug] = useState('')
  const submit = (e: FormEvent) => {
    e.preventDefault()
    const n = name.trim()
    if (!n) return
    createOrg.mutate({ name: n, slug: slug.trim() || undefined }, { onSuccess: (org) => onDone(org.id) })
  }
  return (
    <GlassPanel className="p-5">
      <form onSubmit={submit} className="grid gap-3 sm:grid-cols-[1fr_12rem_auto] sm:items-end">
        <label className="block">
          <span className="mb-1 block text-xs text-fg-dim">Name</span>
          <input value={name} onChange={(e) => setName(e.target.value)} required className={inputClass} placeholder="Acme Labs" />
        </label>
        <label className="block">
          <span className="mb-1 block text-xs text-fg-dim">Short name (optional)</span>
          <input value={slug} onChange={(e) => setSlug(e.target.value)} className={`${inputClass} font-mono`} placeholder="acme" />
        </label>
        <div className="flex gap-2">
          <Button type="submit" size="sm" disabled={createOrg.isPending}>
            {createOrg.isPending ? 'Creating…' : 'Create'}
          </Button>
          <Button type="button" size="sm" variant="ghost" onClick={onCancel}>
            Cancel
          </Button>
        </div>
      </form>
      {createOrg.isError ? <p className="mt-2 text-xs text-danger">{errorText(createOrg.error)}</p> : null}
    </GlassPanel>
  )
}

function JoinForm({
  onJoinedOrg,
  onJoinedProject,
  onCancel,
  initialCode = '',
}: {
  onJoinedOrg: (orgId: string) => void
  onJoinedProject: () => void
  onCancel: () => void
  initialCode?: string
}) {
  const { push } = useToast()
  const { setProjectId } = useAuth()
  const navigate = useNavigate()
  const [code, setCode] = useState(initialCode)
  const accept = useAcceptInvite()
  const submit = (e: FormEvent) => {
    e.preventDefault()
    const t = extractInviteCode(code)
    if (!t) return
    accept.mutate(t, {
      onSuccess: (res) => {
        if (res.kind === 'project') {
          const name = res.project_name || (res.project ? projectLabel(res.project) : 'the project')
          push({ title: `You joined ${name}`, detail: `Role: ${roleLabel(res.role)}`, tone: 'teal' })
          setProjectId(res.project_id)
          onJoinedProject()
          navigate('/app/team')
          return
        }
        push({ title: `You joined ${res.org_name || 'the organization'}`, detail: `Role: ${roleLabel(res.role)}`, tone: 'teal' })
        onJoinedOrg(res.org_id)
      },
    })
  }
  return (
    <GlassPanel className="p-5">
      <form onSubmit={submit} className="grid gap-3 sm:grid-cols-[1fr_auto] sm:items-end">
        <label className="block">
          <span className="mb-1 block text-xs text-fg-dim">
            {initialCode
              ? 'Your invite code is filled in. Select Join to accept.'
              : 'Invite code or link, for a project or an organization'}
          </span>
          <input
            value={code}
            onChange={(e) => setCode(e.target.value)}
            required
            autoFocus={!initialCode}
            autoComplete="off"
            spellCheck={false}
            className={`${inputClass} font-mono`}
            placeholder="Paste the code or link"
          />
        </label>
        <div className="flex gap-2">
          <Button type="submit" size="sm" disabled={accept.isPending}>
            {accept.isPending ? 'Joining…' : 'Join'}
          </Button>
          <Button type="button" size="sm" variant="ghost" onClick={onCancel}>
            Cancel
          </Button>
        </div>
      </form>
      {accept.isError ? (
        <p role="alert" className="mt-2 text-xs text-danger">
          {teamErrorText(accept.error)}
        </p>
      ) : null}
    </GlassPanel>
  )
}

function OrgDetail({ orgId, onGone }: { orgId: string; onGone: () => void }) {
  const { user } = useAuth()
  const detail = useOrg(orgId)
  const [dialog, setDialog] = useState<'none' | 'rename' | 'leave' | 'delete'>('none')

  const myRole = useMemo(() => {
    const uid = user?.userId
    if (!uid) return ''
    return detail.data?.members.find((m) => m.user_id === uid)?.role ?? ''
  }, [detail.data, user?.userId])
  const isOwner = myRole === 'OWNER'
  const canManage = isOwner || myRole === 'ADMIN'

  if (detail.isLoading) {
    return (
      <GlassPanel className="p-6">
        <p className="text-sm text-muted" role="status">
          Loading organization…
        </p>
      </GlassPanel>
    )
  }
  if (detail.isError || !detail.data) {
    return (
      <GlassPanel className="flex flex-wrap items-center justify-between gap-3 p-5">
        <p className="text-sm text-danger">Couldn’t open this organization. {errorText(detail.error)}</p>
        <Button type="button" size="sm" variant="secondary" onClick={() => void detail.refetch()}>
          <RefreshCw className="h-3.5 w-3.5" />
          Try again
        </Button>
      </GlassPanel>
    )
  }

  const org = detail.data.organization
  return (
    <div className="space-y-4">
      <GlassPanel className="flex flex-wrap items-center justify-between gap-3 p-5">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-2">
            <h2 className="truncate text-lg font-medium text-fg">{org.name}</h2>
            {myRole ? (
              <StatusPill tone={canManage ? 'teal' : 'neutral'}>{`You: ${roleLabel(myRole)}`}</StatusPill>
            ) : null}
          </div>
          <p className="mt-1 text-xs text-muted">
            {detail.data.members.length} {detail.data.members.length === 1 ? 'person' : 'people'} ·{' '}
            {detail.data.projects.length} {detail.data.projects.length === 1 ? 'project' : 'projects'}
            {org.created_at ? ` · created ${formatRelative(org.created_at)}` : ''}
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-1.5">
          {canManage ? (
            <Button type="button" size="sm" variant="secondary" onClick={() => setDialog('rename')}>
              <Pencil className="h-3.5 w-3.5" />
              Rename
            </Button>
          ) : null}
          <Button type="button" size="sm" variant="ghost" onClick={() => setDialog('leave')}>
            <LogOut className="h-3.5 w-3.5" />
            Leave
          </Button>
          {isOwner ? (
            <Button type="button" size="sm" variant="ghost" className="hover:text-danger" onClick={() => setDialog('delete')}>
              <Trash2 className="h-3.5 w-3.5" />
              Delete
            </Button>
          ) : null}
        </div>
      </GlassPanel>
      <OrgDialogs
        key={dialog}
        kind={dialog}
        orgId={orgId}
        name={org.name}
        projectCount={detail.data.projects.length}
        onClose={() => setDialog('none')}
        onGone={onGone}
      />

      <MembersSection orgId={orgId} members={detail.data.members} isOwner={isOwner} canManage={canManage} />
      {canManage ? <InvitesSection orgId={orgId} orgName={org.name} isOwner={isOwner} /> : null}
      <ProjectsSection orgId={orgId} orgName={org.name} projects={detail.data.projects} canManage={canManage} />
      <AdminTools orgId={orgId} canManage={canManage} />
    </div>
  )
}

function MembersSection({
  orgId,
  members,
  isOwner,
  canManage,
}: {
  orgId: string
  members: { user_id: string; role: string; name?: string; created_at?: string }[]
  isOwner: boolean
  canManage: boolean
}) {
  const { user } = useAuth()
  const { nameFor } = usePeople()
  const { push } = useToast()
  const setRole = useSetOrgMemberRole(orgId)
  const remove = useRemoveOrgMember(orgId)
  const assignable = isOwner ? ['OWNER', 'ADMIN', 'MEMBER'] : ['ADMIN', 'MEMBER']

  return (
    <Section
      title="People"
      description={canManage ? 'Change roles or remove people. Add new people by email below.' : 'Only owners and admins can change membership.'}
      aside={<StatusPill tone="accent">{`${members.length}`}</StatusPill>}
    >
      <ul className="divide-y divide-border">
        {members.map((m) => {
          const isSelf = m.user_id === user?.userId
          const label = m.name && m.name !== m.user_id ? m.name : nameFor(m.user_id, { you: false })
          const lockOwner = m.role === 'OWNER' && !isOwner
          return (
            <li key={m.user_id} className="flex flex-wrap items-center gap-3 py-3">
              <div className="app-avatar flex h-9 w-9 items-center justify-center rounded-full bg-raised text-[10px] font-medium">
                {initialsOf(label)}
              </div>
              <div className="min-w-0 flex-1">
                <p className="truncate text-sm text-fg" title={m.user_id}>
                  {label}
                  {isSelf ? <span className="ml-2 text-xs text-muted">(you)</span> : null}
                </p>
                <p className="text-[11px] text-muted">{ROLE_HELP[m.role] ?? m.role}</p>
              </div>
              {canManage && !lockOwner && !isSelf ? (
                <select
                  aria-label={`Role for ${label}`}
                  value={m.role}
                  disabled={setRole.isPending}
                  onChange={(e) =>
                    setRole.mutate(
                      { userId: m.user_id, role: e.target.value },
                      {
                        onSuccess: () => push({ title: 'Role updated', detail: `${label}: ${roleLabel(e.target.value)}` }),
                        onError: (err) => push({ title: 'Couldn’t change role', detail: errorText(err), tone: 'danger' }),
                      },
                    )
                  }
                  className="h-9 rounded-lg border border-border bg-raised px-2 text-xs text-fg outline-none focus:border-amber"
                >
                  {assignable.map((r) => (
                    <option key={r} value={r}>
                      {roleLabel(r)}
                    </option>
                  ))}
                </select>
              ) : (
                <StatusPill>{roleLabel(m.role)}</StatusPill>
              )}
              {canManage && !isSelf && !lockOwner ? (
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  disabled={remove.isPending}
                  onClick={() => {
                    if (!window.confirm(`Remove ${label} from this organization?`)) return
                    remove.mutate(m.user_id, {
                      onSuccess: () => push({ title: 'Removed', detail: label }),
                      onError: (err) => push({ title: 'Couldn’t remove', detail: errorText(err), tone: 'danger' }),
                    })
                  }}
                >
                  Remove
                </Button>
              ) : null}
            </li>
          )
        })}
      </ul>
    </Section>
  )
}

function InvitesSection({ orgId, orgName, isOwner }: { orgId: string; orgName: string; isOwner: boolean }) {
  const qc = useQueryClient()
  const { push } = useToast()
  const [email, setEmail] = useState('')
  const [role, setRole] = useState('MEMBER')
  const [fresh, setFresh] = useState<(AddOutcome & { email: string }) | null>(null)
  const invites = useQuery({
    queryKey: queryKeys.orgs.invites(orgId),
    queryFn: () => orgsApi.listInvites(orgId),
  })
  const add = useAddOrgMember(orgId)
  const revoke = useMutation({
    mutationFn: (id: string) => orgsApi.revokeInvite(orgId, id),
    onSuccess: () => void qc.invalidateQueries({ queryKey: queryKeys.orgs.invites(orgId) }),
  })
  const pending = (invites.data?.items ?? []).filter((inv: OrgInvite) => isPendingInvite(inv))
  const roles = isOwner ? ['OWNER', 'ADMIN', 'MEMBER'] : ['ADMIN', 'MEMBER']
  // The Team page's "Invite by email" links to #invite: bring the form into view.
  const location = useLocation()
  const emailRef = useRef<HTMLInputElement>(null)
  useEffect(() => {
    if (location.hash !== '#invite') return
    const el = document.getElementById('invite')
    el?.scrollIntoView({ block: 'start', behavior: window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth' })
    emailRef.current?.focus({ preventScroll: true })
  }, [location.hash])

  return (
    <Section
      id="invite"
      title="Add people"
      description="Enter their email. People who already use Nexus join right away; anyone else gets an invite to pass on."
      aside={pending.length ? <StatusPill tone="amber">{`${pending.length} pending`}</StatusPill> : null}
    >
      <form
        onSubmit={(e) => {
          e.preventDefault()
          const v = email.trim()
          if (!looksLikeEmail(v)) return
          setFresh(null)
          add.mutate(
            { email: v, role },
            {
              onSuccess: (res) => {
                const outcome = addOutcome(res, v)
                setEmail('')
                if (outcome.kind === 'added') push({ title: 'Added', detail: `${v} is now in ${orgName}.`, tone: 'teal' })
                else setFresh({ ...outcome, email: outcome.email || v })
              },
            },
          )
        }}
        className="flex flex-wrap items-end gap-2"
      >
        <label className="block min-w-0 flex-1">
          <span className="mb-1 block text-xs text-fg-dim">Email</span>
          <input
            ref={emailRef}
            value={email}
            onChange={(e) => setEmail(e.target.value)}
            type="email"
            required
            placeholder="name@company.dev"
            className={inputClass}
          />
        </label>
        <select
          aria-label="Role"
          value={role}
          onChange={(e) => setRole(e.target.value)}
          className="h-10 rounded-lg border border-border bg-raised px-2 text-xs text-fg outline-none focus:border-amber"
        >
          {roles.map((r) => (
            <option key={r} value={r}>
              {roleLabel(r)}
            </option>
          ))}
        </select>
        <Button type="submit" size="sm" disabled={add.isPending}>
          <UserPlus className="h-3.5 w-3.5" />
          {add.isPending ? 'Adding…' : 'Add'}
        </Button>
      </form>
      {add.isError ? (
        <p role="alert" className="text-xs text-danger">
          {errorText(add.error)}
        </p>
      ) : null}
      {fresh?.kind === 'invited' ? (
        <InviteResult email={fresh.email} token={fresh.token} emailSent={fresh.emailSent} place={orgName} onDismiss={() => setFresh(null)} />
      ) : null}

      {invites.isLoading ? (
        <p className="text-xs text-muted">Loading invites…</p>
      ) : invites.isError ? (
        <p className="text-xs text-danger">Couldn’t load invites. {errorText(invites.error)}</p>
      ) : pending.length === 0 ? (
        <p className="text-xs text-muted">No pending invites.</p>
      ) : (
        <ul className="divide-y divide-border">
          {pending.map((inv: OrgInvite) => (
            <li key={inv.id} className="flex flex-wrap items-center gap-3 py-2.5">
              <div className="min-w-0 flex-1">
                <p className="truncate text-sm text-fg">{inv.email}</p>
                <p className="text-[11px] text-muted">
                  {roleLabel(inv.role)}
                  {inv.created_at ? ` · sent ${formatRelative(inv.created_at)}` : ''}
                  {inv.expires_at ? ` · expires ${new Date(inv.expires_at).toLocaleDateString(undefined, { month: 'short', day: 'numeric' })}` : ''}
                </p>
              </div>
              <Button
                type="button"
                size="sm"
                variant="ghost"
                disabled={revoke.isPending}
                onClick={() =>
                  revoke.mutate(inv.id, {
                    onSuccess: () => push({ title: 'Invite cancelled', detail: inv.email }),
                    onError: (err) => push({ title: 'Couldn’t cancel', detail: errorText(err), tone: 'danger' }),
                  })
                }
              >
                Cancel invite
              </Button>
            </li>
          ))}
        </ul>
      )}
    </Section>
  )
}

function ProjectsSection({
  orgId,
  orgName,
  projects,
  canManage,
}: {
  orgId: string
  orgName: string
  projects: { id: string; folder_name?: string; display_name?: string; canonical_url?: string }[]
  canManage: boolean
}) {
  const { setProjectId } = useAuth()
  const navigate = useNavigate()
  const { push } = useToast()
  const qc = useQueryClient()
  const mine = useProjects()
  const createProject = useCreateOrgProject(orgId)
  const attach = useAttachOrgProject(orgId)
  const [name, setName] = useState('')
  const [panel, setPanel] = useState<'none' | 'new' | 'existing'>('none')
  const storage = useQuery({
    queryKey: queryKeys.orgs.storage(orgId),
    enabled: canManage,
    queryFn: () => orgsApi.storage(orgId),
  })
  const capture = useMutation({
    mutationFn: ({ projectId, enabled }: { projectId: string; enabled: boolean }) => orgsApi.setCapture(projectId, enabled),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: queryKeys.orgs.storage(orgId) })
      void qc.invalidateQueries({ queryKey: queryKeys.orgs.audit(orgId) })
    },
  })
  // Your projects that can move here: not already here, and you manage them.
  const movable = (mine.data ?? []).filter((p) => p.org_id !== orgId && projectAbilities(p).move)
  const summaries = new Map((mine.data ?? []).map((p) => [p.id, p]))
  const toggle = (next: 'new' | 'existing') => setPanel((v) => (v === next ? 'none' : next))

  return (
    <Section
      title="Projects"
      description="Everyone in the organization can open and edit these projects. Owners and admins manage them."
      aside={
        <div className="flex flex-wrap gap-1.5 whitespace-nowrap">
          <Button type="button" size="sm" variant={panel === 'existing' ? 'primary' : 'secondary'} onClick={() => toggle('existing')}>
            <FolderInput className="h-3.5 w-3.5" />
            Add existing
          </Button>
          <Button type="button" size="sm" variant={panel === 'new' ? 'primary' : 'secondary'} onClick={() => toggle('new')}>
            <FolderPlus className="h-3.5 w-3.5" />
            New project
          </Button>
        </div>
      }
    >
      {panel === 'new' ? (
        <form
          onSubmit={(e) => {
            e.preventDefault()
            const n = name.trim()
            if (!n) return
            createProject.mutate(
              { display_name: n },
              {
                onSuccess: (p) => {
                  push({ title: 'Project created', detail: `${projectLabel(p)} · ${orgName}`, tone: 'teal' })
                  setName('')
                  setPanel('none')
                },
              },
            )
          }}
          className="flex flex-wrap items-end gap-2 rounded-lg border border-border bg-raised/30 p-3"
        >
          <label className="block min-w-[12rem] flex-1">
            <span className="mb-1 block text-xs text-fg-dim">Project name</span>
            <input autoFocus value={name} onChange={(e) => setName(e.target.value)} required maxLength={200} placeholder="Checkout service" className={inputClass} />
          </label>
          <Button type="submit" size="md" disabled={createProject.isPending || !name.trim()}>
            {createProject.isPending ? 'Creating…' : 'Create'}
          </Button>
          {createProject.isError ? <p className="basis-full text-xs text-danger">{errorText(createProject.error)}</p> : null}
        </form>
      ) : null}
      {panel === 'existing' ? (
        <div className="space-y-2 rounded-lg border border-border bg-raised/30 p-3">
          <p className="text-xs text-fg-dim">
            Pick one of your projects to move into {orgName}. Its chats, memory and linked folders come with it, and everyone here can open it.
          </p>
          {mine.isLoading ? (
            <p className="text-xs text-muted">Loading your projects…</p>
          ) : movable.length === 0 ? (
            <p className="text-xs text-muted">
              None to add. Only projects you own or manage can be moved, and the ones here already are.
            </p>
          ) : (
            <ul className="max-h-72 space-y-1.5 overflow-auto">
              {movable.map((p) => (
                <li key={p.id} className="flex flex-wrap items-center gap-2 rounded-lg border border-border bg-surface px-3 py-2">
                  <div className="min-w-0 flex-1">
                    <p className="truncate text-sm text-fg">{projectLabel(p)}</p>
                    <ProjectMeta project={p} />
                  </div>
                  <Button
                    type="button"
                    size="sm"
                    disabled={attach.isPending}
                    onClick={() =>
                      attach.mutate(p.id, {
                        onSuccess: () => push({ title: `Moved to ${orgName}`, detail: projectLabel(p), tone: 'teal' }),
                        onError: (err) => push({ title: 'Couldn’t move it', detail: errorText(err), tone: 'danger' }),
                      })
                    }
                  >
                    {attach.isPending && attach.variables === p.id ? 'Moving…' : 'Move here'}
                  </Button>
                </li>
              ))}
            </ul>
          )}
        </div>
      ) : null}
      {projects.length === 0 ? (
        <p className="text-sm text-muted">No projects here yet. Create one, or move in one of your own projects with “Add existing”.</p>
      ) : (
        <ul className="space-y-2">
          {projects.map((p) => {
            const row = storage.data?.projects?.find((item) => item.project_id === p.id)
            const captureOn = row ? row.capture_enabled : true
            const full = summaries.get(p.id)
            return (
              <li key={p.id} className="flex flex-wrap items-center gap-2 rounded-lg border border-border bg-raised/40 px-3 py-2.5">
                <div className="min-w-0 flex-1">
                  <p className="truncate text-sm text-fg">{projectLabel(full ?? p)}</p>
                  {full ? (
                    <ProjectMeta project={full} showOrg={false} />
                  ) : (
                    <p className="truncate text-[11px] text-muted">{row ? `${row.session_count} chats` : ''}</p>
                  )}
                </div>
                {canManage && row ? (
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    title="Whether Desktop saves chats from this project"
                    disabled={capture.isPending}
                    onClick={() =>
                      capture.mutate(
                        { projectId: p.id, enabled: !captureOn },
                        {
                          onSuccess: () => push({ title: captureOn ? 'Chat saving off' : 'Chat saving on', detail: projectLabel(p) }),
                          onError: (err) => push({ title: 'Couldn’t change', detail: errorText(err), tone: 'danger' }),
                        },
                      )
                    }
                  >
                    {captureOn ? 'Saving chats' : 'Not saving chats'}
                  </Button>
                ) : null}
                <Button
                  type="button"
                  size="sm"
                  variant="secondary"
                  onClick={() => {
                    setProjectId(p.id)
                    navigate('/app/dashboard')
                  }}
                >
                  Open
                </Button>
              </li>
            )
          })}
        </ul>
      )}
    </Section>
  )
}

/** Rename, leave and delete for the organization. */
function OrgDialogs({
  kind,
  orgId,
  name,
  projectCount,
  onClose,
  onGone,
}: {
  kind: 'none' | 'rename' | 'leave' | 'delete'
  orgId: string
  name: string
  projectCount: number
  onClose: () => void
  onGone: () => void
}) {
  const { push } = useToast()
  const rename = useRenameOrg(orgId)
  const leave = useLeaveOrg(orgId)
  const del = useDeleteOrg(orgId)
  const [newName, setNewName] = useState(name)
  if (kind === 'rename') {
    return (
      <Dialog title="Rename organization" description="Everyone in it sees the new name." onClose={onClose}>
        <form
          onSubmit={(e) => {
            e.preventDefault()
            const n = newName.trim()
            if (!n) return
            rename.mutate(n, {
              onSuccess: () => {
                push({ title: 'Organization renamed', detail: n, tone: 'teal' })
                onClose()
              },
            })
          }}
        >
          <input autoFocus aria-label="Name" value={newName} onChange={(e) => setNewName(e.target.value)} maxLength={200} required className={inputClass} />
          {rename.isError ? (
            <p role="alert" className="mt-3 text-xs text-danger">
              {errorText(rename.error)}
            </p>
          ) : null}
          <div className="mt-5 flex justify-end gap-2">
            <Button type="button" variant="ghost" size="sm" onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" size="sm" disabled={rename.isPending || !newName.trim()}>
              {rename.isPending ? 'Saving…' : 'Save'}
            </Button>
          </div>
        </form>
      </Dialog>
    )
  }
  if (kind === 'leave') {
    return (
      <ConfirmDialog
        title={`Leave ${name}?`}
        description="You’ll lose access to its projects, except ones you were added to directly. An owner or admin can add you back."
        confirmLabel="Leave organization"
        busyLabel="Leaving…"
        danger
        busy={leave.isPending}
        error={leave.error}
        onClose={onClose}
        onConfirm={() =>
          leave.mutate(undefined, {
            onSuccess: () => {
              push({ title: `You left ${name}` })
              onClose()
              onGone()
            },
          })
        }
      />
    )
  }
  if (kind === 'delete') {
    return (
      <ConfirmDialog
        title={`Delete ${name}?`}
        description={
          <>
            The organization, its memberships and pending invites are removed.{' '}
            {projectCount
              ? `Its ${projectCount === 1 ? 'project stays' : `${projectCount} projects stay`}, with chats and memory, as a personal project of whoever created ${projectCount === 1 ? 'it' : 'each one'}. People lose access unless they were added to a project directly.`
              : 'It has no projects.'}{' '}
            This can’t be undone.
          </>
        }
        confirmLabel="Delete organization"
        busyLabel="Deleting…"
        danger
        busy={del.isPending}
        error={del.error}
        onClose={onClose}
        onConfirm={() =>
          del.mutate(undefined, {
            onSuccess: () => {
              push({ title: `${name} deleted` })
              onClose()
              onGone()
            },
          })
        }
      />
    )
  }
  return null
}

/** Rare, admin-only tools stay folded away so the page reads as people + projects. */
function AdminTools({ orgId, canManage }: { orgId: string; canManage: boolean }) {
  const { nameFor } = usePeople()
  const { push } = useToast()
  const qc = useQueryClient()
  const [open, setOpen] = useState(false)
  const [offboardUser, setOffboardUser] = useState('')
  const [offboardReceiver, setOffboardReceiver] = useState('')
  const [preview, setPreview] = useState<{ sessions: number; grants: number; tokens: number } | null>(null)
  const audit = useQuery({
    queryKey: queryKeys.orgs.audit(orgId),
    enabled: open,
    queryFn: () => orgsApi.audit(orgId),
  })
  const shares = useQuery({
    queryKey: queryKeys.orgs.shares(orgId),
    enabled: open && canManage,
    queryFn: () => orgsApi.shares(orgId),
  })
  const storage = useQuery({
    queryKey: queryKeys.orgs.storage(orgId),
    enabled: open && canManage,
    queryFn: () => orgsApi.storage(orgId),
  })
  const revokeShare = useMutation({
    mutationFn: ({ sessionId, userId }: { sessionId: string; userId: string }) => orgsApi.revokeShare(orgId, sessionId, userId),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: queryKeys.orgs.shares(orgId) })
      void qc.invalidateQueries({ queryKey: queryKeys.orgs.audit(orgId) })
    },
  })
  const previewOffboard = useMutation({
    mutationFn: (userId: string) => orgsApi.offboardPreview(orgId, userId),
    onSuccess: (data) => setPreview(data),
  })
  const runOffboard = useMutation({
    mutationFn: (input: { from_user_id: string; to_user_id: string }) => orgsApi.offboard(orgId, input),
    onSuccess: () => {
      setPreview(null)
      setOffboardUser('')
      setOffboardReceiver('')
      void qc.invalidateQueries({ queryKey: queryKeys.orgs.all })
    },
  })

  return (
    <details
      className="rounded-2xl border border-border bg-surface/40 px-5 py-4"
      onToggle={(e) => setOpen((e.currentTarget as HTMLDetailsElement).open)}
    >
      <summary className="cursor-pointer text-sm font-medium text-fg">
        {canManage ? 'Activity log and admin tools' : 'Your activity in this organization'}
      </summary>
      {open ? (
        <div className="mt-4 space-y-6">
          <div className="space-y-2">
            <h3 className="text-xs font-medium uppercase tracking-wide text-muted">Activity log</h3>
            {audit.isLoading ? <p className="text-xs text-muted">Loading…</p> : null}
            {audit.isError ? <p className="text-xs text-danger">{errorText(audit.error)}</p> : null}
            <ul className="space-y-1">
              {(audit.data?.items ?? []).map((ev, i) => (
                <li key={`${ev.at}-${ev.action}-${i}`} className="text-xs text-fg-dim">
                  <span className="text-fg">{ev.action.replaceAll('.', ' ')}</span>
                  {ev.actor_user_id ? ` · ${nameFor(ev.actor_user_id)}` : ''} · {formatRelative(ev.at)}
                </li>
              ))}
              {audit.isSuccess && (audit.data?.items ?? []).length === 0 ? <li className="text-xs text-muted">Nothing yet.</li> : null}
            </ul>
          </div>

          {canManage ? (
            <div className="space-y-2">
              <h3 className="text-xs font-medium uppercase tracking-wide text-muted">Saved chats per person</h3>
              <p className="text-[11px] text-muted">Counts only. Chat titles stay private to their owner.</p>
              <ul className="space-y-1 text-sm text-fg">
                {(storage.data?.members ?? []).map((row) => (
                  <li key={row.user_id} className="flex justify-between gap-3">
                    <span className="truncate text-xs" title={row.user_id}>{nameFor(row.user_id)}</span>
                    <span className="text-xs text-fg-dim">
                      {row.session_count} chats
                      {row.last_active_at ? ` · ${formatRelative(row.last_active_at)}` : ''}
                    </span>
                  </li>
                ))}
                {storage.isSuccess && (storage.data?.members ?? []).length === 0 ? (
                  <li className="text-xs text-muted">No saved chats yet.</li>
                ) : null}
              </ul>
            </div>
          ) : null}

          {canManage ? (
            <div className="space-y-2">
              <h3 className="text-xs font-medium uppercase tracking-wide text-muted">Shared chats</h3>
              <ul className="divide-y divide-border">
                {(shares.data?.items ?? []).map((row) => (
                  <li key={`${row.session_id}-${row.grantee_id}`} className="flex flex-wrap items-center gap-3 py-2">
                    <span className="min-w-0 flex-1 truncate text-xs text-fg-dim">
                      {nameFor(row.owner_id)} → {nameFor(row.grantee_id)}
                      {row.live ? ' · live' : ''}
                    </span>
                    <Button
                      type="button"
                      size="sm"
                      variant="ghost"
                      disabled={revokeShare.isPending}
                      onClick={() =>
                        revokeShare.mutate(
                          { sessionId: row.session_id, userId: row.grantee_id },
                          {
                            onSuccess: () => push({ title: 'Share removed', tone: 'teal' }),
                            onError: (err) => push({ title: 'Couldn’t remove share', detail: errorText(err), tone: 'danger' }),
                          },
                        )
                      }
                    >
                      Stop sharing
                    </Button>
                  </li>
                ))}
                {shares.isSuccess && (shares.data?.items ?? []).length === 0 ? (
                  <li className="py-1 text-xs text-muted">No shared chats.</li>
                ) : null}
              </ul>
            </div>
          ) : null}

          {canManage ? (
            <div className="space-y-2">
              <h3 className="text-xs font-medium uppercase tracking-wide text-muted">Someone is leaving</h3>
              <p className="text-[11px] text-muted">
                Moves their organization chats to another person and signs out their tokens. Preview first.
              </p>
              <form
                onSubmit={(e) => {
                  e.preventDefault()
                  const from = offboardUser.trim()
                  if (from) previewOffboard.mutate(from, { onError: (err) => push({ title: 'Preview failed', detail: errorText(err), tone: 'danger' }) })
                }}
                className="flex flex-wrap items-end gap-2"
              >
                <label className="block min-w-0 flex-1">
                  <span className="mb-1 block text-xs text-fg-dim">Leaving (user ID)</span>
                  <input
                    value={offboardUser}
                    onChange={(e) => {
                      setOffboardUser(e.target.value)
                      setPreview(null)
                    }}
                    className={`${inputClass} font-mono`}
                  />
                </label>
                <label className="block min-w-0 flex-1">
                  <span className="mb-1 block text-xs text-fg-dim">Takes over (user ID)</span>
                  <input value={offboardReceiver} onChange={(e) => setOffboardReceiver(e.target.value)} className={`${inputClass} font-mono`} />
                </label>
                <Button type="submit" size="sm" variant="secondary" disabled={previewOffboard.isPending}>
                  Preview
                </Button>
              </form>
              {preview ? (
                <div className="flex flex-wrap items-center gap-3 rounded-lg border border-border bg-raised/40 px-3 py-2.5">
                  <p className="flex-1 text-xs text-fg">
                    {preview.sessions} chats · {preview.grants} shares · {preview.tokens} tokens
                  </p>
                  <Button
                    type="button"
                    size="sm"
                    disabled={
                      runOffboard.isPending ||
                      !offboardUser.trim() ||
                      !offboardReceiver.trim() ||
                      offboardUser.trim() === offboardReceiver.trim()
                    }
                    onClick={() => {
                      if (!window.confirm('Move these chats and sign out the leaving person’s tokens?')) return
                      runOffboard.mutate(
                        { from_user_id: offboardUser.trim(), to_user_id: offboardReceiver.trim() },
                        {
                          onSuccess: (res) => push({ title: 'Done', detail: `${res.sessions_transferred} chats moved`, tone: 'teal' }),
                          onError: (err) => push({ title: 'Couldn’t finish', detail: errorText(err), tone: 'danger' }),
                        },
                      )
                    }}
                  >
                    Confirm
                  </Button>
                </div>
              ) : null}
            </div>
          ) : null}
        </div>
      ) : null}
    </details>
  )
}
