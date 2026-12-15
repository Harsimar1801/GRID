-- The queue is a projection of the original tasks. No second ownership record.
CREATE VIEW recovery_queue AS
 SELECT t.job_id,t.id AS task_id,t.attempt_id AS failed_attempt_id,
 a.worker_id AS previous_worker,a.outcome,t.retry_at,t.attempts,j.max_attempts,
 j.adapter,j.priority,t.retry_at<=statement_timestamp() AS ready
 FROM tasks t JOIN jobs j ON j.id=t.job_id JOIN task_attempts a ON a.id=t.attempt_id
 WHERE j.state='running' AND t.state='retrying';

ALTER TABLE task_attempts ADD COLUMN failure_class text
 CHECK(failure_class IS NULL OR
 (outcome IS NOT DISTINCT FROM 'retryable' AND failure_class IN ('timeout','runtime','transfer')) OR
 (outcome IS NOT DISTINCT FROM 'permanent' AND failure_class IN ('invalid_input','resource_limit')));

-- Match the current attempt against the durable task before taking action.
-- Previous attempts, completed siblings and cancelled jobs never enter this view.
CREATE VIEW recovery_candidates AS
 SELECT t.job_id,t.id AS task_id,t.state,t.attempt_id,t.expires_at,t.lease_id,t.updated_at,
 CASE WHEN t.state='checkpointed' THEN
   a.outcome='success' AND a.result=t.result AND a.ordinal=t.attempts AND
   CASE WHEN j.operation_config IS NULL THEN a.structured_result IS NULL
        ELSE a.structured_result IS NOT NULL AND r.digest=sha256(a.structured_result) END
 ELSE a.ended_at IS NULL AND a.ordinal=t.attempts AND a.worker_id=t.worker_id
      AND a.lease_id=t.lease_id AND a.expires_at=t.expires_at END IS TRUE AS verified
 FROM tasks t JOIN jobs j ON j.id=t.job_id
 JOIN task_attempts a ON a.id=t.attempt_id AND a.task_id=t.id
 LEFT JOIN result_receipts r ON r.attempt_id=a.id
 WHERE j.state='running' AND t.state IN ('leased','running','checkpointed');

CREATE TABLE recovery_events (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 job_id uuid NOT NULL REFERENCES jobs(id),
 task_id uuid NOT NULL REFERENCES tasks(id),
 attempt_id uuid NOT NULL REFERENCES task_attempts(id),
 worker_id text NOT NULL,
 ordinal integer NOT NULL,
 event text NOT NULL CHECK(event IN ('lease_retained','integrity_blocked','retry_queued',
 'reassigned','checkpoint_restored','recovered','retry_exhausted','permanent_failure')),
 reason text NOT NULL,
 retry_at timestamptz,
 observed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(attempt_id,event)
);
CREATE INDEX recovery_history ON recovery_events(job_id,id);

-- Publish only committed transitions. Subscribers reconcile via the journal.
CREATE FUNCTION notify_recovery() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 PERFORM pg_notify('grid_recovery', (to_jsonb(NEW) ||
   jsonb_build_object('cluster_id',(SELECT id FROM cluster WHERE singleton)))::text);
 RETURN NULL;
END $$;
CREATE TRIGGER recovery_notification AFTER INSERT ON recovery_events
 FOR EACH ROW EXECUTE FUNCTION notify_recovery();

-- All promotion paths, including a matching replay, require a valid receipt.
CREATE FUNCTION verify_checkpoint() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS (SELECT 1 FROM recovery_candidates
   WHERE task_id=OLD.id AND state='checkpointed' AND verified) THEN
   RAISE EXCEPTION 'invalid checkpoint receipt';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER checkpoint_integrity BEFORE UPDATE OF state ON tasks
 FOR EACH ROW WHEN (OLD.state='checkpointed' AND NEW.state='completed')
 EXECUTE FUNCTION verify_checkpoint();
