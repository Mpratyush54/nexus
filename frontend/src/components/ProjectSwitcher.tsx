import { Building2, ChevronDown, FolderGit2, LayoutList, Plus } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { NewProjectDialog } from '@/components/projects/ProjectDialogs'
import { useOrgs } from '@/hooks/useOrgs'
import { useCurrentProject, useProjects } from '@/hooks/useProjects'
import { useAuth } from '@/providers/AuthProvider'
import { projectLabel, projectSubtitle } from '@/lib/project-label'
import { groupProjects } from '@/lib/teams'

/** Global project switcher — every page works on one active project. */
export function ProjectSwitcher({ compact = false }: { compact?: boolean }) {
  const { projectId, setProjectId } = useAuth()
  const projects = useProjects()
  const orgs = useOrgs()
  const { current } = useCurrentProject()
  const navigate = useNavigate()
  const [open, setOpen] = useState(false)
  const [creating, setCreating] = useState(false)

  const groups = useMemo(() => groupProjects(projects.data ?? [], orgs.data ?? []), [projects.data, orgs.data])
  // One group needs no headings; Personal + organizations do.
  const headed = groups.some((g) => g.orgId)
  const activeLabel = current
    ? projectLabel(current)
    : projectId
      ? `${projectId.slice(0, 8)}…`
      : 'Select project'

  const footerItem =
    'flex w-full items-center gap-2 px-3 py-2 text-left text-xs text-fg-dim transition hover:bg-raised hover:text-fg'

  return (
    <div className={compact ? 'relative' : 'relative mb-3'}>
      <button
        type="button"
        className={[
          'flex w-full items-center gap-2 rounded-lg border border-border bg-raised/60 px-2.5 text-left transition hover:border-border-strong',
          compact ? 'h-9 text-xs' : 'h-10 text-sm',
        ].join(' ')}
        onClick={() => setOpen((v) => !v)}
        aria-expanded={open}
        aria-haspopup="listbox"
      >
        {current?.org_id ? (
          <Building2 size={14} className="shrink-0 text-amber" aria-hidden />
        ) : (
          <FolderGit2 size={14} className="shrink-0 text-amber" aria-hidden />
        )}
        <span className="min-w-0 flex-1 truncate text-fg">{activeLabel}</span>
        <ChevronDown size={14} className="shrink-0 text-muted" />
      </button>

      {open ? (
        <>
          <button
            type="button"
            className="fixed inset-0 z-40 cursor-default"
            aria-label="Close project menu"
            onClick={() => setOpen(false)}
          />
          <div className="absolute left-0 right-0 z-50 mt-1 overflow-hidden rounded-lg border border-border bg-base shadow-lg">
            <div role="listbox" aria-label="Projects" className="max-h-72 overflow-auto py-1">
              {groups.map((g) => (
                <div key={g.key} role="group" aria-label={g.label}>
                  {headed ? (
                    <p className="flex items-center gap-1.5 px-3 pb-1 pt-2 text-[10px] font-medium uppercase tracking-wide text-muted" aria-hidden>
                      {g.orgId ? <Building2 size={10} /> : null}
                      <span className="truncate">{g.label}</span>
                    </p>
                  ) : null}
                  {g.projects.map((p) => {
                    const active = p.id === projectId
                    return (
                      <button
                        key={p.id}
                        type="button"
                        role="option"
                        aria-selected={active}
                        className={[
                          'flex w-full flex-col px-3 py-2 text-left text-sm transition hover:bg-raised',
                          active ? 'bg-raised/80' : '',
                        ].join(' ')}
                        onClick={() => {
                          setProjectId(p.id)
                          setOpen(false)
                          navigate('/app/dashboard')
                        }}
                      >
                        <span className="truncate text-fg">{projectLabel(p)}</span>
                        <span className="truncate font-mono text-[10px] text-muted">{projectSubtitle(p)}</span>
                      </button>
                    )
                  })}
                </div>
              ))}
              {!groups.length ? (
                <p className="px-3 py-3 text-xs text-muted">No projects yet. Create one, or open a folder in the Desktop app.</p>
              ) : null}
            </div>
            <div className="border-t border-border py-1">
              <button
                type="button"
                className={footerItem}
                onClick={() => {
                  setOpen(false)
                  setCreating(true)
                }}
              >
                <Plus size={13} aria-hidden />
                New project
              </button>
              <button
                type="button"
                className={footerItem}
                onClick={() => {
                  setOpen(false)
                  navigate('/app/projects')
                }}
              >
                <LayoutList size={13} aria-hidden />
                All projects
              </button>
            </div>
          </div>
        </>
      ) : null}
      {creating ? (
        <NewProjectDialog
          onClose={() => setCreating(false)}
          onCreated={(p) => {
            setProjectId(p.id)
            navigate('/app/team')
          }}
        />
      ) : null}
    </div>
  )
}
