-- 057_teams_projects.up.sql
-- Teams & projects: scoped project resolution and project invites.
--
-- 1. projects.canonical_url and projects.root_commit were globally UNIQUE
--    (001_initial), so the first account to register a repo URL owned that
--    identity for everyone: a stranger cloning the same public repo was
--    resolved onto (and leaked) the other account's project, and
--    POST /orgs/{id}/projects failed with a unique violation. Resolution is
--    now scoped to the projects the caller can access, so the same URL may
--    exist once per account or team. The UNIQUE constraints become plain
--    lookup indexes. No rows change: existing projects keep their identity.
-- 2. project_invites mirrors org_invites for "share this project with
--    someone who has no account yet".
--
-- Forward-only and idempotent.

DO $$
DECLARE cname text;
BEGIN
    FOR cname IN
        SELECT c.conname
        FROM pg_constraint c
        JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = ANY (c.conkey)
        WHERE c.conrelid = 'projects'::regclass
          AND c.contype = 'u'
          AND array_length(c.conkey, 1) = 1
          AND a.attname IN ('canonical_url', 'root_commit')
    LOOP
        EXECUTE format('ALTER TABLE projects DROP CONSTRAINT IF EXISTS %I', cname);
    END LOOP;
END $$;

CREATE INDEX IF NOT EXISTS idx_projects_canonical_url ON projects (canonical_url) WHERE canonical_url IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_projects_root_commit ON projects (root_commit) WHERE root_commit IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_projects_folder_name ON projects (folder_name);
CREATE INDEX IF NOT EXISTS idx_projects_org_id ON projects (org_id) WHERE org_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_workspaces_user_machine_path ON workspaces (user_id, machine_id, path);

CREATE TABLE IF NOT EXISTS project_invites (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id  UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    email       TEXT NOT NULL,
    role        TEXT NOT NULL,
    token       TEXT NOT NULL UNIQUE,
    invited_by  TEXT,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at  TIMESTAMPTZ NOT NULL,
    accepted_at TIMESTAMPTZ,
    revoked_at  TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_project_invites_project ON project_invites (project_id, created_at DESC);
