-- Execution history is separate from result receipts. The head survives
-- retention so an old browser cursor can detect missing events.
CREATE TABLE execution_streams (
 task_id uuid PRIMARY KEY REFERENCES tasks(id) ON DELETE CASCADE,
 head bigint NOT NULL DEFAULT 0,
 last_attempt uuid,
 last_batch integer NOT NULL DEFAULT 0,
 last_digest bytea
);
CREATE TABLE execution_events (
 task_id uuid REFERENCES execution_streams(task_id) ON DELETE CASCADE,
 seq bigint NOT NULL,
 ordinal integer NOT NULL,
 observed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 body jsonb NOT NULL CHECK(jsonb_typeof(body)='object' AND octet_length(body::text)<=8192),
 PRIMARY KEY(task_id,seq)
);
CREATE INDEX execution_retention ON execution_events(observed_at);

CREATE FUNCTION append_execution(p_task uuid, p_ordinal integer, entries jsonb)
RETURNS void LANGUAGE plpgsql AS $$
DECLARE high bigint;
BEGIN
 UPDATE execution_streams SET head=head+jsonb_array_length(entries)
 WHERE task_id=p_task RETURNING head INTO high;
 IF NOT FOUND THEN RETURN; END IF;
 INSERT INTO execution_events(task_id,seq,ordinal,body)
 SELECT p_task, high-jsonb_array_length(entries)+idx,p_ordinal,item
 FROM jsonb_array_elements(entries) WITH ORDINALITY AS e(item,idx);
 IF high>256 THEN
   DELETE FROM execution_events WHERE task_id=p_task AND seq<=high-256;
 END IF;
END $$;

-- Lifecycle events come only from database transitions. Record them in
-- the same transaction as claim, cancellation, recovery or completion.
CREATE FUNCTION execution_state_event() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP='INSERT' THEN
   IF NOT EXISTS (SELECT FROM jobs WHERE id=NEW.job_id AND project_sha256<>'' AND adapter<>'grid.cpu.v1') THEN RETURN NULL; END IF;
   INSERT INTO execution_streams(task_id) VALUES (NEW.id);
 ELSIF NEW.state=OLD.state OR NOT EXISTS(SELECT FROM execution_streams WHERE task_id=NEW.id) THEN
   RETURN NULL;
 END IF;
 PERFORM append_execution(NEW.id,NEW.attempts,jsonb_build_array(jsonb_build_object('kind','state','state',NEW.state,'worker',NEW.worker_id)));
 RETURN NULL;
END $$;
CREATE TRIGGER execution_state_changed AFTER INSERT OR UPDATE OF state ON tasks
 FOR EACH ROW EXECUTE FUNCTION execution_state_event();

CREATE FUNCTION execution_attempt_event() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS(SELECT FROM execution_streams WHERE task_id=NEW.task_id) THEN RETURN NULL; END IF;
 IF NEW.video_percent IS DISTINCT FROM OLD.video_percent AND NEW.video_percent IS NOT NULL THEN
   PERFORM append_execution(NEW.task_id,NEW.ordinal,jsonb_build_array(jsonb_build_object('kind','progress','percent',NEW.video_percent)));
 END IF;
 IF NEW.outcome IS DISTINCT FROM OLD.outcome AND NEW.outcome IN ('expired','permanent','retryable','aborted') THEN
   PERFORM append_execution(NEW.task_id,NEW.ordinal,jsonb_build_array(jsonb_build_object('kind','failure','classification',coalesce(NEW.failure_class,NEW.outcome),'outcome',NEW.outcome)));
 END IF;
 RETURN NULL;
END $$;
CREATE TRIGGER execution_attempt_changed AFTER UPDATE OF video_percent,outcome ON task_attempts
 FOR EACH ROW EXECUTE FUNCTION execution_attempt_event();

-- Existing jobs begin with their actual current state, without invented history.
INSERT INTO execution_streams(task_id,head)
 SELECT t.id,1 FROM tasks t JOIN jobs j ON j.id=t.job_id
 WHERE j.project_sha256<>'' AND j.adapter<>'grid.cpu.v1';
INSERT INTO execution_events(task_id,seq,ordinal,body)
 SELECT t.id,1,t.attempts,jsonb_build_object('kind','state','state',t.state,'worker',t.worker_id)
 FROM tasks t JOIN execution_streams s ON s.task_id=t.id;
