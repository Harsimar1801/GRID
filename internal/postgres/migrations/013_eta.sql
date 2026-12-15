-- Forecasts are observations. No queue or lease decision reads these tables.
ALTER TABLE task_attempts
 ADD COLUMN restored_bytes bigint NOT NULL DEFAULT 0 CHECK(restored_bytes>=0),
 ADD COLUMN restored_batches integer NOT NULL DEFAULT 0 CHECK(restored_batches BETWEEN 0 AND 63),
 ADD COLUMN restore_seconds double precision CHECK(restore_seconds>=0);

-- Keep a durable subscription until the terminal sample commits, including
-- jobs that start and finish between ticks or during a controller outage.
CREATE TABLE eta_watch(job_id uuid PRIMARY KEY REFERENCES jobs(id));
INSERT INTO eta_watch SELECT id FROM jobs WHERE state IN ('queued','running');
CREATE FUNCTION watch_eta() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 INSERT INTO eta_watch VALUES (NEW.id);
 RETURN NULL;
END $$;
CREATE TRIGGER eta_subscribe AFTER INSERT ON jobs FOR EACH ROW EXECUTE FUNCTION watch_eta();

CREATE TABLE eta_history (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 job_id uuid NOT NULL REFERENCES jobs(id),
 sample jsonb NOT NULL
);
CREATE INDEX eta_job_cursor ON eta_history(job_id,id);

-- One observation per job so repeated downloads cannot dominate the model.
CREATE TABLE eta_aggregation (
 job_id uuid PRIMARY KEY REFERENCES jobs(id),
 kind text NOT NULL,
 input_bytes bigint NOT NULL,
 partitions integer NOT NULL,
 seconds double precision NOT NULL CHECK(seconds>0),
 observed_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX eta_recent_aggregation ON eta_aggregation(observed_at DESC);
