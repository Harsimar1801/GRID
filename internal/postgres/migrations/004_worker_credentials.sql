CREATE TABLE worker_credentials (
 worker_id text PRIMARY KEY,
 fingerprint bytea UNIQUE NOT NULL CHECK (octet_length(fingerprint)=32),
 enroll_before timestamptz NOT NULL,
 enrolled_at timestamptz,
 revoked_at timestamptz
);

-- Registration sessions issued before certificate binding are obsolete.
-- Outstanding task leases retain their own deadline and recovery path.
UPDATE workers SET unregistered_at=clock_timestamp() WHERE unregistered_at IS NULL;
ALTER TABLE workers ADD COLUMN heartbeat_at timestamptz;
