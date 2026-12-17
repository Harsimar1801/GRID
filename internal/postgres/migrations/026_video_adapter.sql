ALTER TABLE jobs
 DROP CONSTRAINT jobs_runtime_check,
 ADD CONSTRAINT jobs_runtime_check CHECK (
 (adapter='dataset.lines.v1' AND dataset_id IS NULL AND operation_config IS NULL AND project_sha256='')
 OR (operation_config IS NOT NULL AND octet_length(operation_config) BETWEEN 1 AND 8192 AND (
   (dataset_id IS NOT NULL AND ((adapter='dataset.predefined.v1' AND project_sha256='')
    OR (adapter IN ('grid.cpu.v1','grid.python.v1') AND project_sha256 ~ '^[0-9a-f]{64}$')))
   OR (dataset_id IS NULL AND NOT batch_checkpoints AND adapter IN ('grid.c.v1','grid.cpp.v1','grid.java.v1','grid.build.v1','grid.video.v1') AND project_sha256 ~ '^[0-9a-f]{64}$')
 )));
ALTER TABLE task_attempts ADD COLUMN video_percent smallint CHECK (video_percent BETWEEN 1 AND 99);
