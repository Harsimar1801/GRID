-- Null identifies jobs written before this contract. Their execution rows
-- remain authoritative and can be projected without fabricating planner settings.
-- Retain the same JSON values as the bytea operation config. In particular,
-- a dataset string may contain escaped NUL, which jsonb cannot represent.
ALTER TABLE jobs ADD COLUMN workload_spec json,
 ADD CONSTRAINT workload_spec_shape CHECK (
 workload_spec IS NULL OR (
  json_typeof(workload_spec)='object' AND
  octet_length(workload_spec::text) <= 524288
 ));

CREATE FUNCTION guard_workload_specification() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.workload_spec::text IS DISTINCT FROM OLD.workload_spec::text OR
 (OLD.workload_spec IS NOT NULL AND
  (OLD.adapter,OLD.dataset_id,OLD.operation_config,OLD.project_sha256,OLD.min_cpu,OLD.min_ram_mib,
   OLD.priority,OLD.max_attempts,OLD.retry_seconds,OLD.batch_checkpoints)
  IS DISTINCT FROM
  (NEW.adapter,NEW.dataset_id,NEW.operation_config,NEW.project_sha256,NEW.min_cpu,NEW.min_ram_mib,
   NEW.priority,NEW.max_attempts,NEW.retry_seconds,NEW.batch_checkpoints)) THEN
  RAISE EXCEPTION 'immutable workload specification';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER workload_specification_guard BEFORE UPDATE OF workload_spec,adapter,dataset_id,operation_config,project_sha256,min_cpu,min_ram_mib,
 priority,max_attempts,retry_seconds,batch_checkpoints ON jobs
 FOR EACH ROW EXECUTE FUNCTION guard_workload_specification();
