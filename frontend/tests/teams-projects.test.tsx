import assert from 'node:assert/strict'
import test from 'node:test'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createElement, type ReactNode } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { invitesApi } from '../src/api/invites'
import { orgsApi } from '../src/api/orgs'
import { projectsApi } from '../src/api/projects'
import { teamApi } from '../src/api/team'
import { InviteResult } from '../src/components/projects/InviteResult'
import { ProjectMenu, ProjectMeta } from '../src/components/projects/ProjectMeta'
import { ToastProvider } from '../src/components/ui/Toast'
import { queryKeys } from '../src/lib/query-keys'
import {
  addOutcome,
  extractInviteCode,
  groupProjects,
  inviteLink,
  isPendingInvite,
  peopleCount,
  projectAbilities,
  teamErrorText,
} from '../src/lib/teams'
import { ProjectsPage } from '../src/pages/ProjectsPage'
import { TeamPage } from '../src/pages/TeamPage'
import { AuthProvider } from '../src/providers/AuthProvider'
import { ApiError, type Project } from '../src/types/api'

// --- browser stand-ins ----------------------------------------------------

const store = new Map<string, string>([
  ['nexus.auth.token', 'test-token'],
  ['nexus.auth.user', JSON.stringify({ userId: 'u-me', username: 'me' })],
  ['nexus.project.id', 'p-personal'],
])
;(globalThis as { localStorage?: unknown }).localStorage = {
  getItem: (k: string) => store.get(k) ?? null,
  setItem: (k: string, v: string) => void store.set(k, v),
  removeItem: (k: string) => void store.delete(k),
}

type Call = { url: string; method: string; body: unknown; auth: string | null }

/** Replaces fetch; every request answers `status` with `reply`. */
function fakeFetch(status = 200, reply: unknown = {}): Call[] {
  const calls: Call[] = []
  globalThis.fetch = (async (url: string, init: RequestInit = {}) => {
    const headers = (init.headers ?? {}) as Record<string, string>
    calls.push({
      url,
      method: init.method ?? 'GET',
      body: init.body ? JSON.parse(String(init.body)) : undefined,
      auth: headers.Authorization ?? null,
    })
    return new Response(JSON.stringify(reply), { status, headers: { 'X-Request-ID': 'REQ1' } })
  }) as typeof fetch
  return calls
}

// --- API wrappers -----------------------------------------------------------

test('creating a project sends its name, and the organization only when one is chosen', async () => {
  const calls = fakeFetch(201, { id: 'p1', display_name: 'App' })
  await projectsApi.create({ display_name: '  App  ' })
  await projectsApi.create({ display_name: 'App', org_id: 'o1' })
  assert.deepEqual(calls.map((c) => [c.method, c.url, c.body]), [
    ['POST', '/api/projects', { display_name: 'App' }],
    ['POST', '/api/projects', { display_name: 'App', org_id: 'o1' }],
  ])
  assert.equal(calls[0].auth, 'Bearer test-token')
})

test('rename, delete and move hit the project routes; making personal sends org_id null', async () => {
  const calls = fakeFetch(200, { id: 'p1' })
  await projectsApi.rename('p1', ' New name ')
  await projectsApi.remove('p1')
  await projectsApi.setOrg('p1', 'o1')
  await projectsApi.setOrg('p1', null)
  assert.deepEqual(calls.map((c) => [c.method, c.url, c.body]), [
    ['PATCH', '/api/projects/p1', { display_name: 'New name' }],
    ['DELETE', '/api/projects/p1', undefined],
    ['PUT', '/api/projects/p1/org', { org_id: 'o1' }],
    ['PUT', '/api/projects/p1/org', { org_id: null }],
  ])
})

test('sharing adds people by email with an upper-case role, and lists or cancels invites', async () => {
  const calls = fakeFetch(201, { invited: true, added: false, email_sent: false, invite: { id: 'i1', email: 'b@x.dev', role: 'EDITOR', token: 'tok' } })
  await teamApi.addMember('p1', { email: ' b@x.dev ', role: 'viewer' })
  await teamApi.listInvites('p1')
  await teamApi.revokeInvite('p1', 'i1')
  assert.deepEqual(calls.map((c) => [c.method, c.url, c.body]), [
    ['POST', '/api/projects/p1/members', { email: 'b@x.dev', role: 'VIEWER' }],
    ['GET', '/api/projects/p1/invites', undefined],
    ['DELETE', '/api/projects/p1/invites/i1', undefined],
  ])
})

