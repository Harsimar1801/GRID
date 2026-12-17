CREATE TABLE workload_reviews (
 id uuid PRIMARY KEY,
 category text NOT NULL CHECK(category IN ('python','native','java','video','scientific','build')),
 worker_id text NOT NULL,
 fingerprint bytea NOT NULL,
 digest text NOT NULL CHECK(digest ~ '^[a-f0-9]{64}$'),
 status text NOT NULL CHECK(status IN ('pending','approved','rejected','revoked','retired')),
 requested timestamptz NOT NULL DEFAULT clock_timestamp(),
 decided timestamptz,
 revoked timestamptz,
 payload bytea CHECK(octet_length(payload)<=131072)
);
CREATE UNIQUE INDEX review_slot ON workload_reviews(category) WHERE status IN ('pending','approved');
CREATE UNIQUE INDEX retired_policy ON workload_reviews(digest) WHERE status='retired';
CREATE INDEX review_history ON workload_reviews(requested DESC);
