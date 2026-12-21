-- Graph identity remains immutable under the trigger from migration 034.
DO $$
DECLARE constraint_name text;
BEGIN
 SELECT conname INTO STRICT constraint_name FROM pg_constraint
 WHERE conrelid='jobs'::regclass AND contype='c' AND pg_get_constraintdef(oid) LIKE '%application_kind%';
 EXECUTE format('ALTER TABLE jobs DROP CONSTRAINT %I', constraint_name);
END $$;
ALTER TABLE jobs ADD CONSTRAINT jobs_application_kind_check CHECK(
 application_kind='' OR (application_kind='grid.sum.v1' AND adapter='dataset.predefined.v1')
 OR (application_kind='grid.video-segments.v1' AND adapter='grid.video.v1'));

CREATE OR REPLACE FUNCTION guard_graph_node() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE media boolean;
BEGIN
 SELECT application_kind='grid.video-segments.v1' INTO media FROM jobs WHERE id=OLD.job_id;
 IF NEW.dag_parents IS DISTINCT FROM OLD.dag_parents OR
    NEW.node_attempts IS DISTINCT FROM OLD.node_attempts OR
    NEW.input_ordinal IS DISTINCT FROM OLD.input_ordinal OR
    (NEW.state='leased' AND (NEW.attempts>OLD.node_attempts OR
       NOT grid_ready(OLD.job_id, OLD.dag_parents) OR
       (NOT media AND cardinality(OLD.dag_parents)>0 AND NOT (NEW.input_manifest ?& ARRAY['content','expected','sha256'])))) OR
    ((NEW.state='retrying' OR NEW.state='leased') AND OLD.attempts>=OLD.node_attempts) OR
    ((NEW.input_manifest IS DISTINCT FROM OLD.input_manifest OR NEW.input_bytes IS DISTINCT FROM OLD.input_bytes)
     AND NOT (NOT media AND cardinality(OLD.dag_parents)>0 AND OLD.state='pending' AND NEW.state='leased'))
 THEN
   RAISE EXCEPTION 'invalid graph transition';
 END IF;
 RETURN NEW;
END $$;
