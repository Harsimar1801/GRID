-- Old general-purpose submissions have no affirmative replay declaration.
-- They each have one task. Close only already queued retries, never a live
-- lease, completed checkpoint or dataset task. Preserve immutable receipts.
WITH blocked AS (
 UPDATE tasks t SET state='failed',retry_at=NULL FROM jobs j
 WHERE t.job_id=j.id AND j.project_sha256<>'' AND j.adapter<>'grid.cpu.v1'
 AND j.state='running' AND t.state='retrying'
 RETURNING t.job_id,t.id,t.attempt_id
), journal AS (
 INSERT INTO recovery_events(job_id,task_id,attempt_id,worker_id,ordinal,event,reason)
 SELECT b.job_id,b.id,a.id,a.worker_id,a.ordinal,'permanent_failure','retry_not_authorized'
 FROM blocked b JOIN task_attempts a ON a.id=b.attempt_id
)
UPDATE jobs SET state='failed' WHERE id IN (SELECT job_id FROM blocked);

-- Fail closed even if a stale queue writer tries to bypass the effective
-- budget. Both edges use OLD.attempts, before a new lease increments it.
CREATE FUNCTION guard_runtime_retry() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS (SELECT FROM jobs j WHERE j.id=NEW.job_id AND
   (j.project_sha256='' OR j.adapter='grid.cpu.v1' OR
    (OLD.attempts<j.max_attempts AND (j.workload_spec->'retry'->'side_effect_free')::text='true'))) THEN
   RAISE EXCEPTION 'runtime retry not authorized';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER runtime_retry_guard BEFORE UPDATE OF state ON tasks
 FOR EACH ROW WHEN (NEW.state='retrying' OR (OLD.state='retrying' AND NEW.state='leased'))
 EXECUTE FUNCTION guard_runtime_retry();

-- Independent of truncated observation logs. Ranks are monotone within an
-- attempt. A stage records entry, never proof that an output is reusable.
CREATE TABLE runtime_stages (
 attempt_id uuid NOT NULL REFERENCES task_attempts(id),
 position smallint NOT NULL CHECK(position BETWEEN 1 AND 6),
 stage text NOT NULL CHECK(stage IN ('prepare','input','compile','build','run','publish','committed')),
 entered_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(attempt_id,position)
);
CREATE FUNCTION runtime_stage_boundary() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS (SELECT FROM execution_streams WHERE task_id=NEW.task_id) THEN RETURN NULL; END IF;
 IF OLD.started_at IS NULL AND NEW.started_at IS NOT NULL THEN
   INSERT INTO runtime_stages VALUES(NEW.id,1,'prepare',DEFAULT);
 END IF;
 IF NEW.outcome='success' THEN
   INSERT INTO runtime_stages VALUES(NEW.id,6,'committed',DEFAULT);
 END IF;
 RETURN NULL;
END $$;
CREATE TRIGGER runtime_stage_attempt AFTER UPDATE OF started_at,outcome ON task_attempts
 FOR EACH ROW EXECUTE FUNCTION runtime_stage_boundary();

CREATE TABLE simulation_checkpoints (
 task_id uuid NOT NULL,
 attempt_id uuid NOT NULL,
 version integer NOT NULL CHECK(version>0),
 samples integer NOT NULL CHECK(samples BETWEEN 1 AND 10000000),
 hits integer NOT NULL CHECK(hits BETWEEN 0 AND samples),
 checksum bytea NOT NULL CHECK(octet_length(checksum)=32),
 restored boolean NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(attempt_id,samples),
 FOREIGN KEY(task_id,attempt_id) REFERENCES task_attempts(task_id,id)
);
CREATE INDEX simulation_recovery ON simulation_checkpoints(task_id,samples DESC);
CREATE TRIGGER simulation_owner BEFORE INSERT ON simulation_checkpoints
 FOR EACH ROW WHEN (NOT NEW.restored) EXECUTE FUNCTION check_batch_owner();
CREATE FUNCTION immutable_simulation() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 RAISE EXCEPTION 'immutable simulation checkpoint';
END $$;
CREATE TRIGGER simulation_guard BEFORE UPDATE ON simulation_checkpoints
 FOR EACH ROW EXECUTE FUNCTION immutable_simulation();
