ALTER TABLE jobs ADD COLUMN batch_checkpoints boolean NOT NULL DEFAULT false;
ALTER TABLE workers ADD COLUMN checkpoint_version integer NOT NULL DEFAULT 0;
ALTER TABLE task_attempts ADD COLUMN final_batch_digest bytea
 CHECK(final_batch_digest IS NULL OR (octet_length(final_batch_digest)=32 AND structured_result IS NOT NULL));

-- Each generation is a self-contained prefix. The bytea payload is bounded
-- by the existing result envelope limit and stored with its manifest.
CREATE TABLE batch_checkpoints (
 generation bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 task_id uuid NOT NULL REFERENCES tasks(id),
 attempt_id uuid NOT NULL,
 version integer NOT NULL CHECK(version>0),
 completed_batches integer NOT NULL CHECK(completed_batches BETWEEN 1 AND 63),
 completed_records bigint NOT NULL CHECK(completed_records>0),
 input_offset bigint NOT NULL CHECK(input_offset>0),
 manifest bytea NOT NULL CHECK(octet_length(manifest) BETWEEN 1 AND 4096),
 partial_output bytea NOT NULL CHECK(octet_length(partial_output) BETWEEN 1 AND 458752),
 checksum bytea NOT NULL CHECK(octet_length(checksum)=32),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 FOREIGN KEY(task_id,attempt_id) REFERENCES task_attempts(task_id,id)
);
CREATE INDEX checkpoint_latest ON batch_checkpoints(task_id,generation DESC);
CREATE INDEX checkpoint_cleanup ON batch_checkpoints(created_at);

