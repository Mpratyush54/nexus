import { motion } from 'framer-motion'
import { Building2, ExternalLink, FolderGit2, Pencil, Trash2, UserPlus } from 'lucide-react'
import { useEffect, useMemo, useRef, useState, type FormEvent, type RefObject } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { Advanced } from '@/components/Advanced'
import { TeamTabs } from '@/components/TeamTabs'
import { InviteResult } from '@/components/projects/InviteResult'
import { ProjectDialogs, inputClass, type ProjectDialogState } from '@/components/projects/ProjectDialogs'
import { ProjectMeta } from '@/components/projects/ProjectMeta'
import { Button } from '@/components/ui/Button'
import { GlassPanel } from '@/components/ui/GlassPanel'
import { StatusPill } from '@/components/ui/StatusPill'
import { useToast } from '@/components/ui/Toast'
import {
  useAddMember,
  useGitHubConnect,
  useGitHubDisconnect,
  useGitHubImport,
  useGitHubOAuthStart,
  useGitHubRepos,
  useGitHubStatus,
  useMembers,
  useProjectInvites,
  useProjectPresence,
  useRevokeMember,
  useRevokeProjectInvite,
  useRoles,
  useSetMemberRole,
} from '@/hooks/useTeam'
import { useCurrentProject } from '@/hooks/useProjects'
import { useAuth } from '@/providers/AuthProvider'
import { ApiError } from '@/types/api'
import type { GitHubImportItem } from '@/api/team'
import { formatRelative } from '@/utils/format'
import { initialsOf, usePeople } from '@/hooks/usePeople'
import { projectLabel } from '@/lib/project-label'
import {
  addOutcome,
  isPendingInvite,
  looksLikeEmail,
  projectAbilities,
  roleAtLeast,
  roleLabel,
  teamErrorText,
  type AddOutcome,
} from '@/lib/teams'

// Roles someone can be given here. Owner is never offered: the creator owns
// the project, and nobody changes their own role.
const ASSIGNABLE_ROLES = ['ADMIN', 'EDITOR', 'VIEWER'] as const
const ROLE_HINT: Record<string, string> = {
  admin: 'Can add and remove people',
  editor: 'Can edit memory',
  member: 'Can edit memory',
  viewer: 'Can read chats and memory',
}

