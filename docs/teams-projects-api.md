# Teams & projects API

How people create projects, put them in a team, share them, and link local
folders. For the desktop (nx_call) and portal (HTTP) clients.

Terms: an **organization** (shown as a *team*) holds projects and members. A
**project** is personal (`org_id` empty) or belongs to one organization. A
**workspace** is one person's checkout of a project on one machine (machine id +
folder path).

## Access rules

| Who | Effective project role (`my_role`) |
| --- | --- |
| Project creator | `OWNER` |
| Explicit project member | their role: `ADMIN`, `EDITOR`, `VIEWER` or a custom role |
| Org `OWNER` / `ADMIN` (project in that org) | `ADMIN` |
| Org `MEMBER` (project in that org) | `EDITOR` |

The higher of the explicit and org-derived role applies. Org-derived access ends
when the person leaves the org, the project leaves the org, or the org is
deleted. Session (chat) *content* privacy is unchanged: an org admin is not a
project admin for private chats.

Permissions per role: `OWNER`/`ADMIN` all; `EDITOR` memory/branch/episode/session
read+write (no `member:invite`, `member:manage`); `VIEWER` read only.

## Errors

HTTP errors use the standard envelope. The teams & projects routes add a stable
`reason`:

```json
{"error": {"code": 403, "reason": "invite_email_mismatch", "message": "This invite was sent to b***@acme.dev. Sign in with that email to accept it.", "request_id": "9R2NJ1KAJTV8"}}
```

| reason | HTTP | Meaning |
| --- | --- | --- |
| `invalid_request` | 400 | Missing or malformed field (message says which) |
| `not_project_member` | 403 | Caller can't open the project |
| `insufficient_role` | 403 | Caller's role is too low for this action |
| `not_org_member` | 403 | Caller isn't a member of the team named in the request |
| `project_not_found` | 404 | Project doesn't exist |
| `org_not_found` | 404 | Team doesn't exist |
| `invite_not_found` | 404 | Unknown invite code |
| `invite_revoked` | 410 | Invite was withdrawn |
| `invite_expired` | 410 | Invite expired (invites last 14 days) |
| `invite_used` | 409 | Invite already accepted |
| `invite_email_mismatch` | 403 | Invite names another email than the caller's account |
| `last_owner` | 409 | Last team owner can't leave |
| `account_lookup_unavailable` | 503 | Email lookup unavailable (retry) |
| `unsupported` | 501 | Server store lacks the feature |

Older routes keep `{"error":{"code","message"}}` without `reason`.

**nx_call** errors: `{"ok": false, "error": "<message> (ref <request id>)", "status": 403, "error_code": "invite_email_mismatch"}`.
`status` is present for any cloud error, `error_code` only when the server sent a
`reason`. Local validation errors (missing argument) have only `error`.

## Shapes

**Project** (every project response, and each `GET /projects` item):

```json
{
  "id": "uuid",
  "canonical_url": "github.com/acme/app",   // omitted when none
  "root_commit": "sha",                      // omitted when none
  "folder_name": "app",
  "display_name": "App",                     // omitted when unset
  "org_id": "uuid",                          // omitted for personal projects
  "created_by": "uuid",                      // omitted when unknown
  "created_at": "RFC3339",
  "org_name": "Acme",                        // omitted for personal projects
  "my_role": "OWNER|ADMIN|EDITOR|VIEWER|<custom>",
  "member_count": 3,                         // creator + explicit members + org members
  "workspaces": [{"machine_id": "host", "path": "C:\\src\\app"}]  // caller's own checkouts; [] if none
}
```

**Invite** (`token` only in the create response):

```json
{"id": "uuid", "project_id": "uuid", "email": "a@b.dev", "role": "EDITOR", "token": "hex",
 "invited_by": "uuid", "created_at": "...", "expires_at": "...", "accepted_at": "...", "revoked_at": "..."}
```

Org invites are the same with `org_id` instead of `project_id` and roles
`OWNER|ADMIN|MEMBER`.

## HTTP endpoints

All require `Authorization: Bearer <token>`.

### Projects

| Method & path | Body | Who | Success |
| --- | --- | --- | --- |
| `GET /projects` (also `GET /v1/agent/projects`) | | any | `200 {"items": [Project], "count": n}` |
| `POST /projects` | `{"display_name": "App", "org_id"?: "uuid"}` | any; with `org_id` a member of that team (any role) | `201 Project` (caller is `OWNER`) |
| `PATCH /projects/{id}` | `{"display_name": "New"}` (1-200 chars) | `my_role` ≥ `ADMIN` | `200 Project` |
| `DELETE /projects/{id}` | | project `OWNER`, or team `OWNER`/`ADMIN` of the project's team | `200 {"deleted": true, "project_id": "uuid"}` |
| `PUT /projects/{id}/org` | `{"org_id": "uuid"}` or `{"org_id": null}` (key required) | attach/move: `my_role` ≥ `ADMIN` and member of the target team; detach (`null`): project `OWNER` or `OWNER`/`ADMIN` of the current team | `200 Project` (no-op if unchanged) |
| `POST /projects/resolve` | `{"canonical_url"?, "root_commit"?, "folder_name"?, "machine_id"?, "path"?}` (one of the first three required) | any | `200 Project` |

