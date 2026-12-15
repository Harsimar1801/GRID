-- Job progress and state labels remain compatible with earlier clients.
ALTER TABLE jobs
 ADD COLUMN priority integer NOT NULL DEFAULT 0 CHECK(priority BETWEEN 0 AND 100),
 ADD COLUMN max_attempts integer NOT NULL DEFAULT 3 CHECK(max_attempts BETWEEN 1 AND 10),
 ADD COLUMN retry_seconds integer NOT NULL DEFAULT 1 CHECK(retry_seconds BETWEEN 1 AND 3600);
DROP INDEX jobs_ready;
CREATE INDEX jobs_ready ON jobs(priority DESC,created_at,id) WHERE state IN ('queued','running');

CREATE TYPE task_state AS ENUM ('pending','leased','running','checkpointed','completed','failed','retrying','cancelled');
DROP TRIGGER task_guard ON tasks;
DROP INDEX tasks_ready;
DROP INDEX tasks_expired;
DROP INDEX worker_busy;
-- Remove the original state and attempt checks, retaining result bounds and FKs.
DO $$
DECLARE c record;
BEGIN
 FOR c IN SELECT DISTINCT conname FROM pg_constraint p JOIN pg_attribute a
   ON a.attrelid=p.conrelid AND a.attnum=ANY(p.conkey)
   WHERE p.conrelid='tasks'::regclass AND p.contype='c' AND a.attname IN ('state','attempts')
 LOOP
  EXECUTE format('ALTER TABLE tasks DROP CONSTRAINT %I',c.conname);
 END LOOP;
END $$;

ALTER TABLE tasks ALTER COLUMN state DROP DEFAULT;
ALTER TABLE tasks ALTER COLUMN state TYPE task_state USING
 (CASE state::text WHEN 'queued' THEN 'pending' WHEN 'succeeded' THEN 'completed' ELSE state::text END)::task_state;
ALTER TABLE tasks ALTER COLUMN state SET DEFAULT 'pending',
 ADD COLUMN attempt_id uuid,
 ADD COLUMN retry_at timestamptz;
UPDATE tasks SET attempt_id=gen_random_uuid() WHERE state='running';

CREATE TABLE task_attempts (
 id uuid PRIMARY KEY,
 task_id uuid NOT NULL REFERENCES tasks(id),
 ordinal integer NOT NULL CHECK(ordinal BETWEEN 1 AND 10),
 worker_id text NOT NULL REFERENCES workers(id),
 lease_id uuid UNIQUE NOT NULL,
 leased_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 expires_at timestamptz NOT NULL,
 started_at timestamptz,
 ended_at timestamptz,
 outcome text CHECK(outcome IN ('success','retryable','permanent','expired','cancelled','aborted')),
 result bigint,
 UNIQUE(task_id,ordinal),
 UNIQUE(task_id,id),
 CHECK((ended_at IS NULL)=(outcome IS NULL)),
 CHECK((outcome IS NOT DISTINCT FROM 'success')=(result IS NOT NULL))
);
INSERT INTO task_attempts(id,task_id,ordinal,worker_id,lease_id,leased_at,expires_at,started_at)
 SELECT attempt_id,id,attempts,worker_id,lease_id,updated_at,expires_at,updated_at FROM tasks WHERE state='running';
CREATE UNIQUE INDEX one_live_attempt ON task_attempts(task_id) WHERE ended_at IS NULL;

-- A closed attempt is the receipt used to recognize a retried report.
CREATE FUNCTION guard_attempt() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF OLD.ended_at IS NOT NULL OR
    (OLD.id,OLD.task_id,OLD.ordinal,OLD.worker_id,OLD.lease_id,OLD.leased_at,OLD.expires_at)
    IS DISTINCT FROM
    (NEW.id,NEW.task_id,NEW.ordinal,NEW.worker_id,NEW.lease_id,NEW.leased_at,NEW.expires_at)
    OR (OLD.started_at IS NOT NULL AND NEW.started_at IS DISTINCT FROM OLD.started_at)
 THEN RAISE EXCEPTION 'immutable attempt fields';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER attempt_guard BEFORE UPDATE ON task_attempts FOR EACH ROW EXECUTE FUNCTION guard_attempt();

ALTER TABLE tasks
 ADD FOREIGN KEY(id,attempt_id) REFERENCES task_attempts(task_id,id) DEFERRABLE INITIALLY DEFERRED,
 ADD CHECK(attempts BETWEEN 0 AND 10),
 ADD CHECK((state IN ('completed','checkpointed'))=(result IS NOT NULL)),
 ADD CHECK((state='retrying')=(retry_at IS NOT NULL)),
 ADD CHECK((state IN ('leased','running') AND attempts>0 AND attempt_id IS NOT NULL AND worker_id IS NOT NULL AND lease_id IS NOT NULL AND expires_at IS NOT NULL)
 OR (state NOT IN ('leased','running') AND worker_id IS NULL AND lease_id IS NULL AND expires_at IS NULL));
CREATE INDEX tasks_ready ON tasks(job_id,attempts,id) WHERE state IN ('pending','retrying');
CREATE INDEX tasks_expired ON tasks(expires_at) WHERE state IN ('leased','running');
CREATE INDEX tasks_checkpointed ON tasks(job_id) WHERE state='checkpointed';
CREATE UNIQUE INDEX worker_busy ON tasks(worker_id) WHERE state IN ('leased','running');

CREATE FUNCTION guard_task() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT (
  (OLD.state IN ('pending','retrying') AND NEW.state IN ('leased','cancelled','failed')) OR
  (OLD.state='leased' AND NEW.state='running') OR
  (OLD.state IN ('leased','running') AND NEW.state IN ('retrying','checkpointed','completed','cancelled','failed')) OR
  (OLD.state='checkpointed' AND NEW.state='completed' AND NEW.result IS NOT DISTINCT FROM OLD.result)
 ) OR NEW.job_id<>OLD.job_id OR NEW.input_key<>OLD.input_key
 OR NEW.attempts<>OLD.attempts+(NEW.state='leased')::integer
 OR (NEW.state<>'leased' AND NEW.attempt_id IS DISTINCT FROM OLD.attempt_id)
 OR (NEW.state='running' AND (NEW.worker_id,NEW.lease_id,NEW.expires_at) IS DISTINCT FROM (OLD.worker_id,OLD.lease_id,OLD.expires_at))
 THEN RAISE EXCEPTION 'invalid task transition % -> %',OLD.state,NEW.state;
 END IF;
 NEW.updated_at:=clock_timestamp();
 RETURN NEW;
END $$;
CREATE TRIGGER task_guard BEFORE UPDATE ON tasks FOR EACH ROW EXECUTE FUNCTION guard_task();
