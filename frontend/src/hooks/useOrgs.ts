import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { invitesApi } from '@/api/invites'
import { orgsApi } from '@/api/orgs'
import { queryKeys } from '@/lib/query-keys'
import { useAuth } from '@/providers/AuthProvider'

export function useOrgs() {
  const { isAuthenticated } = useAuth()
  return useQuery({
    queryKey: queryKeys.orgs.list,
    enabled: isAuthenticated,
    queryFn: async () => (await orgsApi.list()).items,
  })
}

export function useOrg(id: string | null) {
  const { isAuthenticated } = useAuth()
  return useQuery({
    queryKey: queryKeys.orgs.detail(id ?? ''),
    enabled: isAuthenticated && Boolean(id),
    queryFn: () => orgsApi.get(id!),
  })
}

export function useCreateOrg() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (input: { name: string; slug?: string }) => orgsApi.create(input),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: queryKeys.orgs.all })
    },
  })
}

/** Add by email: an existing account joins now, anyone else gets an invite. */
export function useAddOrgMember(orgId: string | null) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (input: { email: string; role?: string }) => orgsApi.addMember(orgId!, input),
    onSuccess: () => {
      if (!orgId) return
      void qc.invalidateQueries({ queryKey: queryKeys.orgs.detail(orgId) })
      void qc.invalidateQueries({ queryKey: queryKeys.orgs.invites(orgId) })
      void qc.invalidateQueries({ queryKey: queryKeys.project.list })
    },
  })
}

function useRefreshOrgsAndProjects() {
  const qc = useQueryClient()
  return () => {
    void qc.invalidateQueries({ queryKey: queryKeys.orgs.all })
    void qc.invalidateQueries({ queryKey: queryKeys.project.list })
  }
}

export function useRenameOrg(orgId: string | null) {
  const refresh = useRefreshOrgsAndProjects()
  return useMutation({ mutationFn: (name: string) => orgsApi.rename(orgId!, name), onSuccess: refresh })
}

export function useDeleteOrg(orgId: string | null) {
  const refresh = useRefreshOrgsAndProjects()
  return useMutation({ mutationFn: () => orgsApi.remove(orgId!), onSuccess: refresh })
}

export function useLeaveOrg(orgId: string | null) {
  const refresh = useRefreshOrgsAndProjects()
  return useMutation({ mutationFn: () => orgsApi.leave(orgId!), onSuccess: refresh })
}

/** Move one of your projects into this organization. */
export function useAttachOrgProject(orgId: string | null) {
  const refresh = useRefreshOrgsAndProjects()
  return useMutation({ mutationFn: (projectId: string) => orgsApi.attachProject(orgId!, projectId), onSuccess: refresh })
}

/** Accept an organization or project invite code. */
export function useAcceptInvite() {
  const refresh = useRefreshOrgsAndProjects()
  return useMutation({ mutationFn: (token: string) => invitesApi.accept(token), onSuccess: refresh })
}

export function useSetOrgMemberRole(orgId: string | null) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ userId, role }: { userId: string; role: string }) =>
      orgsApi.setMemberRole(orgId!, userId, role),
    onSuccess: () => {
      if (orgId) void qc.invalidateQueries({ queryKey: queryKeys.orgs.detail(orgId) })
    },
  })
}

export function useRemoveOrgMember(orgId: string | null) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (userId: string) => orgsApi.removeMember(orgId!, userId),
    onSuccess: () => {
      if (orgId) void qc.invalidateQueries({ queryKey: queryKeys.orgs.detail(orgId) })
    },
  })
}

export function useCreateOrgProject(orgId: string | null) {
  const refresh = useRefreshOrgsAndProjects()
  return useMutation({
    mutationFn: (input: { display_name: string }) => orgsApi.createProject(orgId!, input),
    onSuccess: refresh,
  })
}
