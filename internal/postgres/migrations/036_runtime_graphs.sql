ALTER TABLE jobs DROP CONSTRAINT jobs_application_kind_check;
ALTER TABLE jobs ADD CONSTRAINT jobs_application_kind_check CHECK(
 application_kind='' OR (application_kind='grid.sum.v1' AND adapter='dataset.predefined.v1')
 OR (application_kind='grid.video-segments.v1' AND adapter='grid.video.v1')
 OR (application_kind='grid.native-units.v1' AND adapter IN ('grid.c.v1','grid.cpp.v1'))
 OR (application_kind='grid.render-frames.v1' AND adapter='grid.render.v1'));
ALTER TABLE jobs DROP CONSTRAINT jobs_runtime_check;
ALTER TABLE jobs ADD CONSTRAINT jobs_runtime_check CHECK (
 (adapter='dataset.lines.v1' AND dataset_id IS NULL AND operation_config IS NULL AND project_sha256='')
 OR (operation_config IS NOT NULL AND octet_length(operation_config) BETWEEN 1 AND 8192 AND (
   (dataset_id IS NOT NULL AND ((adapter='dataset.predefined.v1' AND project_sha256='')
    OR (adapter IN ('grid.cpu.v1','grid.python.v1') AND project_sha256 ~ '^[0-9a-f]{64}$')))
   OR (dataset_id IS NULL AND NOT batch_checkpoints AND adapter IN
    ('grid.c.v1','grid.cpp.v1','grid.java.v1','grid.build.v1','grid.video.v1','grid.scientific.v1','grid.render.v1')
    AND project_sha256 ~ '^[0-9a-f]{64}$')
 )));
CREATE OR REPLACE FUNCTION guard_graph_node() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE inline_join boolean;
BEGIN
 SELECT application_kind='grid.sum.v1' INTO inline_join FROM jobs WHERE id=OLD.job_id;
 IF NEW.dag_parents IS DISTINCT FROM OLD.dag_parents OR
    NEW.node_attempts IS DISTINCT FROM OLD.node_attempts OR
    NEW.input_ordinal IS DISTINCT FROM OLD.input_ordinal OR
    (NEW.state='leased' AND (NEW.attempts>OLD.node_attempts OR
       NOT grid_ready(OLD.job_id, OLD.dag_parents) OR
       (inline_join AND cardinality(OLD.dag_parents)>0 AND NOT (NEW.input_manifest ?& ARRAY['content','expected','sha256'])))) OR
    ((NEW.state='retrying' OR NEW.state='leased') AND OLD.attempts>=OLD.node_attempts) OR
    ((NEW.input_manifest IS DISTINCT FROM OLD.input_manifest OR NEW.input_bytes IS DISTINCT FROM OLD.input_bytes)
     AND NOT (inline_join AND cardinality(OLD.dag_parents)>0 AND OLD.state='pending' AND NEW.state='leased'))
 THEN
   RAISE EXCEPTION 'invalid graph transition';
 END IF;
 RETURN NEW;
END $$;
