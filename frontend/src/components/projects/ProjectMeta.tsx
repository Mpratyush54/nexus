import { Building2, Folder, MoreHorizontal, Users } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { folderName, peopleCount, projectAbilities, roleLabel } from '@/lib/teams'
import type { Project } from '@/types/api'

/** Organization badge, your role, how many people, and your linked folders. */
export function ProjectMeta({ project, showOrg = true }: { project: Project; showOrg?: boolean }) {
  const folders = project.workspaces ?? []
  const people = peopleCount(project.member_count)
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-fg-dim">
      {showOrg ? (
        project.org_id ? (
          <span className="inline-flex items-center gap-1 rounded-md border border-border bg-raised/60 px-1.5 py-0.5 text-fg">
            <Building2 className="h-3 w-3 text-amber" aria-hidden />
            {project.org_name || 'Organization'}
          </span>
        ) : (
          <span className="inline-flex items-center rounded-md border border-border px-1.5 py-0.5">Personal</span>
        )
      ) : null}
      {project.my_role ? <span>You: {roleLabel(project.my_role)}</span> : null}
      {people ? (
        <span className="inline-flex items-center gap-1">
          <Users className="h-3 w-3" aria-hidden />
          {people}
        </span>
      ) : null}
      {folders.length ? (
        <span
          className="inline-flex min-w-0 items-center gap-1"
          title={folders.map((w) => `${w.path}${w.machine_id ? ` (${w.machine_id})` : ''}`).join('\n')}
        >
          <Folder className="h-3 w-3 shrink-0" aria-hidden />
          <span className="truncate font-mono text-[11px]">
            {folderName(folders[0].path)}
            {folders.length > 1 ? ` +${folders.length - 1}` : ''}
          </span>
        </span>
      ) : project.workspaces ? (
        <span className="text-muted">No folder linked yet</span>
      ) : null}
    </div>
  )
}

/** "…" menu with Rename / Move / Delete, shown only for what your role allows. */
export function ProjectMenu({
  project,
  onRename,
  onMove,
  onDelete,
}: {
  project: Project
  onRename: () => void
  onMove: () => void
  onDelete: () => void
}) {
  const can = projectAbilities(project)
  const [open, setOpen] = useState(false)
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (!open) return
    const close = (e: MouseEvent | KeyboardEvent) => {
      if (e instanceof KeyboardEvent ? e.key === 'Escape' : !ref.current?.contains(e.target as Node)) setOpen(false)
    }
    document.addEventListener('mousedown', close)
    document.addEventListener('keydown', close)
    return () => {
      document.removeEventListener('mousedown', close)
      document.removeEventListener('keydown', close)
    }
  }, [open])
  if (!can.rename && !can.move && !can.remove) return null
  const item = 'block w-full px-3 py-2 text-left text-sm transition-colors hover:bg-raised'
  const pick = (fn: () => void) => () => {
    setOpen(false)
    fn()
  }
  return (
    <div ref={ref} className="relative">
      <button
        type="button"
        aria-label="More actions for this project"
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
        className="inline-flex h-8 w-8 items-center justify-center rounded-lg text-fg-dim transition-colors hover:bg-raised hover:text-fg"
      >
        <MoreHorizontal className="h-4 w-4" />
      </button>
      {open ? (
        <div role="menu" className="absolute right-0 z-30 mt-1 w-48 overflow-hidden rounded-lg border border-border bg-surface py-1 shadow-lg">
          {can.rename ? (
            <button type="button" role="menuitem" className={`${item} text-fg`} onClick={pick(onRename)}>
              Rename
            </button>
          ) : null}
          {can.move ? (
            <button type="button" role="menuitem" className={`${item} text-fg`} onClick={pick(onMove)}>
              {project.org_id ? 'Move or make personal' : 'Move to an organization'}
            </button>
          ) : null}
          {can.remove ? (
            <button type="button" role="menuitem" className={`${item} text-danger`} onClick={pick(onDelete)}>
              Delete project…
            </button>
          ) : null}
        </div>
      ) : null}
    </div>
  )
}