`DELETE /projects/{id}` removes, for everyone, the project's members, invites,
roles, workspaces (folder links), memory, episodes, chats with their turns and
files, and capture settings. A deleted project's folders resolve to a new
personal project next time.

Detaching makes the project personal again; its creator stays `OWNER`
(the detaching user becomes owner if the project had no creator).

#### Resolve rules (`POST /projects/resolve`)

Only projects the caller can open are ever returned. In order:

1. **Sticky binding**: the caller's own workspace at `machine_id` + `path`
   (exact). Without `machine_id`, any of the caller's workspaces whose path
   matches case- and slash-insensitively. A bound project that has no
   canonical URL / root commit yet (created by name, then linked) adopts the
   ones in the request, so teammates' checkouts of that repository match it.
2. Normalized `canonical_url` (`git@github.com:Acme/App.git` = `https://github.com/acme/app`).
3. `root_commit`.
4. `folder_name`, only when neither URL nor root commit was given.
5. The caller's own folder-only project with the same folder name that no
   checkout ever registered (made by an agent before git info was known)
   adopts the URL / root commit.
6. Otherwise a new personal project owned by the caller.

Among several matches: a project in a team the caller belongs to wins, then the
most recently active.

### Project members & invites

| Method & path | Body | Who | Success |
| --- | --- | --- | --- |
| `GET /projects/{id}/members` | | project member | `200 {"items": [{"user_id", "role", "name", "email"}], "count"}` (explicit members + creator; `name`/`email` when known) |
| `POST /projects/{id}/members` | `{"email": "a@b.dev", "role"?: "ADMIN|EDITOR|VIEWER"}` or `{"user_id": "uuid", "role"?}` | `member:invite` (`ADMIN`+); adding an `ADMIN` needs `my_role` ≥ `ADMIN` | existing account: `201 {"project_id", "user_id", "role", "added": true, "invited": false}`; no account: `201 {"invited": true, "added": false, "email_sent": bool, "invite": Invite}` |
| `PUT /projects/{id}/members/{userId}/role` | `{"role": "ADMIN|EDITOR|VIEWER|<custom>"}` | `member:manage` | `200 {"project_id", "user_id", "role"}` |
| `DELETE /projects/{id}/members` | `{"user_id": "uuid"}` | `member:manage` | `200 {"project_id", "user_id", "revoked": true}`; creator → 409 |
| `GET /projects/{id}/invites` | | `member:invite` | `200 {"items": [Invite without token], "count"}` |
| `DELETE /projects/{id}/invites/{inviteId}` | | `member:invite` | `200 {"revoked": true}` |

Default role is `EDITOR`. `OWNER` can't be granted. Re-adding an existing member
with a role changes their role.

### Accepting invites

`POST /invites/accept` `{"token": "..."}` accepts an org **or** project invite.
`POST /orgs/invites/accept` is the same handler (kept for older clients).

- If the invite names an email, the caller's account email must match
  (case-insensitive), else `403 invite_email_mismatch`.
- Revoked `410 invite_revoked`, expired `410 invite_expired`, used
  `409 invite_used`, unknown `404 invite_not_found`.
- Accepting never lowers an existing role.

Responses:

```json
{"kind": "org", "org_id": "uuid", "org_name": "Acme", "user_id": "uuid", "role": "MEMBER", "granted_by": "uuid", "created_at": "..."}
{"kind": "project", "project_id": "uuid", "project_name": "App", "user_id": "uuid", "role": "EDITOR", "project": Project}
```

Invite emails link to `<app>/app/org?invite=<token>` for both kinds.

### Teams (organizations)

| Method & path | Body | Who | Success |
| --- | --- | --- | --- |
| `PATCH /orgs/{id}` | `{"name": "Acme Inc"}` (1-200 chars) | team `OWNER`/`ADMIN` | `200 Organization` |
| `DELETE /orgs/{id}` | | team `OWNER` | `200 {"deleted": true, "org_id", "projects_made_personal": n}` |
| `POST /orgs/{id}/leave` | | member | `200 {"left": true, "org_id"}`; last owner → `409 last_owner` |
| `POST /orgs/{id}/members` | `{"email": "a@b.dev", "role"?: "OWNER|ADMIN|MEMBER"}` or `{"user_id", "role"?}` | team `OWNER`/`ADMIN` (only an `OWNER` grants `OWNER`) | existing account: `201 OrganizationMember {"org_id", "user_id", "role", "granted_by", "created_at"}`; no account: `201 {"invited": true, "added": false, "email_sent": bool, "invite": OrgInvite}` |
| `POST /orgs/{id}/projects` | `{"project_id": "uuid"}` attaches an existing project (rules of `PUT /projects/{id}/org`) → `200 Project`; or `{"display_name"?, "folder_name"?, "canonical_url"?, "root_commit"?}` creates one (any team member) → `201 Project` | | |

