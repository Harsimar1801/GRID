-- Existing workers and jobs remain dataset-only until a verified poll.
ALTER TABLE workers ADD COLUMN project_sha256 text NOT NULL DEFAULT ''
 CHECK (project_sha256='' OR project_sha256 ~ '^[0-9a-f]{64}$');
ALTER TABLE jobs ADD COLUMN project_sha256 text NOT NULL DEFAULT '',
 DROP CONSTRAINT jobs_check,
 ADD CONSTRAINT jobs_runtime_check CHECK (
 (adapter='dataset.lines.v1' AND dataset_id IS NULL AND operation_config IS NULL AND project_sha256='')
 OR (dataset_id IS NOT NULL AND operation_config IS NOT NULL AND octet_length(operation_config) BETWEEN 1 AND 8192
 AND ((adapter='dataset.predefined.v1' AND project_sha256='')
 OR (adapter='grid.cpu.v1' AND project_sha256 ~ '^[0-9a-f]{64}$'))));

CREATE FUNCTION guard_project_identity() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF (OLD.project_sha256<>'' OR NEW.project_sha256<>'') AND
 (OLD.adapter,OLD.project_sha256,OLD.operation_config,OLD.dataset_id) IS DISTINCT FROM
 (NEW.adapter,NEW.project_sha256,NEW.operation_config,NEW.dataset_id) THEN
  RAISE EXCEPTION 'immutable project identity';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER project_identity BEFORE UPDATE OF adapter,project_sha256,operation_config,dataset_id ON jobs
 FOR EACH ROW EXECUTE FUNCTION guard_project_identity();