export function TeamPage() {
  const { projectId, user } = useAuth()
  const { push } = useToast()
  const [params, setParams] = useSearchParams()
  const { current } = useCurrentProject()
  const members = useMembers()
  const roles = useRoles()
  const github = useGitHubStatus()
  const presence = useProjectPresence()
  const { nameFor } = usePeople()
  const setRole = useSetMemberRole()
  const revoke = useRevokeMember()
  const connect = useGitHubConnect()
  const disconnect = useGitHubDisconnect()
  const doImport = useGitHubImport()
  const oauthStart = useGitHubOAuthStart()

  const [dialog, setDialog] = useState<ProjectDialogState>({ kind: 'none' })
  const [showRepos, setShowRepos] = useState(false)
  const [importItems, setImportItems] = useState<GitHubImportItem[] | null>(null)
  const addRef = useRef<HTMLInputElement>(null)

  const can = projectAbilities(current)
  const myRole = current?.my_role ?? ''
  const suggestedOwner = github.data?.suggested_owner?.trim() || ''
  const suggestedRepo = github.data?.suggested_repo?.trim() || ''
  const connected = Boolean(github.data?.connected)
  const oauthLinked = Boolean(github.data?.oauth_linked)
  const oauthConfigured = Boolean(github.data?.oauth_configured)
  const repos = useGitHubRepos(showRepos && !connected && (oauthLinked || oauthConfigured))

  useEffect(() => {
    const flag = params.get('github')
    if (!flag) return
    if (flag === 'linked') {
      setShowRepos(true)
      push({ title: 'GitHub connected', detail: 'Pick a repository to link', tone: 'teal' })
    } else if (flag === 'error') {
      push({
        title: 'GitHub connect failed',
        detail: params.get('message') || 'OAuth error',
        tone: 'danger',
      })
    }
    setParams({}, { replace: true })
  }, [params, push, setParams])

  useEffect(() => {
    if (oauthLinked && !connected) setShowRepos(true)
  }, [oauthLinked, connected])

  const onlineByUser = useMemo(() => {
    const map = new Set<string>()
    for (const p of presence.data ?? []) {
      if (p.user_id && p.status !== 'offline') map.add(p.user_id)
    }
    if (user?.userId) map.add(user.userId)
    return map
  }, [presence.data, user?.userId])

  // One option per role, whatever case the server uses; the server's own
  // spelling wins so the value we send back is one it knows.
  const roleOptions = useMemo(() => {
    const byKey = new Map<string, string>()
    // The project's own roles when the server lists them; the built-ins otherwise.
    if (!roles.data?.length) for (const r of ASSIGNABLE_ROLES) byKey.set(r.toLowerCase(), r)
    for (const r of roles.data ?? []) {
      const key = r.name?.trim().toLowerCase()
      if (key && key !== 'owner') byKey.set(key, r.name)
    }
    return [...byKey.values()]
  }, [roles.data])

  const runImport = () => {
    doImport.mutate(undefined, {
      onSuccess: (res) => {
        setImportItems(res.items)
        setShowRepos(false)
        push({
          title: 'Import complete',
          detail: `${res.imported} granted · ${res.invites} need signup`,
          tone: 'teal',
        })
      },
      onError: (err) =>
        push({
          title: 'Import failed',
          detail: err instanceof ApiError ? err.message : 'Unknown error',
          tone: 'danger',
        }),
    })
  }

  const linkAndImport = (owner: string, repo: string) => {
    connect.mutate(
      { owner, repo, sync_mode: 'one_time' },
      {
        onSuccess: () => runImport(),
        onError: (err) =>
          push({
            title: 'Connect failed',
            detail: err instanceof ApiError ? err.message : 'Unknown error',
            tone: 'danger',
          }),
      },
    )
  }

  const onPrimaryGitHub = () => {
    if (connected) {
      runImport()
      return
    }
    if (suggestedOwner && suggestedRepo) {
      linkAndImport(suggestedOwner, suggestedRepo)
      return
    }
    if (oauthLinked) {
      setShowRepos(true)
      return
    }
    if (oauthConfigured) {
      oauthStart.mutate(undefined, {
        onSuccess: (res) => {
          window.location.href = res.authorize_url
        },
        onError: (err) =>
          push({
            title: 'Could not start GitHub',
            detail: err instanceof ApiError ? err.message : 'Unknown error',
            tone: 'danger',
          }),
      })
      return
    }
    push({
      title: 'GitHub OAuth not configured',
      detail: 'Set GITHUB_CLIENT_ID / SECRET on the server, or resolve a project from a GitHub remote.',
      tone: 'amber',
    })
  }

  const importBusy = connect.isPending || doImport.isPending || oauthStart.isPending
  const repoURL =
    github.data?.html_url ||
    (github.data?.owner && github.data?.repo
      ? `https://github.com/${github.data.owner}/${github.data.repo}`
      : '')

  if (!projectId) {
    return (
      <div className="space-y-6">
        <TeamTabs />
        <p className="py-10 text-sm text-muted">
          Pick a project in the sidebar to see who can open it, or <Link to="/app/projects" className="text-fg underline underline-offset-4">see all your projects</Link>.
        </p>
      </div>
    )
  }

  const title = current ? projectLabel(current) : 'This project'
  const canEditRoles = roleAtLeast(myRole, 'ADMIN') || !current?.my_role

  return (
    <div className="space-y-8">
      <TeamTabs />
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div className="min-w-0">
          <h1 className="truncate text-2xl font-semibold tracking-tight text-fg">{title}</h1>
          <p className="mt-1 text-sm text-fg-dim">People who can open this project’s chats and memory.</p>
          {current ? (
            <div className="mt-2">
              <ProjectMeta project={current} />
            </div>
          ) : null}
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {can.share ? (
            <Button
              type="button"
              size="sm"
              onClick={() => {
                addRef.current?.scrollIntoView({ block: 'center', behavior: 'smooth' })
                addRef.current?.focus({ preventScroll: true })
              }}
            >
              <UserPlus className="h-3.5 w-3.5" />
              Add people
            </Button>
          ) : null}
          {current && can.rename ? (
            <Button type="button" size="sm" variant="secondary" onClick={() => setDialog({ kind: 'rename', project: current })}>
              <Pencil className="h-3.5 w-3.5" />
              Rename
            </Button>
          ) : null}
          {current && can.move ? (
            <Button type="button" size="sm" variant="secondary" onClick={() => setDialog({ kind: 'move', project: current })}>
              <Building2 className="h-3.5 w-3.5" />
              {current.org_id ? 'Move' : 'Move to organization'}
            </Button>
          ) : null}
          {current && can.remove ? (
            <Button
              type="button"
              size="sm"
              variant="ghost"
              aria-label="Delete project"
              onClick={() => setDialog({ kind: 'delete', project: current })}
            >
              <Trash2 className="h-3.5 w-3.5" />
            </Button>
          ) : null}
        </div>
      </div>

      {current?.org_id ? (
        <GlassPanel className="flex flex-wrap items-center gap-3 px-5 py-3.5">
          <Building2 className="h-4 w-4 shrink-0 text-amber" aria-hidden />
          <p className="min-w-0 flex-1 text-sm text-fg-dim">
            Everyone in <span className="text-fg">{current.org_name || 'its organization'}</span> can open and edit this project. Its
            owners and admins can manage it. People below were added directly.
          </p>
          <Link to={`/app/org/${current.org_id}`} className="text-xs text-fg-dim underline-offset-4 hover:text-fg hover:underline">
            Organization
          </Link>
        </GlassPanel>
      ) : null}

      {can.share || !current ? <AddPeople inputRef={addRef} projectName={title} roleOptions={roleOptions} canGrantAdmin={roleAtLeast(myRole, 'ADMIN')} /> : null}

      <GlassPanel className="space-y-4 p-5">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h2 className="text-sm font-medium text-fg">People</h2>
          <div className="flex items-center gap-3">
            <div className="flex -space-x-2">
              {(members.data ?? []).slice(0, 8).map((m, i) => (
                <motion.div
                  key={m.user_id}
                  initial={{ opacity: 0, y: 6 }}
                  animate={{ opacity: 1, y: 0 }}
                  transition={{ delay: i * 0.04 }}
                  title={`${nameFor(m.user_id, { you: false })} · ${onlineByUser.has(m.user_id) ? 'online' : 'away'}`}
                  className="app-avatar relative flex h-7 w-7 items-center justify-center rounded-full border border-border bg-raised text-[9px] font-medium text-fg"
                >
                  {initialsOf(nameFor(m.user_id, { you: false }))}
                  <span
                    className={[
                      'absolute bottom-0 right-0 h-1.5 w-1.5 rounded-full border border-surface',
                      onlineByUser.has(m.user_id) ? 'bg-teal' : 'bg-muted',
                    ].join(' ')}
                  />
                </motion.div>
              ))}
            </div>
            <StatusPill tone="accent">{`${(members.data ?? []).length} added`}</StatusPill>
          </div>
        </div>

        <ul className="divide-y divide-border">
          {(members.data ?? []).map((m) => {
            const isSelf = m.user_id === user?.userId
            const isOwner = (m.role ?? '').toLowerCase() === 'owner'
            const locked = isOwner || isSelf || !canEditRoles
            return (
              <li key={m.user_id} className="flex flex-wrap items-center gap-3 py-3">
                <div className="app-avatar flex h-9 w-9 items-center justify-center rounded-full bg-raised text-[10px] font-medium" aria-hidden>
                  {initialsOf(nameFor(m.user_id, { you: false }))}
                </div>
                <div className="min-w-0 flex-1">
                  <p className="truncate text-sm text-fg" title={m.user_id}>
                    {nameFor(m.user_id, { you: false })}
                    {isSelf ? <span className="ml-2 text-xs text-muted">(you)</span> : null}
                  </p>
                  <p className="text-xs text-fg-dim">
                    {onlineByUser.has(m.user_id) ? 'Online' : 'Away'}
                  </p>
                </div>
                {locked ? (
                  <span
                    className="inline-flex h-9 items-center rounded-lg px-2 text-xs text-fg-dim"
                    title={isOwner ? 'Created this project; full control' : isSelf ? 'You can’t change your own role' : undefined}
                  >
                    {roleLabel(m.role ?? 'EDITOR')}
                  </span>
                ) : (
                  <select
                    aria-label={`Role for ${nameFor(m.user_id, { you: false })}`}
                    value={roleOptions.find((r) => r.toLowerCase() === (m.role ?? 'editor').toLowerCase()) ?? m.role ?? 'EDITOR'}
                    disabled={setRole.isPending}
                    onChange={(e) =>
                      setRole.mutate(
                        { userId: m.user_id, role: e.target.value },
                        {
                          onSuccess: () => push({ title: 'Role updated', detail: roleLabel(e.target.value) }),
                          onError: (err) => push({ title: 'Couldn’t change role', detail: teamErrorText(err), tone: 'danger' }),
                        },
                      )
                    }
                    className="h-9 rounded-lg border border-border bg-raised px-2 text-xs text-fg outline-none focus:border-amber"
                  >
                    {roleOptions.map((r) => (
                      <option key={r} value={r} title={ROLE_HINT[r.toLowerCase()]}>
                        {roleLabel(r)}
                      </option>
                    ))}
                  </select>
                )}
                {!locked ? (
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    disabled={revoke.isPending}
                    onClick={() =>
                      revoke.mutate(m.user_id, {
                        onSuccess: () => push({ title: 'Removed', detail: nameFor(m.user_id, { you: false }) }),
                        onError: (err) => push({ title: 'Couldn’t remove', detail: teamErrorText(err), tone: 'danger' }),
                      })
                    }
                  >
                    Remove
                    <span className="sr-only"> {nameFor(m.user_id, { you: false })}</span>
                  </Button>
                ) : null}
              </li>
            )
          })}
          {members.isLoading ? <li className="py-6 text-sm text-muted">Loading people…</li> : null}
          {members.isError ? <li className="py-6 text-sm text-danger">Couldn’t load people. {teamErrorText(members.error)}</li> : null}
        </ul>
        {!can.share && current ? (
          <p className="text-xs text-muted">Only the project’s owner and admins can add or remove people.</p>
        ) : null}
      </GlassPanel>

      {can.share ? <PendingInvites /> : null}

      <Advanced title="Import from GitHub" summary="Add everyone who works on the project’s GitHub repository.">
        <GlassPanel className="space-y-4 p-5">
          <div className="flex flex-wrap items-center gap-2">
            <FolderGit2 className="h-4 w-4 text-fg-dim" />
            <h2 className="text-sm font-medium text-fg">GitHub</h2>
            {connected ? (
              <StatusPill tone="teal">{`${github.data?.owner ?? ''}/${github.data?.repo ?? ''}`}</StatusPill>
            ) : suggestedOwner && suggestedRepo ? (
              <StatusPill tone="accent">{`${suggestedOwner}/${suggestedRepo}`}</StatusPill>
            ) : oauthLinked ? (
              <StatusPill tone="teal">account linked</StatusPill>
            ) : (
              <StatusPill>not linked</StatusPill>
            )}
          </div>
          <p className="text-xs text-fg-dim">
            Connect with GitHub, pick a repo, import collaborators. No typing owner or token.
          </p>

          <div className="flex flex-wrap items-center gap-2">
            <Button type="button" size="sm" onClick={onPrimaryGitHub} disabled={importBusy}>
              {importBusy
                ? 'Working…'
                : connected
                  ? 'Import collaborators'
                  : suggestedOwner && suggestedRepo
                    ? 'Import from GitHub'
                    : oauthLinked
                      ? 'Choose repository'
                      : 'Connect GitHub'}
            </Button>
            {connected && repoURL ? (
              <a
                href={repoURL}
                target="_blank"
                rel="noreferrer"
                className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-border px-3 text-xs text-fg-dim hover:border-border-strong hover:text-fg"
              >
                <ExternalLink className="h-3.5 w-3.5" />
                Open repo
              </a>
            ) : null}
            {connected ? (
              <Button
                type="button"
                size="sm"
                variant="ghost"
                disabled={disconnect.isPending}
                onClick={() =>
                  disconnect.mutate(undefined, {
                    onSuccess: () => {
                      setImportItems(null)
                      push({ title: 'GitHub disconnected' })
                    },
                  })
                }
              >
                Disconnect
              </Button>
            ) : null}
            {github.data?.last_import_at ? (
              <span className="self-center text-xs text-muted">
                Last import {formatRelative(github.data.last_import_at)}
              </span>
            ) : null}
          </div>

          {showRepos && !connected ? (
            <div className="max-h-72 space-y-1 overflow-y-auto border-t border-border pt-3">
              {repos.isLoading ? <p className="text-sm text-muted">Loading your repositories…</p> : null}
              {repos.isError ? (
                <p className="text-sm text-danger">
                  {repos.error instanceof ApiError ? repos.error.message : 'Could not list repos'}
                </p>
              ) : null}
              {(repos.data ?? []).map((r) => (
                <button
                  key={r.id}
                  type="button"
                  disabled={importBusy}
                  onClick={() => linkAndImport(r.owner, r.name)}
                  className="flex w-full items-center justify-between gap-3 rounded-lg px-3 py-2 text-left text-sm hover:bg-raised"
                >
                  <span className="min-w-0">
                    <span className="block truncate font-mono text-fg">{r.full_name}</span>
                    {r.description ? (
                      <span className="block truncate text-xs text-muted">{r.description}</span>
                    ) : null}
                  </span>
                  <StatusPill tone={r.private ? 'amber' : 'neutral'}>{r.private ? 'private' : 'public'}</StatusPill>
                </button>
              ))}
              {!repos.isLoading && !(repos.data ?? []).length && oauthLinked ? (
                <p className="text-sm text-muted">No repositories returned for this GitHub account.</p>
              ) : null}
            </div>
          ) : null}

          {importItems ? (
            <ul className="max-h-64 space-y-2 overflow-y-auto border-t border-border pt-3">
              {importItems.map((item) => (
                <li key={item.login} className="flex flex-wrap items-center justify-between gap-2 text-sm">
                  <span className="font-mono text-fg">@{item.login}</span>
                  <span className="text-xs text-fg-dim">
                    {item.github_permission} → {item.mapped_role}
                  </span>
                  <StatusPill tone={item.status === 'invite' ? 'amber' : item.status === 'skipped' ? 'neutral' : 'teal'}>
                    {item.status}
                  </StatusPill>
                </li>
              ))}
            </ul>
          ) : null}
        </GlassPanel>
      </Advanced>

      <ProjectDialogs state={dialog} onClose={() => setDialog({ kind: 'none' })} />
    </div>
  )
}