Deleting a team makes its projects personal projects of their creators;
memberships and pending invites are removed.

## nx_call methods (desktop)

Every method returns the HTTP success body above as `result`, unless noted.
IDs may also be passed as `id`.

| Method | Params | HTTP |
| --- | --- | --- |
| `projects.list` | | `GET /v1/agent/projects` |
| `projects.create` | `display_name` (or `name`), `org_id?` | `POST /projects` |
| `projects.rename` | `project_id`, `display_name` (or `name`) | `PATCH /projects/{id}` |
| `projects.delete` | `project_id`, `confirm: true` (required) | `DELETE /projects/{id}` |
| `projects.set_org` | `project_id`, `org_id` (team id; `""` or `null` = personal; key required) | `PUT /projects/{id}/org` |
| `projects.members` | `project_id` | `GET /projects/{id}/members` |
| `projects.member_add` | `project_id`, `email` or `user_id`, `role?` (uppercased) | `POST /projects/{id}/members` |
| `projects.member_role` | `project_id`, `user_id`, `role` | `PUT /projects/{id}/members/{userId}/role` |
| `projects.member_remove` | `project_id`, `user_id` | `DELETE /projects/{id}/members` |
| `projects.invites` | `project_id` | `GET /projects/{id}/invites` |
| `projects.invite_revoke` | `project_id`, `invite_id` | `DELETE /projects/{id}/invites/{inviteId}` |
| `invites.accept` | `token` | `POST /invites/accept` |
| `orgs.invite_accept` | `token` | `POST /orgs/invites/accept` (same handler) |
| `orgs.rename` | `org_id`, `name` | `PATCH /orgs/{id}` |
| `orgs.delete` | `org_id`, `confirm: true` (required) | `DELETE /orgs/{id}` |
| `orgs.leave` | `org_id` | `POST /orgs/{id}/leave` |
| `orgs.member_add` | `org_id`, `email` or `user_id`, `role?` | `POST /orgs/{id}/members` |
| `workspaces.attach` | `path`, `project_id`, `add?`, `confirm?` | local, see below |

Existing methods unchanged: `orgs.list`, `orgs.create`, `orgs.get`,
`orgs.member_role`, `orgs.member_remove`, `orgs.invite_create`, `orgs.invites`,
`orgs.invite_revoke`, `capture.configure`, `status.get`.

### `workspaces.attach`

Links a monitored folder to a project the person picked. It registers the
folder's workspace against that project (the server keeps it as the folder's
sticky binding), restarts capture so the folder uploads there (pause state is
kept), and returns that folder's `workspace_details` row.

With `add: true` (requires `confirm: true`, the person's capture consent) a
folder that isn't monitored yet is linked first and then added to the
monitored list, so capture never resolves it to a project of its own.

Errors (`ok: false`): folder not in the monitored list without `add` ("Nexus
isn't monitoring … yet"), not signed in, or "you don't have access to that
project…" when the server refuses (403).

### Capture status (`capture.configure` / status result)

`workspace_details[]` (one per monitored folder):

```json
{
  "path": "C:\\src\\app",
  "state": "connecting|monitoring|needs attention|needs_access|unavailable|paused",
  "project_id": "uuid",            // once linked
  "project_name": "App",           // once linked
  "org_name": "Acme",              // "" for personal projects
  "error": "human sentence",       // when state is needs attention / needs_access
  "access": {                      // only when state is needs_access
    "project_id": "uuid", "project_name": "Secret app",
    "reason": "not_project_member",
    "message": "You don't have access to Secret app. Ask its owner to add you, or link the folder to another project."
  },
  "last_scan_at": "...", "matched_files": 0, "agent_files": 0
}
```

`needs_access`: the server refused this folder's project. Capture retries with
back-off (1, 2, 4, 8, then every 15 minutes) and recovers by itself once access
is granted; `workspaces.attach` to another project fixes it at once.

`discovered_workspaces[]` (folders where agents ran) now carry
`"state": "pending_approval"` (not monitored; never captured without approval)
or `"approved"`.

## Agents over MCP (`POST /v1/agent/mcp`)

Agents are connected once, user-wide, without a project. On `tools/call` with no
`X-Nexus-Project` header and no usable `project_id` argument, the server links
the call to the agent's folder with the resolve rules above (a new personal
project for a folder it hasn't seen). `initialize` and `tools/list` never create
projects. An explicit `X-Nexus-Project` header always wins.

The folder comes from:

- the stdio proxy (`nexus-mcp-proxy`), which sends `X-Nexus-Workspace` (repo
  root or working folder), `X-Nexus-Git-Remote`, `X-Nexus-Root-Commit` unless
  `NEXUS_PROJECT` is set; `NEXUS_WORKSPACE` overrides the folder;
- or tool arguments on every tool that takes `project_id`:
  `workspace_path`, `git_remote`, `root_commit` (all optional strings).

A `project_id` argument the caller can't use is replaced by the folder's
project. When the folder can't be linked (a home folder or drive root without
git, or a server error), the call fails with a JSON-RPC error (HTTP 200) whose
message says why, never an HTTP 404.
