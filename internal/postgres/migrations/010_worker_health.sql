ALTER TABLE cluster
 ADD COLUMN heartbeat_seconds integer NOT NULL DEFAULT 10 CHECK(heartbeat_seconds BETWEEN 1 AND 60),
 ADD COLUMN suspect_after integer NOT NULL DEFAULT 3,
 ADD COLUMN offline_after integer NOT NULL DEFAULT 6,
 ADD COLUMN telemetry_ttl interval NOT NULL DEFAULT interval '90 seconds' CHECK(telemetry_ttl > interval '0'),
 ADD CHECK(2<=suspect_after AND suspect_after<offline_after AND offline_after<=60);

ALTER TABLE workers ADD COLUMN draining boolean NOT NULL DEFAULT false,
 ADD COLUMN published_health text;

-- Use a statement-wide database time. Neither a poll nor a resource sample
-- can mask a stalled heartbeat stream. Registration starts the grace period.
CREATE VIEW worker_health AS
 WITH observed AS (
 SELECT w.id, w.unregistered_at IS NOT NULL AS departed, w.draining,
 greatest(0,floor(extract(epoch FROM statement_timestamp()-coalesce(w.heartbeat_at,w.registered_at))
   /c.heartbeat_seconds))::bigint AS missed,
 c.suspect_after,c.offline_after,
 coalesce(w.telemetry_received_at,w.registered_at)+c.telemetry_ttl<=statement_timestamp() AS expired,
 EXISTS(SELECT 1 FROM tasks t WHERE t.worker_id=w.id AND t.state IN ('leased','running')) AS occupied
 FROM workers w JOIN cluster c ON c.id=w.cluster_id
 ), reasons AS (
 SELECT id,missed,expired,CASE
 WHEN departed THEN 'disconnected'
 WHEN missed>=offline_after THEN 'heartbeat_timeout'
 WHEN missed>=suspect_after THEN 'heartbeat_suspected'
 WHEN draining THEN 'drain_requested'
 WHEN missed>=2 THEN 'heartbeat_delayed'
 WHEN expired THEN 'telemetry_expired'
 WHEN occupied THEN 'task_assigned'
 ELSE 'available' END AS reason FROM observed
 )
 SELECT *,CASE reason
 WHEN 'disconnected' THEN 'OFFLINE'
 WHEN 'heartbeat_timeout' THEN 'OFFLINE'
 WHEN 'heartbeat_suspected' THEN 'SUSPECTED'
 WHEN 'drain_requested' THEN 'DRAINING'
 WHEN 'heartbeat_delayed' THEN 'DEGRADED'
 WHEN 'telemetry_expired' THEN 'DEGRADED'
 WHEN 'task_assigned' THEN 'BUSY'
 ELSE 'ONLINE' END AS health FROM reasons;

-- Only the event cursor is cached. Reads and claims use the live view.
CREATE FUNCTION refresh_worker_health(worker_key text) RETURNS void LANGUAGE plpgsql AS $$
DECLARE h record; current_worker workers%ROWTYPE;
BEGIN
 SELECT * INTO current_worker FROM workers WHERE id=worker_key FOR UPDATE;
 SELECT * INTO h FROM worker_health WHERE id=worker_key;
 IF current_worker.published_health IS DISTINCT FROM h.health THEN
   UPDATE workers SET published_health=h.health WHERE id=worker_key;
   PERFORM pg_notify('grid_worker_health',json_build_object(
    'event','worker_health_changed','cluster_id',current_worker.cluster_id,'worker_id',worker_key,
    'previous',current_worker.published_health,'health',h.health,'reason',h.reason,
    'missed_heartbeats',h.missed,'observed_at',statement_timestamp())::text);
 END IF;
END $$;

CREATE FUNCTION publish_worker_health() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 PERFORM refresh_worker_health(NEW.id);
 RETURN NULL;
END $$;

-- Exclude published_health from the trigger to prevent recursion.
CREATE TRIGGER observe_worker_health AFTER INSERT OR UPDATE OF session_id,unregistered_at,
 heartbeat_at,telemetry_received_at,draining,last_assigned_at ON workers
 FOR EACH ROW EXECUTE FUNCTION publish_worker_health();