/** Add by email: an existing account is added at once; anyone else gets an invite to pass on. */
function AddPeople({
  inputRef,
  projectName,
  roleOptions,
  canGrantAdmin,
}: {
  inputRef: RefObject<HTMLInputElement | null>
  projectName: string
  roleOptions: string[]
  canGrantAdmin: boolean
}) {
  const add = useAddMember()
  const { push } = useToast()
  const [email, setEmail] = useState('')
  const [role, setRole] = useState('EDITOR')
  const [result, setResult] = useState<(AddOutcome & { email: string }) | null>(null)
  const options = roleOptions.filter((r) => canGrantAdmin || r.toLowerCase() !== 'admin')

  const submit = (e: FormEvent) => {
    e.preventDefault()
    const v = email.trim()
    if (!looksLikeEmail(v)) {
      push({ title: 'Enter an email address', detail: 'For example name@company.dev', tone: 'amber' })
      return
    }
    setResult(null)
    add.mutate(
      { email: v, role },
      {
        onSuccess: (res) => {
          const outcome = addOutcome(res, v)
          setEmail('')
          if (outcome.kind === 'added') {
            push({ title: 'Added', detail: `${v} can now open ${projectName} as ${roleLabel(outcome.role || role)}.`, tone: 'teal' })
          } else {
            setResult({ ...outcome, email: outcome.email || v })
          }
        },
      },
    )
  }

  return (
    <GlassPanel className="space-y-3 p-5" id="add-people">
      <div>
        <h2 className="text-sm font-medium text-fg">Add people</h2>
        <p className="mt-0.5 text-xs text-fg-dim">
          Enter their email. If they already use Nexus they’re added right away; if not, you get an invite to send them.
        </p>
      </div>
      <form onSubmit={submit} className="flex flex-wrap items-end gap-2">
        <label className="block w-full sm:w-auto sm:min-w-[14rem] sm:flex-1">
          <span className="sr-only">Email</span>
          <input
            ref={inputRef}
            value={email}
            onChange={(e) => setEmail(e.target.value)}
            type="email"
            inputMode="email"
            autoComplete="off"
            required
            placeholder="name@company.dev"
            className={inputClass}
          />
        </label>
        <select
          aria-label="Role"
          value={options.find((r) => r.toLowerCase() === role.toLowerCase()) ?? role}
          onChange={(e) => setRole(e.target.value)}
          className="h-10 rounded-lg border border-border bg-raised px-2 text-xs text-fg outline-none focus:border-amber"
        >
          {options.map((r) => (
            <option key={r} value={r}>
              {`${roleLabel(r)}${ROLE_HINT[r.toLowerCase()] ? ` — ${ROLE_HINT[r.toLowerCase()].toLowerCase()}` : ''}`}
            </option>
          ))}
        </select>
        <Button type="submit" size="md" disabled={add.isPending || !email.trim()}>
          <UserPlus className="h-3.5 w-3.5" />
          {add.isPending ? 'Adding…' : 'Add'}
        </Button>
      </form>
      {add.isError ? (
        <p role="alert" className="text-xs text-danger">
          {teamErrorText(add.error)}
        </p>
      ) : null}
      {result?.kind === 'invited' ? (
        <InviteResult
          email={result.email}
          token={result.token}
          emailSent={result.emailSent}
          place={projectName}
          onDismiss={() => setResult(null)}
        />
      ) : null}
    </GlassPanel>
  )
}

