ALTER TABLE jobs DROP CONSTRAINT jobs_application_kind_check;
ALTER TABLE jobs ADD CONSTRAINT jobs_application_kind_check CHECK(
 application_kind='' OR (application_kind='grid.sum.v1' AND adapter='dataset.predefined.v1')
 OR (application_kind='grid.video-segments.v1' AND adapter='grid.video.v1')
 OR (application_kind='grid.native-units.v1' AND adapter IN ('grid.c.v1','grid.cpp.v1'))
 OR (application_kind='grid.render-frames.v1' AND adapter='grid.render.v1')
 OR (application_kind='grid.science-shards.v1' AND adapter='grid.scientific.v1')
 OR (application_kind='grid.project-parallel.v1' AND adapter IN ('grid.c.v1','grid.cpp.v1','grid.java.v1','grid.python.v1')));
ALTER TABLE jobs DROP CONSTRAINT jobs_runtime_check;
ALTER TABLE jobs ADD CONSTRAINT jobs_runtime_check CHECK (
 (adapter='dataset.lines.v1' AND dataset_id IS NULL AND operation_config IS NULL AND project_sha256='')
 OR (operation_config IS NOT NULL AND octet_length(operation_config) BETWEEN 1 AND 8192 AND (
   (dataset_id IS NOT NULL AND application_kind<>'grid.project-parallel.v1' AND
    ((adapter='dataset.predefined.v1' AND project_sha256='')
    OR (adapter IN ('grid.cpu.v1','grid.python.v1') AND project_sha256 ~ '^[0-9a-f]{64}$')))
   OR (dataset_id IS NULL AND NOT batch_checkpoints AND
    (adapter IN ('grid.c.v1','grid.cpp.v1','grid.java.v1','grid.build.v1','grid.video.v1','grid.scientific.v1','grid.render.v1')
     OR (adapter='grid.python.v1' AND application_kind='grid.project-parallel.v1'))
    AND project_sha256 ~ '^[0-9a-f]{64}$')
 )));
