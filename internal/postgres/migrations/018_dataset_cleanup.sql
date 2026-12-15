-- A staging reservation outlives the maximum upload request by a full
-- transfer window. Failed deletes retain their quota until object cleanup.
ALTER TABLE datasets ADD COLUMN reconcile_after timestamptz;
CREATE INDEX datasets_unpublished ON datasets(created_at,id) WHERE state <> 'ready';