test('organization wrappers: rename, delete, leave, add by email, attach an existing project', async () => {
  const calls = fakeFetch(200, {})
  await orgsApi.rename('o1', ' Acme Inc ')
  await orgsApi.remove('o1')
  await orgsApi.leave('o1')
  await orgsApi.addMember('o1', { email: 'b@x.dev', role: 'member' })
  await orgsApi.attachProject('o1', 'p1')
  await orgsApi.createProject('o1', { display_name: 'Web' })
  assert.deepEqual(calls.map((c) => [c.method, c.url, c.body]), [
    ['PATCH', '/api/orgs/o1', { name: 'Acme Inc' }],
    ['DELETE', '/api/orgs/o1', undefined],
    ['POST', '/api/orgs/o1/leave', undefined],
    ['POST', '/api/orgs/o1/members', { email: 'b@x.dev', role: 'MEMBER' }],
    ['POST', '/api/orgs/o1/projects', { project_id: 'p1' }],
    ['POST', '/api/orgs/o1/projects', { display_name: 'Web' }],
  ])
})

test('one accept call for project and organization codes', async () => {
  const calls = fakeFetch(200, { kind: 'project', project_id: 'p9', project_name: 'App', user_id: 'u-me', role: 'EDITOR' })
  const res = await invitesApi.accept('  abc123  ')
  assert.deepEqual([calls[0].method, calls[0].url, calls[0].body], ['POST', '/api/invites/accept', { token: 'abc123' }])
  assert.equal(res.kind, 'project')
})

test('the server’s error.reason reaches ApiError, and the email-mismatch message names the invited address', async () => {
  fakeFetch(403, {
    error: { code: 403, reason: 'invite_email_mismatch', message: 'This invite was sent to b***@acme.dev. Sign in with that email to accept it.', request_id: 'R9' },
  })
  const err = await invitesApi.accept('tok').then(
    () => null,
    (e: unknown) => e,
  )
  assert.ok(err instanceof ApiError)
  assert.equal(err.reason, 'invite_email_mismatch')
  assert.equal(err.requestId, 'R9')
  assert.equal(teamErrorText(err), 'This invite was sent to b***@acme.dev. Sign in with that email to accept it.')
})

// --- error wording ----------------------------------------------------------

test('invite and membership failures read as plain sentences', () => {
  const e = (status: number, reason?: string, message = 'raw server text') => new ApiError(status, message, status, 'R', reason)
  assert.match(teamErrorText(e(410, 'invite_expired')), /expired/)
  assert.match(teamErrorText(e(410, 'invite_revoked')), /cancelled/)
  assert.match(teamErrorText(e(409, 'invite_used')), /already been used.*already in/)
  assert.match(teamErrorText(e(404, 'invite_not_found')), /doesn’t match an invite/)
  assert.match(teamErrorText(e(409, 'last_owner')), /only owner/)
  assert.match(teamErrorText(e(403, 'insufficient_role')), /role/)
  assert.match(teamErrorText(e(503, 'account_lookup_unavailable')), /Try again/)
  // invalid_request keeps the server's own sentence (it says which field).
  assert.equal(teamErrorText(e(400, 'invalid_request', 'display_name is required')), 'display_name is required')
  // Older routes without a reason still get a readable status sentence.
  assert.match(teamErrorText(e(403)), /don’t have access/)
  assert.match(teamErrorText(new TypeError('Failed to fetch')), /Can’t reach Nexus/)
  for (const r of ['invite_expired', 'invite_revoked', 'invite_used', 'invite_not_found', 'last_owner']) {
    assert.doesNotMatch(teamErrorText(e(400, r)), /raw server text|_/, r)
  }
})

// --- helpers ----------------------------------------------------------------

const P = (id: string, extra: Partial<Project> = {}): Project => ({ id, folder_name: id, ...extra })

test('projects group as Personal first, then organizations A→Z', () => {
  const groups = groupProjects(
    [P('a', { org_id: 'o2', org_name: 'Zeta' }), P('b'), P('c', { org_id: 'o1' }), P('d', { org_id: 'o2', org_name: 'Zeta' })],
    [{ id: 'o1', name: 'Acme' }],
  )
  assert.deepEqual(
    groups.map((g) => [g.label, g.orgId, g.projects.map((p) => p.id)]),
    [
      ['Personal', null, ['b']],
      ['Acme', 'o1', ['c']],
      ['Zeta', 'o2', ['a', 'd']],
    ],
  )
  assert.deepEqual(groupProjects([]), [])
})

