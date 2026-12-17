ALTER TABLE jobs
 DROP CONSTRAINT jobs_runtime_check,
 ADD CONSTRAINT jobs_runtime_check CHECK (
 (adapter='dataset.lines.v1' AND dataset_id IS NULL AND operation_config IS NULL AND project_sha256='')
 OR (dataset_id IS NOT NULL AND operation_config IS NOT NULL AND octet_length(operation_config) BETWEEN 1 AND 8192
 AND ((adapter='dataset.predefined.v1' AND project_sha256='')
 OR (adapter IN ('grid.cpu.v1','grid.python.v1') AND project_sha256 ~ '^[0-9a-f]{64}$'))));
