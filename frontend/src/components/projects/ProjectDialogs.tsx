import { Building2, Check, User } from 'lucide-react'
import { useId, useState, type FormEvent, type ReactNode } from 'react'
import { AccessibleModal } from '@/components/ui/AccessibleModal'
import { Button } from '@/components/ui/Button'
import { useToast } from '@/components/ui/Toast'
import { useOrgs } from '@/hooks/useOrgs'
import { useCreateProject, useDeleteProject, useMoveProject, useRenameProject } from '@/hooks/useProjects'
import { projectLabel } from '@/lib/project-label'
import { teamErrorText } from '@/lib/teams'
import type { Project } from '@/types/api'

export const inputClass =
  'h-10 w-full rounded-lg border border-border bg-raised px-3 text-sm text-fg outline-none transition-colors focus:border-amber'

/** A small modal with a title, a line of context, a body and actions. */
export function Dialog({
  title,
  description,
  onClose,
  children,
}: {
  title: string
  description?: ReactNode
  onClose: () => void
  children: ReactNode
}) {
  const id = useId()
  return (
    <AccessibleModal labelledBy={id} onClose={onClose} className="nx-dialog">
      <h2 id={id} className="text-base font-semibold text-fg">
        {title}
      </h2>
      {description ? <div className="mt-1.5 text-sm leading-relaxed text-fg-dim">{description}</div> : null}
      <div className="mt-4">{children}</div>
    </AccessibleModal>
  )
}

function Actions({ children }: { children: ReactNode }) {
  return <div className="mt-5 flex flex-wrap justify-end gap-2">{children}</div>
}

function ErrorLine({ error }: { error: unknown }) {
  if (!error) return null
  return (
    <p role="alert" className="mt-3 text-xs text-danger">
      {teamErrorText(error)}
    </p>
  )
}

/** Where a project lives: Personal, or one of your organizations. */
function PlacePicker({
  value,
  onChange,
  orgs,
  current,
}: {
  value: string
  onChange: (v: string) => void
  orgs: { id: string; name: string }[]
  current?: string
}) {
  const options = [{ id: '', name: 'Personal', hint: 'Only you, and people you add' }, ...orgs.map((o) => ({ id: o.id, name: o.name, hint: 'Everyone in this organization' }))]
  return (
    <div role="radiogroup" aria-label="Where it lives" className="space-y-1.5">
      {options.map((o) => {
        const selected = value === o.id
        const Icon = o.id ? Building2 : User
        return (
          <button
            key={o.id || 'personal'}
            type="button"
            role="radio"
            aria-checked={selected}
            onClick={() => onChange(o.id)}
            className={[
              'flex w-full items-center gap-3 rounded-lg border px-3 py-2.5 text-left transition-colors',
              selected ? 'border-amber/60 bg-amber-soft' : 'border-border hover:border-border-strong hover:bg-raised',
            ].join(' ')}
          >
            <Icon className={['h-4 w-4 shrink-0', selected ? 'text-amber' : 'text-fg-dim'].join(' ')} aria-hidden />
            <span className="min-w-0 flex-1">
              <span className="block truncate text-sm text-fg">
                {o.name}
                {current === o.id ? <span className="ml-2 text-xs text-muted">(now)</span> : null}
              </span>
              <span className="block truncate text-xs text-muted">{o.hint}</span>
            </span>
            {selected ? <Check className="h-4 w-4 shrink-0 text-amber" aria-hidden /> : null}
          </button>
        )
      })}
    </div>
  )
}

