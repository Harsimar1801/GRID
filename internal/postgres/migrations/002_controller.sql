-- Exactly one cluster per database schema. Its UUID survives controller restarts.
CREATE TABLE cluster (
 singleton boolean PRIMARY KEY DEFAULT true CHECK(singleton),
 id uuid UNIQUE NOT NULL DEFAULT gen_random_uuid(),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
INSERT INTO cluster DEFAULT VALUES;

CREATE TABLE workers (
 id text PRIMARY KEY CHECK (id ~ '^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$'),
 cluster_id uuid NOT NULL REFERENCES cluster(id),
 session_id uuid NOT NULL DEFAULT gen_random_uuid(),
 cpu_slots integer CHECK(cpu_slots = 1),
 memory_mib integer CHECK(memory_mib BETWEEN 64 AND 4096),
 registered_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 last_seen timestamptz NOT NULL DEFAULT clock_timestamp(),
 unregistered_at timestamptz,
 CHECK (unregistered_at IS NOT NULL OR (cpu_slots IS NOT NULL AND memory_mib IS NOT NULL))
);

-- Preserve live v1 leases without inventing participation or resource limits.
INSERT INTO workers(id,cluster_id,registered_at,last_seen,unregistered_at)
 SELECT t.worker_id,c.id,t.updated_at,t.updated_at,clock_timestamp()
 FROM tasks t CROSS JOIN cluster c WHERE t.worker_id IS NOT NULL;
ALTER TABLE tasks ADD CONSTRAINT tasks_worker_fk FOREIGN KEY(worker_id) REFERENCES workers(id);

ALTER TYPE execution_state ADD VALUE 'cancelled';

-- Read the new label as text so this migration can run inside the same
-- transaction that extends the enum.
CREATE OR REPLACE FUNCTION guard_transition() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT (
    (OLD.state='queued' AND (NEW.state::text IN ('running','cancelled') OR
        (TG_TABLE_NAME='tasks' AND NEW.state='failed'))) OR
    (OLD.state='running' AND (NEW.state::text IN ('succeeded','failed','cancelled') OR
        (TG_TABLE_NAME='tasks' AND NEW.state='queued')))
 ) THEN
  RAISE EXCEPTION 'invalid % transition % -> %', TG_TABLE_NAME, OLD.state, NEW.state;
 END IF;
 NEW.updated_at := clock_timestamp();
 RETURN NEW;
END $$;
