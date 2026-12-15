CREATE TABLE result_manifests (
 job_id uuid PRIMARY KEY REFERENCES jobs(id),
 partitions text[] NOT NULL CHECK (cardinality(partitions) BETWEEN 1 AND 256)
);
INSERT INTO result_manifests
 SELECT job_id,array_agg(input_key ORDER BY input_ordinal)
 FROM tasks WHERE input_ordinal IS NOT NULL GROUP BY job_id;

CREATE UNIQUE INDEX one_structured_success ON task_attempts(task_id)
 WHERE structured_result IS NOT NULL;

-- Preserve immutable ended attempts during upgrade.
CREATE TABLE result_receipts (
 attempt_id uuid PRIMARY KEY REFERENCES task_attempts(id),
 digest bytea NOT NULL CHECK (octet_length(digest)=32)
);
INSERT INTO result_receipts SELECT id,sha256(structured_result)
 FROM task_attempts WHERE structured_result IS NOT NULL;

CREATE FUNCTION seal_result() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 INSERT INTO result_receipts VALUES (NEW.id,sha256(NEW.structured_result));
 RETURN NEW;
END $$;
CREATE TRIGGER seal_result AFTER INSERT OR UPDATE ON task_attempts
 FOR EACH ROW WHEN (NEW.structured_result IS NOT NULL) EXECUTE FUNCTION seal_result();
