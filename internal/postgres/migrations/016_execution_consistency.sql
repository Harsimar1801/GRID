-- The existing (task_id,ordinal) key and guard_task's exact +1 rule
-- make the attempt ordinal a durable, strictly increasing per-task fence.
CREATE UNIQUE INDEX one_success_per_task ON task_attempts(task_id) WHERE outcome='success';

-- Pre-upgrade attempts have no provable session. Keep them for expiry
-- and recovery, never infer the original session from a later registration.
ALTER TABLE task_attempts ADD COLUMN owner_session uuid,
 ADD COLUMN checkpoint_digest bytea CHECK(octet_length(checkpoint_digest)=32);

CREATE FUNCTION check_assignment() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP='INSERT' THEN
  IF NEW.ended_at IS NOT NULL OR NOT EXISTS (
   SELECT FROM tasks t JOIN workers w ON w.id=t.worker_id
   WHERE t.id=NEW.task_id AND t.attempt_id=NEW.id AND t.attempts=NEW.ordinal
    AND t.worker_id=NEW.worker_id AND t.lease_id=NEW.lease_id AND t.expires_at=NEW.expires_at
    AND t.state='leased' AND w.session_id=NEW.owner_session AND w.unregistered_at IS NULL
  ) THEN RAISE EXCEPTION 'invalid assignment'; END IF;
 ELSIF NEW.owner_session IS DISTINCT FROM OLD.owner_session THEN
  RAISE EXCEPTION 'immutable owner session';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER assignment_guard BEFORE INSERT OR UPDATE OF owner_session ON task_attempts
 FOR EACH ROW EXECUTE FUNCTION check_assignment();

-- Check the owner before accepting a partial generation. Historical
-- generations remain restorable after the originating attempt closes.
CREATE FUNCTION check_batch_owner() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS (
  SELECT FROM tasks t JOIN task_attempts a ON a.id=t.attempt_id AND a.task_id=t.id
  JOIN workers w ON w.id=a.worker_id
  WHERE t.id=NEW.task_id AND a.id=NEW.attempt_id AND a.ordinal=t.attempts
   AND t.state='running' AND a.ended_at IS NULL AND a.started_at IS NOT NULL
   AND a.worker_id=t.worker_id AND a.lease_id=t.lease_id AND a.expires_at=t.expires_at
   AND w.session_id=a.owner_session AND w.unregistered_at IS NULL
   AND t.expires_at>clock_timestamp()
 ) THEN RAISE EXCEPTION 'invalid checkpoint owner'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER batch_owner BEFORE INSERT ON batch_checkpoints
 FOR EACH ROW EXECUTE FUNCTION check_batch_owner();

-- The controller writes the task then the attempt in one transaction.
-- Inspect their final state, never a transient half of that pair.
CREATE FUNCTION verify_task_commit() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS (
  SELECT FROM tasks t JOIN task_attempts a ON a.id=t.attempt_id AND a.task_id=t.id
  JOIN workers w ON w.id=a.worker_id AND w.session_id=a.owner_session AND w.unregistered_at IS NULL
  JOIN jobs j ON j.id=t.job_id LEFT JOIN result_receipts r ON r.attempt_id=a.id
  WHERE t.id=NEW.id AND t.attempts=a.ordinal AND a.outcome='success'
   AND a.ended_at<a.expires_at AND t.result=a.result AND t.state IN ('checkpointed','completed')
   AND ((j.operation_config IS NULL AND a.structured_result IS NULL)
     OR (j.operation_config IS NOT NULL AND r.digest=sha256(a.structured_result)))
 ) THEN RAISE EXCEPTION 'incomplete task commit'; END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER task_commit AFTER UPDATE ON tasks DEFERRABLE INITIALLY DEFERRED
 FOR EACH ROW WHEN (NEW.state='checkpointed' OR (NEW.state='completed' AND OLD.state<>'checkpointed'))
 EXECUTE FUNCTION verify_task_commit();

-- Reserve within the submission transaction. No separate pending-key state.
CREATE TABLE job_submissions (
 key_hash bytea PRIMARY KEY CHECK(octet_length(key_hash)=32),
 request_digest bytea NOT NULL CHECK(octet_length(request_digest)=32),
 job_id uuid NOT NULL UNIQUE REFERENCES jobs(id) DEFERRABLE INITIALLY DEFERRED
);
