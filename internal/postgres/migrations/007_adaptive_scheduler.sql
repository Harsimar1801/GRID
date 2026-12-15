ALTER TABLE workers ADD COLUMN last_poll_at timestamptz,
 ADD COLUMN dataset_execution boolean NOT NULL DEFAULT true,
 ADD COLUMN waiting_since timestamptz, ADD COLUMN last_assigned_at timestamptz;
CREATE INDEX workers_recent_poll ON workers(last_poll_at) WHERE unregistered_at IS NULL;

ALTER TABLE tasks ADD COLUMN input_bytes bigint CHECK(input_bytes BETWEEN 0 AND 268435456);

ALTER TABLE task_attempts ADD COLUMN scheduling_decision jsonb,
 ADD COLUMN transfer_seconds double precision CHECK(transfer_seconds>0),
 ADD COLUMN transfer_bytes bigint CHECK(transfer_bytes BETWEEN 0 AND 268435456);
CREATE INDEX worker_attempt_history ON task_attempts(worker_id,ended_at DESC)
 WHERE ended_at IS NOT NULL;
