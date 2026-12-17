CREATE TABLE artifact_publications (
 id uuid PRIMARY KEY,
 task_id uuid NOT NULL REFERENCES tasks(id),
 attempt_id uuid NOT NULL REFERENCES task_attempts(id),
 entries jsonb NOT NULL CHECK(jsonb_typeof(entries)='array' AND jsonb_array_length(entries) BETWEEN 1 AND 32),
 bytes bigint NOT NULL CHECK(bytes BETWEEN 0 AND 68157440),
 staging_until timestamptz NOT NULL DEFAULT clock_timestamp()+interval '30 minutes',
 expires_at timestamptz,
 purged boolean NOT NULL DEFAULT false,
 CHECK(NOT purged OR bytes=0)
);
CREATE UNIQUE INDEX artifact_one_manifest ON artifact_publications(task_id) WHERE expires_at IS NOT NULL;
CREATE INDEX artifact_cleanup ON artifact_publications(coalesce(expires_at,staging_until)) WHERE NOT purged;
