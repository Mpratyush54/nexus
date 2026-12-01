import { motion } from 'framer-motion'
import { Building2, FolderPlus, RefreshCw, User } from 'lucide-react'
import { useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { PageHeader } from '@/components/PageHeader'
import { TeamTabs } from '@/components/TeamTabs'
import { ProjectDialogs, type ProjectDialogState } from '@/components/projects/ProjectDialogs'
import { ProjectMenu, ProjectMeta } from '@/components/projects/ProjectMeta'
import { Button } from '@/components/ui/Button'
import { GlassPanel } from '@/components/ui/GlassPanel'
import { StatusPill } from '@/components/ui/StatusPill'
import { useOrgs } from '@/hooks/useOrgs'
import { useProjects } from '@/hooks/useProjects'
import { projectLabel } from '@/lib/project-label'
import { groupProjects, projectAbilities, teamErrorText } from '@/lib/teams'
import { useAuth } from '@/providers/AuthProvider'

/** Every project you can open, grouped Personal / per organization, with create, share, move and delete. */
export function ProjectsPage() {
  const projects = useProjects()
  const orgs = useOrgs()
  const { projectId, setProjectId } = useAuth()
  const navigate = useNavigate()
  const [dialog, setDialog] = useState<ProjectDialogState>({ kind: 'none' })
  const groups = groupProjects(projects.data ?? [], orgs.data ?? [])

  const open = (id: string, to: string) => {
    setProjectId(id)
    navigate(to)
  }

  return (
    <div className="space-y-8">
      <TeamTabs />
      <PageHeader
        title="Projects"
        description="Everything you can open. Personal projects are yours and the people you add; projects in an organization are open to everyone in it."
        actions={
          <Button type="button" size="sm" onClick={() => setDialog({ kind: 'new' })}>
            <FolderPlus className="h-3.5 w-3.5" />
            New project
          </Button>
        }
      />

      {projects.isLoading ? (
        <GlassPanel className="p-6">
          <p className="text-sm text-muted" role="status">
            Loading your projects…
          </p>
        </GlassPanel>
      ) : projects.isError ? (
        <GlassPanel className="flex flex-wrap items-center justify-between gap-3 p-5">
          <p className="text-sm text-danger">Couldn’t load projects. {teamErrorText(projects.error)}</p>
          <Button type="button" size="sm" variant="secondary" onClick={() => void projects.refetch()}>
            <RefreshCw className="h-3.5 w-3.5" />
            Try again
          </Button>
        </GlassPanel>
      ) : groups.length === 0 ? (
        <GlassPanel className="space-y-3 p-6">
          <FolderPlus className="h-5 w-5 text-amber" aria-hidden />
          <h2 className="text-base font-medium text-fg">No projects yet</h2>
          <p className="max-w-lg text-sm text-fg-dim">
            Create one here, or let it appear by itself: when Desktop or an agent works in a folder, Nexus makes a project for it.
          </p>
          <div>
            <Button type="button" size="sm" onClick={() => setDialog({ kind: 'new' })}>
              New project
            </Button>
          </div>
        </GlassPanel>
      ) : (
        groups.map((g, gi) => (
          <motion.section
            key={g.key}
            initial={{ opacity: 0, y: 8 }}
            animate={{ opacity: 1, y: 0 }}
            transition={{ delay: gi * 0.05, duration: 0.25 }}
            aria-labelledby={`group-${g.key}`}
            className="space-y-3"
          >
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h2 id={`group-${g.key}`} className="flex items-center gap-2 text-sm font-medium text-fg">
                {g.orgId ? <Building2 className="h-4 w-4 text-amber" aria-hidden /> : <User className="h-4 w-4 text-fg-dim" aria-hidden />}
                {g.label}
                <StatusPill>{`${g.projects.length}`}</StatusPill>
              </h2>
              <div className="flex items-center gap-2">
                {g.orgId ? (
                  <Link to={`/app/org/${g.orgId}`} className="text-xs text-fg-dim underline-offset-4 hover:text-fg hover:underline">
                    Organization page
                  </Link>
                ) : null}
                <Button type="button" size="sm" variant="ghost" onClick={() => setDialog({ kind: 'new', orgId: g.orgId ?? '' })}>
                  <FolderPlus className="h-3.5 w-3.5" />
                  Add here
                </Button>
              </div>
            </div>
            <GlassPanel className="divide-y divide-border p-0">
              {g.projects.map((p) => {
                const active = p.id === projectId
                return (
                  <div key={p.id} className="flex flex-wrap items-center gap-3 px-4 py-3.5 sm:flex-nowrap">
                    <div className="min-w-0 flex-1 basis-full sm:basis-auto">
                      <p className="flex min-w-0 items-center gap-2 text-sm text-fg">
                        <span className="truncate font-medium">{projectLabel(p)}</span>
                        {active ? <StatusPill tone="teal">current</StatusPill> : null}
                      </p>
                      <div className="mt-1">
                        <ProjectMeta project={p} showOrg={false} />
                      </div>
                    </div>
                    <div className="flex shrink-0 items-center gap-1.5">
                      <Button type="button" size="sm" variant="secondary" onClick={() => open(p.id, '/app/dashboard')}>
                        Open
                      </Button>
                      <Button type="button" size="sm" variant="ghost" onClick={() => open(p.id, '/app/team')}>
                        {projectAbilities(p).share ? 'Share' : 'People'}
                      </Button>
                      <ProjectMenu
                        project={p}
                        onRename={() => setDialog({ kind: 'rename', project: p })}
                        onMove={() => setDialog({ kind: 'move', project: p })}
                        onDelete={() => setDialog({ kind: 'delete', project: p })}
                      />
                    </div>
                  </div>
                )
              })}
            </GlassPanel>
          </motion.section>
        ))
      )}

      <ProjectDialogs
        state={dialog}
        onClose={() => setDialog({ kind: 'none' })}
        onCreated={(p) => setProjectId(p.id)}
      />
    </div>
  )
}
