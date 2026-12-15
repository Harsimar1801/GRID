CREATE TYPE execution_state AS ENUM ('queued','running','succeeded','failed');

CREATE TABLE jobs (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 adapter text NOT NULL CHECK (adapter = 'dataset.lines.v1'),
 state execution_state NOT NULL DEFAULT 'queued',
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 updated_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE TABLE tasks (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 job_id uuid NOT NULL REFERENCES jobs(id),
 input_key text NOT NULL,
 state execution_state NOT NULL DEFAULT 'queued',
 attempts integer NOT NULL DEFAULT 0 CHECK(attempts BETWEEN 0 AND 3),
 worker_id text,
 lease_id uuid,
 expires_at timestamptz,
 result bigint CHECK(result BETWEEN 0 AND 268435456),
 updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(job_id,input_key),
 CHECK((state='succeeded') = (result IS NOT NULL)),
 CHECK(state <> 'queued' OR attempts < 3),
 CHECK(state NOT IN ('running','succeeded') OR attempts > 0),
 CHECK((state='running' AND worker_id IS NOT NULL AND lease_id IS NOT NULL AND expires_at IS NOT NULL)
    OR (state<>'running' AND worker_id IS NULL AND lease_id IS NULL AND expires_at IS NULL))
);

CREATE INDEX jobs_ready ON jobs(created_at,id) WHERE state IN ('queued','running');
CREATE INDEX tasks_ready ON tasks(job_id,attempts,id) WHERE state='queued';
CREATE INDEX tasks_expired ON tasks(expires_at) WHERE state='running';
CREATE UNIQUE INDEX worker_busy ON tasks(worker_id) WHERE state='running';

-- Reject illegal edges even when another client writes to these tables.
CREATE FUNCTION guard_transition() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF OLD.state IN ('succeeded','failed') OR
    (OLD.state='queued' AND NEW.state<>'running' AND NOT (TG_TABLE_NAME='tasks' AND NEW.state='failed')) OR
    (OLD.state='running' AND NEW.state NOT IN ('succeeded','failed') AND NOT (TG_TABLE_NAME='tasks' AND NEW.state='queued'))
 THEN
  RAISE EXCEPTION 'invalid % transition % -> %', TG_TABLE_NAME, OLD.state, NEW.state;
 END IF;
 NEW.updated_at := clock_timestamp();
 RETURN NEW;
END $$;

CREATE TRIGGER job_guard BEFORE UPDATE ON jobs FOR EACH ROW EXECUTE FUNCTION guard_transition();
CREATE TRIGGER task_guard BEFORE UPDATE ON tasks FOR EACH ROW EXECUTE FUNCTION guard_transition();

CREATE VIEW job_progress AS
 SELECT j.id,j.created_at,j.state,count(*)::integer AS partitions,
 count(t.result)::integer AS completed,coalesce(sum(t.result),0)::bigint AS lines
 FROM jobs j JOIN tasks t ON t.job_id=j.id GROUP BY j.id;
