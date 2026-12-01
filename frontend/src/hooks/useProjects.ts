import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { projectsApi, type CreateProjectInput } from '@/api/projects'
import { queryKeys } from '@/lib/query-keys'
import { useAuth } from '@/providers/AuthProvider'

/** All projects the signed-in user can open. */
export function useProjects() {
  const { isAuthenticated } = useAuth()
  return useQuery({
    queryKey: queryKeys.project.list,
    enabled: isAuthenticated,
    queryFn: async () => (await projectsApi.list()).items,
    staleTime: 15_000,
  })
}

/** Active project row (from the list, matched by projectId). */
export function useCurrentProject() {
  const { projectId } = useAuth()
  const projects = useProjects()
  const current = (projects.data ?? []).find((p) => p.id === projectId) ?? null
  return { ...projects, current }
}

/** After any change to a project: refresh project lists and organization pages. */
function useRefreshProjects() {
  const qc = useQueryClient()
  return () => {
    void qc.invalidateQueries({ queryKey: queryKeys.project.list })
    void qc.invalidateQueries({ queryKey: queryKeys.orgs.all })
  }
}

export function useCreateProject() {
  const refresh = useRefreshProjects()
  return useMutation({
    mutationFn: (input: CreateProjectInput) => projectsApi.create(input),
    onSuccess: refresh,
  })
}

export function useRenameProject() {
  const refresh = useRefreshProjects()
  return useMutation({
    mutationFn: ({ projectId, name }: { projectId: string; name: string }) => projectsApi.rename(projectId, name),
    onSuccess: refresh,
  })
}

/** Move into an organization (orgId) or make personal (null). */
export function useMoveProject() {
  const refresh = useRefreshProjects()
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ projectId, orgId }: { projectId: string; orgId: string | null }) => projectsApi.setOrg(projectId, orgId),
    onSuccess: (p) => {
      refresh()
      void qc.invalidateQueries({ queryKey: queryKeys.team.members(p.id) })
    },
  })
}

export function useDeleteProject() {
  const refresh = useRefreshProjects()
  return useMutation({
    mutationFn: (projectId: string) => projectsApi.remove(projectId),
    // If it was the active project, the shell picks another once the list refreshes.
    onSuccess: refresh,
  })
}
