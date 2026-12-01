-- Local dev only (down migrations never ship in the image).
-- Restoring the global UNIQUE constraints fails if two accounts now hold
-- projects with the same canonical_url or root_commit; resolve those first.
DROP TABLE IF EXISTS project_invites;
DROP INDEX IF EXISTS idx_workspaces_user_machine_path;
DROP INDEX IF EXISTS idx_projects_org_id;
DROP INDEX IF EXISTS idx_projects_folder_name;
DROP INDEX IF EXISTS idx_projects_root_commit;
DROP INDEX IF EXISTS idx_projects_canonical_url;
ALTER TABLE projects DROP CONSTRAINT IF EXISTS projects_canonical_url_key;
ALTER TABLE projects DROP CONSTRAINT IF EXISTS projects_root_commit_key;
ALTER TABLE projects ADD CONSTRAINT projects_canonical_url_key UNIQUE (canonical_url);
ALTER TABLE projects ADD CONSTRAINT projects_root_commit_key UNIQUE (root_commit);
