-- NULL = independent legacy task, {} = application source. Edges reference
-- the existing unique (job_id,input_ordinal) index, never a foreign job.
ALTER TABLE jobs ADD COLUMN application_kind text NOT NULL DEFAULT ''
 CHECK(application_kind='' OR (application_kind='grid.sum.v1' AND adapter='dataset.predefined.v1'));
ALTER TABLE tasks ADD COLUMN dag_parents integer[],
 ADD COLUMN node_attempts integer CHECK(node_attempts BETWEEN 1 AND 10),
 ADD CHECK ((dag_parents IS NULL AND node_attempts IS NULL) OR
  (dag_parents IS NOT NULL AND input_ordinal IS NOT NULL AND node_attempts IS NOT NULL
   AND cardinality(dag_parents)<=16 AND array_position(dag_parents,NULL) IS NULL
   AND 0<=ALL(dag_parents) AND input_ordinal>ALL(dag_parents)));

CREATE FUNCTION grid_ready(parent_id uuid, deps integer[]) RETURNS boolean
 LANGUAGE sql STABLE AS $$
 SELECT CASE WHEN coalesce(cardinality(deps),0)=0 THEN true ELSE
 (SELECT count(*) FROM tasks WHERE job_id=parent_id AND input_ordinal=ANY(deps)
  AND state='completed')=cardinality(deps) END
$$;

CREATE FUNCTION guard_application_kind() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 RAISE EXCEPTION 'immutable application kind';
END $$;
CREATE TRIGGER application_kind_guard BEFORE UPDATE OF application_kind ON jobs
 FOR EACH ROW WHEN (NEW.application_kind IS DISTINCT FROM OLD.application_kind)
 EXECUTE FUNCTION guard_application_kind();

CREATE FUNCTION guard_graph_node() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.dag_parents IS DISTINCT FROM OLD.dag_parents OR
    NEW.node_attempts IS DISTINCT FROM OLD.node_attempts OR
    NEW.input_ordinal IS DISTINCT FROM OLD.input_ordinal OR
    (NEW.state='leased' AND (NEW.attempts>OLD.node_attempts OR
       NOT grid_ready(OLD.job_id, OLD.dag_parents) OR
       (cardinality(OLD.dag_parents)>0 AND NOT (NEW.input_manifest ?& ARRAY['content','expected','sha256'])))) OR
    (NEW.state='retrying' AND NEW.attempts>=OLD.node_attempts) OR
    ((NEW.input_manifest IS DISTINCT FROM OLD.input_manifest OR NEW.input_bytes IS DISTINCT FROM OLD.input_bytes)
     AND NOT (cardinality(OLD.dag_parents)>0 AND OLD.state='pending' AND NEW.state='leased'))
 THEN RAISE EXCEPTION 'invalid graph transition';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER graph_guard BEFORE UPDATE ON tasks FOR EACH ROW
 WHEN (OLD.dag_parents IS NOT NULL OR NEW.dag_parents IS NOT NULL)
 EXECUTE FUNCTION guard_graph_node();