test('add outcome: added vs invited with the code to pass on', () => {
  assert.deepEqual(addOutcome({ added: true, invited: false, role: 'EDITOR' }), { kind: 'added', role: 'EDITOR' })
  assert.deepEqual(addOutcome({ added: false, invited: true, email_sent: false, invite: { email: 'b@x.dev', token: 'tok' } }), {
    kind: 'invited',
    email: 'b@x.dev',
    token: 'tok',
    emailSent: false,
  })
  // An org add for an existing account is the member row itself.
  assert.equal(addOutcome({ role: 'MEMBER' } as never).kind, 'added')
})

test('invite codes are taken from a pasted link or the bare code', () => {
  assert.equal(extractInviteCode(' abc123 '), 'abc123')
  assert.equal(extractInviteCode('https://nexus.example/app/org?invite=abc%2B123'), 'abc+123')
  assert.equal(extractInviteCode('https://nexus.example/app/org?x=1&invite=zz#top'), 'zz')
  assert.equal(inviteLink('a b', 'https://nexus.example'), 'https://nexus.example/app/org?invite=a%20b')
  assert.equal(extractInviteCode(inviteLink('tok-1', 'https://n.dev')), 'tok-1')
})

test('pending invites exclude accepted, cancelled and expired ones', () => {
  const now = Date.parse('2026-12-01T00:00:00Z')
  assert.equal(isPendingInvite({ expires_at: '2026-12-10T00:00:00Z' }, now), true)
  assert.equal(isPendingInvite({ expires_at: '2026-11-10T00:00:00Z' }, now), false)
  assert.equal(isPendingInvite({ accepted_at: '2026-11-30T00:00:00Z' }, now), false)
  assert.equal(isPendingInvite({ revoked_at: '2026-11-30T00:00:00Z' }, now), false)
})

test('only owners and admins get rename, move, share and delete', () => {
  for (const role of ['OWNER', 'admin']) assert.ok(Object.values(projectAbilities({ my_role: role })).every(Boolean), role)
  for (const role of ['EDITOR', 'VIEWER', 'custom-role', undefined]) {
    assert.ok(Object.values(projectAbilities({ my_role: role })).every((v) => !v), String(role))
  }
  assert.equal(peopleCount(1), 'Just you')
  assert.equal(peopleCount(3), '3 people')
  assert.equal(peopleCount(undefined), '')
})

// --- components ---------------------------------------------------------------

test('a project row shows its organization, your role, people and linked folder', () => {
  const html = renderToStaticMarkup(
    createElement(ProjectMeta, {
      project: P('p', {
        org_id: 'o1',
        org_name: 'Acme',
        my_role: 'EDITOR',
        member_count: 4,
        workspaces: [{ machine_id: 'laptop', path: 'C:\\src\\checkout' }],
      }),
    }),
  )
  assert.match(html, /Acme/)
  assert.match(html, /You: Editor/)
  assert.match(html, /4 people/)
  assert.match(html, />checkout</)
  const personal = renderToStaticMarkup(createElement(ProjectMeta, { project: P('p', { my_role: 'OWNER', member_count: 1, workspaces: [] }) }))
  assert.match(personal, /Personal/)
  assert.match(personal, /No folder linked yet/)
})

test('viewers and editors get no project menu', () => {
  const noop = () => {}
  const menu = (role: string) =>
    renderToStaticMarkup(createElement(ProjectMenu, { project: P('p', { my_role: role }), onRename: noop, onMove: noop, onDelete: noop }))
  assert.equal(menu('VIEWER'), '')
  assert.equal(menu('EDITOR'), '')
  assert.match(menu('OWNER'), /More actions/)
})

test('an invite for someone without an account shows the link and the code to copy', () => {
  const html = renderToStaticMarkup(
    createElement(InviteResult, { email: 'b@x.dev', token: 'tok123', emailSent: false, place: 'Checkout', onDismiss: () => {} }),
  )
  assert.match(html, /Invite sent — share this code or link/)
  assert.match(html, /b@x\.dev doesn’t have a Nexus account yet/)
  assert.match(html, /\/app\/org\?invite=tok123/)
  assert.match(html, />tok123</)
  assert.match(html, /Copy invite link/)
  assert.match(html, /Copy invite code/)
})

// --- pages (server-rendered with a seeded cache; no requests are made) ------

function renderWith(element: ReactNode, seed: (qc: QueryClient) => void, path: string) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
  seed(qc)
  return renderToStaticMarkup(
    createElement(
      QueryClientProvider,
      { client: qc },
      createElement(
        AuthProvider,
        null,
        createElement(ToastProvider, null, createElement(MemoryRouter, { initialEntries: [path] }, element)),
      ),
    ),
  )
}

