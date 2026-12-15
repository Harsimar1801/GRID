ALTER TABLE workers
 ADD COLUMN hardware_profile jsonb,
 ADD COLUMN telemetry_received_at timestamptz,
 ADD CHECK ((hardware_profile IS NULL) = (telemetry_received_at IS NULL));
