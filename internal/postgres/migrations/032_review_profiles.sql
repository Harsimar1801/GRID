-- Extra controller pins cannot override a provisioned host profile.
CREATE TABLE reviewed_runtime_profiles (
 kind text PRIMARY KEY,
 image_id text NOT NULL CHECK(image_id ~ '^sha256:[a-f0-9]{64}$'),
 approved_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
