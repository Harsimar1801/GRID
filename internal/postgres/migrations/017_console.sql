-- Admission floors are measured in hundredths of a CPU and MiB.
ALTER TABLE jobs ADD COLUMN min_cpu integer NOT NULL DEFAULT 10 CHECK(min_cpu IN (10,50,100)),
 ADD COLUMN min_ram_mib integer NOT NULL DEFAULT 64 CHECK(min_ram_mib IN (64,128,256,512,1024,2048,4096));

-- Retain the event metadata even after partial output cleanup. Never copy raw
-- telemetry, credentials, lease IDs, input bytes or worker output to events.
CREATE TABLE console_events (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 observed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 worker_id text NOT NULL,
 event text NOT NULL,
 job_id uuid,
 task_id uuid,
 ordinal integer,
 records bigint,
 batches integer
);
CREATE INDEX console_worker ON console_events(worker_id,id DESC) WHERE job_id IS NULL;
CREATE INDEX console_job ON console_events(job_id,id DESC) WHERE job_id IS NOT NULL;
CREATE INDEX console_decision ON task_attempts(leased_at DESC) WHERE scheduling_decision IS NOT NULL;
CREATE INDEX console_reassign ON recovery_events(id DESC) WHERE event='reassigned';
CREATE INDEX console_success ON task_attempts(ended_at) WHERE outcome='success';

CREATE FUNCTION console_connection() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE change text;
BEGIN
 IF TG_OP='INSERT' OR NEW.session_id IS DISTINCT FROM OLD.session_id THEN
  change:='registered';
 ELSIF NEW.unregistered_at IS DISTINCT FROM OLD.unregistered_at AND NEW.unregistered_at IS NOT NULL THEN
  change:='disconnected';
 ELSIF NEW.published_health IS DISTINCT FROM OLD.published_health THEN
  change:=lower(NEW.published_health);
 END IF;
 IF change IS NOT NULL THEN
  INSERT INTO console_events(worker_id,event) VALUES(NEW.id,change);
 END IF;
 RETURN NULL;
END $$;
CREATE TRIGGER console_connection AFTER INSERT OR UPDATE OF session_id,unregistered_at,published_health ON workers
 FOR EACH ROW EXECUTE FUNCTION console_connection();

CREATE FUNCTION console_checkpoint() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 INSERT INTO console_events(worker_id,event,job_id,task_id,ordinal,records,batches)
 SELECT a.worker_id,'checkpoint',t.job_id,t.id,a.ordinal,NEW.completed_records,NEW.completed_batches
 FROM task_attempts a JOIN tasks t ON t.id=a.task_id WHERE a.id=NEW.attempt_id;
 RETURN NULL;
END $$;
CREATE TRIGGER console_checkpoint AFTER INSERT ON batch_checkpoints
 FOR EACH ROW EXECUTE FUNCTION console_checkpoint();

-- Identical notifications in one transaction collapse into a single wake-up.
CREATE FUNCTION notify_console() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 PERFORM pg_notify('grid_console',(SELECT id::text FROM cluster WHERE singleton));
 RETURN NULL;
END $$;
CREATE TRIGGER console_worker_event AFTER INSERT ON console_events FOR EACH STATEMENT EXECUTE FUNCTION notify_console();
CREATE TRIGGER console_task_event AFTER UPDATE OF state ON tasks FOR EACH STATEMENT EXECUTE FUNCTION notify_console();
CREATE TRIGGER console_job_event AFTER INSERT OR UPDATE OF state ON jobs FOR EACH STATEMENT EXECUTE FUNCTION notify_console();
CREATE TRIGGER console_sample AFTER UPDATE OF telemetry_received_at ON workers FOR EACH STATEMENT EXECUTE FUNCTION notify_console();
