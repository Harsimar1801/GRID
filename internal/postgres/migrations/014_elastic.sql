-- These are pending queue preferences, independent of leases and attempts.
CREATE TABLE pending_routes (
 task_id uuid PRIMARY KEY REFERENCES tasks(id) ON DELETE CASCADE,
 worker_id text NOT NULL REFERENCES workers(id),
 planned_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE FUNCTION discard_pending_route() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 DELETE FROM pending_routes WHERE task_id=OLD.id;
 RETURN NULL;
END $$;
CREATE TRIGGER discard_route AFTER UPDATE OF state ON tasks FOR EACH ROW
 WHEN (OLD.state='pending' AND NEW.state<>'pending') EXECUTE FUNCTION discard_pending_route();

-- A symmetric pair prevents both bouncing back and draining a peer in a burst.
CREATE TABLE balance_cooldowns (
 job_id uuid NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
 a text COLLATE "C" NOT NULL,
 b text COLLATE "C" NOT NULL,
 changed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(job_id,a,b), CHECK(a<b)
);
CREATE FUNCTION clear_balance_pairs() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 DELETE FROM balance_cooldowns WHERE job_id=NEW.id;
 RETURN NULL;
END $$;
-- An upgrade from 001 adds the cancelled enum label in this same transaction.
CREATE TRIGGER clear_pairs AFTER UPDATE OF state ON jobs FOR EACH ROW
 WHEN (NEW.state::text IN ('succeeded','failed','cancelled')) EXECUTE FUNCTION clear_balance_pairs();

ALTER TABLE cluster ADD COLUMN pressure_cpu integer NOT NULL DEFAULT 95 CHECK(pressure_cpu BETWEEN 1 AND 100),
 ADD COLUMN pressure_hold interval NOT NULL DEFAULT interval '5 seconds',
 ADD COLUMN elastic_enabled boolean NOT NULL DEFAULT true;
ALTER TABLE workers ADD COLUMN pressure_until timestamptz;

CREATE FUNCTION capacity_exhausted(p jsonb,cpu integer) RETURNS boolean LANGUAGE sql IMMUTABLE AS $$
 SELECT coalesce((p->>'cpu_utilization_percent')::float8,0)>=cpu
 OR coalesce((p->>'logical_cores')::float8,1)*(1-coalesce((p->>'cpu_utilization_percent')::float8,0)/100)<0.1
 OR coalesce((p->>'ram_available_bytes')::float8,67108864)<67108864
 OR coalesce((p->'limits'->>'memory_mib')::integer,64)<64
 OR coalesce((p->'limits'->>'cpu_slots')::integer,1)<1
 OR coalesce((p->'limits'->>'concurrent_tasks')::integer,1)<1
$$;
CREATE FUNCTION observe_pressure() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE c cluster%ROWTYPE;
BEGIN
 SELECT * INTO c FROM cluster WHERE id=NEW.cluster_id;
 IF c.elastic_enabled AND capacity_exhausted(NEW.hardware_profile,c.pressure_cpu) THEN
  NEW.pressure_until:=clock_timestamp()+c.pressure_hold;
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER hold_pressure BEFORE UPDATE OF hardware_profile ON workers
 FOR EACH ROW EXECUTE FUNCTION observe_pressure();
CREATE VIEW worker_pressure AS
 SELECT w.id,c.elastic_enabled AND (
 coalesce(w.pressure_until>statement_timestamp(),false) OR
 (coalesce(w.telemetry_received_at+c.telemetry_ttl>statement_timestamp(),false)
 AND capacity_exhausted(w.hardware_profile,c.pressure_cpu))) AS overloaded
 FROM workers w JOIN cluster c ON w.cluster_id=c.id;