export function NewProjectDialog({
  onClose,
  onCreated,
  defaultOrgId = '',
}: {
  onClose: () => void
  onCreated?: (p: Project) => void
  defaultOrgId?: string
}) {
  const orgs = useOrgs()
  const create = useCreateProject()
  const { push } = useToast()
  const [name, setName] = useState('')
  const [place, setPlace] = useState(defaultOrgId)
  const submit = (e: FormEvent) => {
    e.preventDefault()
    const n = name.trim()
    if (!n) return
    create.mutate(
      { display_name: n, org_id: place || undefined },
      {
        onSuccess: (p) => {
          push({ title: 'Project created', detail: projectLabel(p), tone: 'teal' })
          onCreated?.(p)
          onClose()
        },
      },
    )
  }
  const orgList = orgs.data ?? []
  return (
    <Dialog
      title="New project"
      description="A project holds chats and memory for one piece of work. You can link folders to it from Desktop."
      onClose={onClose}
    >
      <form onSubmit={submit} className="space-y-4">
        <label className="block">
          <span className="mb-1 block text-xs text-fg-dim">Name</span>
          <input
            autoFocus
            value={name}
            onChange={(e) => setName(e.target.value)}
            maxLength={200}
            required
            placeholder="Checkout service"
            className={inputClass}
          />
        </label>
        {orgList.length ? (
          <div>
            <span className="mb-1.5 block text-xs text-fg-dim">Who can open it</span>
            <PlacePicker value={place} onChange={setPlace} orgs={orgList} />
          </div>
        ) : (
          <p className="text-xs text-muted">It starts as a personal project. You can share it or move it into an organization later.</p>
        )}
        <ErrorLine error={create.error} />
        <Actions>
          <Button type="button" variant="ghost" size="sm" onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" size="sm" disabled={create.isPending || !name.trim()}>
            {create.isPending ? 'Creating…' : 'Create project'}
          </Button>
        </Actions>
      </form>
    </Dialog>
  )
}

export function RenameProjectDialog({ project, onClose }: { project: Project; onClose: () => void }) {
  const rename = useRenameProject()
  const { push } = useToast()
  const [name, setName] = useState(projectLabel(project))
  return (
    <Dialog title="Rename project" description="The new name shows for everyone who can open it. Linked folders keep working." onClose={onClose}>
      <form
        onSubmit={(e) => {
          e.preventDefault()
          const n = name.trim()
          if (!n) return
          rename.mutate(
            { projectId: project.id, name: n },
            {
              onSuccess: (p) => {
                push({ title: 'Project renamed', detail: projectLabel(p), tone: 'teal' })
                onClose()
              },
            },
          )
        }}
      >
        <label className="block">
          <span className="mb-1 block text-xs text-fg-dim">Name</span>
          <input autoFocus value={name} onChange={(e) => setName(e.target.value)} maxLength={200} required className={inputClass} />
        </label>
        <ErrorLine error={rename.error} />
        <Actions>
          <Button type="button" variant="ghost" size="sm" onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" size="sm" disabled={rename.isPending || !name.trim()}>
            {rename.isPending ? 'Saving…' : 'Save'}
          </Button>
        </Actions>
      </form>
    </Dialog>
  )
}

export function MoveProjectDialog({ project, onClose }: { project: Project; onClose: () => void }) {
  const orgs = useOrgs()
  const move = useMoveProject()
  const { push } = useToast()
  const current = project.org_id ?? ''
  const [place, setPlace] = useState(current)
  const mine = orgs.data ?? []
  const currentName = project.org_name || mine.find((o) => o.id === current)?.name || 'its organization'
  // A project can sit in an organization you're not in (you were added to the project directly).
  const orgList = current && !mine.some((o) => o.id === current) ? [{ id: current, name: currentName }, ...mine] : mine
  const target = orgList.find((o) => o.id === place)
  const changed = place !== current
  return (
    <Dialog
      title={`Move ${projectLabel(project)}`}
      description="Choose who can open this project. Its chats, memory and linked folders stay as they are."
      onClose={onClose}
    >
      {orgs.isLoading ? (
        <p className="text-sm text-muted" role="status">
          Loading your organizations…
        </p>
      ) : orgList.length === 0 && !current ? (
        <p className="text-sm text-fg-dim">
          You’re not in an organization yet. Create one on the Organization page, then move this project into it.
        </p>
      ) : (
        <PlacePicker value={place} onChange={setPlace} orgs={orgList} current={current} />
      )}
      {changed ? (
        <p className="mt-3 rounded-lg border border-border bg-raised/50 px-3 py-2 text-xs leading-relaxed text-fg-dim">
          {target
            ? `Everyone in ${target.name} will be able to open and edit it. Its owners and admins can manage it.`
            : `People in ${currentName} lose access unless they were added to the project directly.`}
        </p>
      ) : null}
      <ErrorLine error={move.error} />
      <Actions>
        <Button type="button" variant="ghost" size="sm" onClick={onClose}>
          Cancel
        </Button>
        <Button
          type="button"
          size="sm"
          disabled={!changed || move.isPending}
          onClick={() =>
            move.mutate(
              { projectId: project.id, orgId: place || null },
              {
                onSuccess: () => {
                  push({
                    title: target ? `Moved to ${target.name}` : 'Now a personal project',
                    detail: projectLabel(project),
                    tone: 'teal',
                  })
                  onClose()
                },
              },
            )
          }
        >
          {move.isPending ? 'Moving…' : target ? 'Move project' : 'Make personal'}
        </Button>
      </Actions>
    </Dialog>
  )
}