const PROJECTS: Project[] = [
  P('p-personal', { display_name: 'Side project', my_role: 'OWNER', member_count: 1, workspaces: [] }),
  P('p-team', { display_name: 'Checkout', org_id: 'o1', org_name: 'Acme', my_role: 'VIEWER', member_count: 5, workspaces: [] }),
]

test('Projects page groups Personal and each organization, with New project and per-role actions', () => {
  const html = renderWith(
    createElement(ProjectsPage),
    (qc) => {
      qc.setQueryData(queryKeys.project.list, PROJECTS)
      qc.setQueryData(queryKeys.orgs.list, [{ id: 'o1', name: 'Acme', created_at: '' }])
    },
    '/app/projects',
  )
  assert.match(html, /New project/)
  const personalAt = html.indexOf('>Personal<')
  const acmeAt = html.indexOf('>Acme<')
  assert.ok(personalAt > 0 && acmeAt > personalAt, 'Personal comes before the organization')
  assert.ok(html.indexOf('Side project') > personalAt && html.indexOf('Side project') < acmeAt)
  assert.ok(html.indexOf('Checkout') > acmeAt)
  // You own the personal one (Share + menu); you only view the team one (People, no menu).
  assert.match(html, />Share</)
  assert.match(html, />People</)
  assert.equal(html.split('More actions for this project').length - 1, 1)
})

test('Team page: owners add people by email, nobody is asked for a user ID', () => {
  const html = renderWith(
    createElement(TeamPage),
    (qc) => {
      qc.setQueryData(queryKeys.project.list, PROJECTS)
      qc.setQueryData(queryKeys.team.members('p-personal'), [{ user_id: 'u-me', role: 'OWNER' }])
      qc.setQueryData(queryKeys.team.invites('p-personal'), [])
    },
    '/app/team',
  )
  assert.match(html, /Side project/)
  assert.match(html, /Add people/)
  assert.match(html, /type="email"/)
  assert.match(html, /Move to organization/)
  assert.doesNotMatch(html, /user ID/i)
})

test('Team page: a viewer of an organization project sees who has access but cannot add people', () => {
  store.set('nexus.project.id', 'p-team')
  try {
    const html = renderWith(
      createElement(TeamPage),
      (qc) => {
        qc.setQueryData(queryKeys.project.list, PROJECTS)
        qc.setQueryData(queryKeys.team.members('p-team'), [{ user_id: 'u-owner', role: 'OWNER' }, { user_id: 'u-me', role: 'VIEWER' }])
      },
      '/app/team',
    )
    assert.match(html, /Everyone in <span[^>]*>Acme<\/span> can open and edit this project/)
    assert.doesNotMatch(html, /type="email"/)
    assert.doesNotMatch(html, /Rename|Move to organization|Delete project/)
    assert.match(html, /Only the project’s owner and admins can add or remove people/)
  } finally {
    store.set('nexus.project.id', 'p-personal')
  }
})

test('Organization page: owners rename, leave or delete it, add people by email and move projects in', async () => {
  const { OrgPage } = await import('../src/pages/OrgPage')
  const html = renderWith(
    createElement(Routes, null, createElement(Route, { path: '/app/org/:orgId', element: createElement(OrgPage) })),
    (qc) => {
      qc.setQueryData(queryKeys.project.list, PROJECTS)
      qc.setQueryData(queryKeys.orgs.list, [{ id: 'o1', name: 'Acme', created_at: '' }])
      qc.setQueryData(queryKeys.orgs.detail('o1'), {
        organization: { id: 'o1', name: 'Acme', created_at: '' },
        members: [{ org_id: 'o1', user_id: 'u-me', role: 'OWNER', name: 'me' }, { org_id: 'o1', user_id: 'u-b', role: 'MEMBER', name: 'Bea' }],
        projects: [{ id: 'p-team', display_name: 'Checkout', org_id: 'o1' }],
      })
      qc.setQueryData(queryKeys.orgs.invites('o1'), { items: [], count: 0 })
    },
    '/app/org/o1?invite=tok-9',
  )
  for (const label of ['Rename', 'Leave', 'Delete', 'Add existing', 'New project', 'Add people', 'Bea']) {
    assert.ok(html.includes(label), label)
  }
  assert.match(html, /Opens and edits the organization’s projects/)
  assert.doesNotMatch(html, /user ID|move work here from Desktop/i)
  // The invite link fills in "Join with a code".
  assert.match(html, /value="tok-9"/)
})
