CREATE TABLE datasets (
 id uuid PRIMARY KEY,
 name text NOT NULL,
 format text NOT NULL CHECK (format IN ('csv','jsonl','text','images')),
 state text NOT NULL CHECK (state IN ('staging','ready','deleting')),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE TABLE dataset_files (
 id uuid PRIMARY KEY,
 dataset_id uuid NOT NULL REFERENCES datasets(id) ON DELETE CASCADE,
 name text NOT NULL,
 size_bytes bigint NOT NULL CHECK (size_bytes > 0),
 sha256 text NOT NULL CHECK (sha256 ~ '^[0-9a-f]{64}$'),
 UNIQUE (dataset_id, name)
);

CREATE INDEX datasets_ready_id ON datasets(id) WHERE state='ready';
