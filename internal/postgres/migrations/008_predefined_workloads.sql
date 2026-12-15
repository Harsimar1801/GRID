ALTER TABLE jobs DROP CONSTRAINT jobs_adapter_check;
ALTER TABLE jobs ADD COLUMN dataset_id uuid, ADD COLUMN operation_config bytea,
 ADD CHECK ((adapter='dataset.lines.v1' AND dataset_id IS NULL AND operation_config IS NULL)
 OR (adapter='dataset.predefined.v1' AND dataset_id IS NOT NULL AND octet_length(operation_config) BETWEEN 1 AND 8192 AND operation_config IS NOT NULL));
CREATE INDEX managed_jobs_active ON jobs(dataset_id) WHERE state IN ('queued','running');

ALTER TABLE tasks ADD COLUMN input_manifest jsonb, ADD COLUMN input_ordinal integer,
 ADD CHECK ((input_manifest IS NULL)=(input_ordinal IS NULL));
CREATE UNIQUE INDEX managed_task_order ON tasks(job_id,input_ordinal) WHERE input_ordinal IS NOT NULL;
ALTER TABLE task_attempts ADD COLUMN structured_result bytea
 CHECK (structured_result IS NULL OR
 (outcome IS NOT DISTINCT FROM 'success' AND octet_length(structured_result) BETWEEN 1 AND 458752));
ALTER TABLE workers ADD COLUMN predefined_operations boolean NOT NULL DEFAULT false;