export function DeleteProjectDialog({
  project,
  onClose,
  onDeleted,
}: {
  project: Project
  onClose: () => void
  onDeleted?: () => void
}) {
  const del = useDeleteProject()
  const { push } = useToast()
  const label = projectLabel(project)
  const [typed, setTyped] = useState('')
  const matches = typed.trim().toLowerCase() === label.trim().toLowerCase()
  return (
    <Dialog
      title={`Delete ${label}?`}
      description="This can’t be undone. For everyone who can open it, Nexus deletes:"
      onClose={onClose}
    >
      <ul className="list-disc space-y-1 pl-5 text-sm text-fg-dim">
        <li>its chats, with their messages and files</li>
        <li>its memory and history</li>
        <li>its members, invites and roles</li>
        <li>the links to its folders</li>
      </ul>
      <p className="mt-3 text-xs text-muted">Your files on disk aren’t touched. A folder that was linked starts a new personal project the next time an agent works in it.</p>
      <label className="mt-4 block">
        <span className="mb-1 block text-xs text-fg-dim">
          Type <span className="font-medium text-fg">{label}</span> to confirm
        </span>
        <input value={typed} onChange={(e) => setTyped(e.target.value)} autoComplete="off" spellCheck={false} className={inputClass} />
      </label>
      <ErrorLine error={del.error} />
      <Actions>
        <Button type="button" variant="ghost" size="sm" onClick={onClose}>
          Cancel
        </Button>
        <Button
          type="button"
          variant="danger"
          size="sm"
          disabled={!matches || del.isPending}
          onClick={() =>
            del.mutate(project.id, {
              onSuccess: () => {
                push({ title: 'Project deleted', detail: label })
                onDeleted?.()
                onClose()
              },
            })
          }
        >
          {del.isPending ? 'Deleting…' : 'Delete project'}
        </Button>
      </Actions>
    </Dialog>
  )
}

/** Yes/no for a consequential action; `error` shows under the text. */
export function ConfirmDialog({
  title,
  description,
  confirmLabel,
  busyLabel,
  busy,
  danger,
  error,
  onConfirm,
  onClose,
}: {
  title: string
  description: ReactNode
  confirmLabel: string
  busyLabel?: string
  busy?: boolean
  danger?: boolean
  error?: unknown
  onConfirm: () => void
  onClose: () => void
}) {
  return (
    <Dialog title={title} description={description} onClose={onClose}>
      <ErrorLine error={error} />
      <Actions>
        <Button type="button" variant="ghost" size="sm" onClick={onClose}>
          Cancel
        </Button>
        <Button type="button" variant={danger ? 'danger' : 'primary'} size="sm" disabled={busy} onClick={onConfirm}>
          {busy ? (busyLabel ?? 'Working…') : confirmLabel}
        </Button>
      </Actions>
    </Dialog>
  )
}

/** Which project dialog is open, if any. */
export type ProjectDialogState =
  | { kind: 'none' }
  | { kind: 'new'; orgId?: string }
  | { kind: 'rename' | 'move' | 'delete'; project: Project }

export function ProjectDialogs({
  state,
  onClose,
  onCreated,
  onDeleted,
}: {
  state: ProjectDialogState
  onClose: () => void
  onCreated?: (p: Project) => void
  onDeleted?: (p: Project) => void
}) {
  switch (state.kind) {
    case 'new':
      return <NewProjectDialog onClose={onClose} onCreated={onCreated} defaultOrgId={state.orgId} />
    case 'rename':
      return <RenameProjectDialog project={state.project} onClose={onClose} />
    case 'move':
      return <MoveProjectDialog project={state.project} onClose={onClose} />
    case 'delete':
      return <DeleteProjectDialog project={state.project} onClose={onClose} onDeleted={() => onDeleted?.(state.project)} />
    default:
      return null
  }
}