function PendingInvites() {
  const invites = useProjectInvites()
  const revoke = useRevokeProjectInvite()
  const { push } = useToast()
  const pending = (invites.data ?? []).filter((inv) => isPendingInvite(inv))
  if (invites.isLoading || (!invites.isError && pending.length === 0)) return null
  return (
    <GlassPanel className="space-y-3 p-5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-sm font-medium text-fg">Waiting to join</h2>
        <StatusPill tone="amber">{`${pending.length} pending`}</StatusPill>
      </div>
      {invites.isError ? (
        <p className="text-xs text-danger">Couldn’t load invites. {teamErrorText(invites.error)}</p>
      ) : (
        <ul className="divide-y divide-border">
          {pending.map((inv) => (
            <li key={inv.id} className="flex flex-wrap items-center gap-3 py-2.5">
              <div className="min-w-0 flex-1">
                <p className="truncate text-sm text-fg">{inv.email}</p>
                <p className="text-[11px] text-muted">
                  {roleLabel(inv.role)}
                  {inv.created_at ? ` · invited ${formatRelative(inv.created_at)}` : ''}
                  {inv.expires_at
                    ? ` · expires ${new Date(inv.expires_at).toLocaleDateString(undefined, { month: 'short', day: 'numeric' })}`
                    : ''}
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
                    onError: (err) => push({ title: 'Couldn’t cancel', detail: teamErrorText(err), tone: 'danger' }),
                  })
                }
              >
                Cancel invite
              </Button>
            </li>
          ))}
        </ul>
      )}
    </GlassPanel>
  )
}
