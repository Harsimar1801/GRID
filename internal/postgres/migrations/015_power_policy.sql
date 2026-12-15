CREATE OR REPLACE VIEW worker_health AS
 WITH observed AS (
 SELECT w.id, w.unregistered_at IS NOT NULL AS departed, w.draining,
 w.hardware_profile->>'power_participation' AS power,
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
 WHEN power='POWER_PARTICIPATION_PAUSED' THEN 'participation_paused'
 WHEN power IN ('POWER_PARTICIPATION_DRAINING','POWER_PARTICIPATION_RESTRICTED') THEN 'power_policy'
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
 WHEN 'participation_paused' THEN 'DRAINING'
 WHEN 'power_policy' THEN 'DRAINING'
 WHEN 'heartbeat_delayed' THEN 'DEGRADED'
 WHEN 'telemetry_expired' THEN 'DEGRADED'
 WHEN 'task_assigned' THEN 'BUSY'
 ELSE 'ONLINE' END AS health FROM reasons;

-- Migration 011 declares a multi-column check without a name.
DO $$
DECLARE old_check text;
BEGIN
 SELECT c.conname INTO STRICT old_check
 FROM pg_constraint c JOIN pg_attribute a
   ON a.attrelid=c.conrelid AND a.attnum=ANY(c.conkey)
 WHERE c.conrelid='task_attempts'::regclass AND c.contype='c' AND a.attname='failure_class';
 EXECUTE format('ALTER TABLE task_attempts DROP CONSTRAINT %I',old_check);
END $$;
ALTER TABLE task_attempts ADD CHECK(failure_class IS NULL OR
 (outcome IS NOT DISTINCT FROM 'retryable' AND failure_class IN ('timeout','runtime','transfer','power_policy')) OR
 (outcome IS NOT DISTINCT FROM 'permanent' AND failure_class IN ('invalid_input','resource_limit')));

