-- Capability inventory belongs to the current worker registration.
ALTER TABLE workers ADD COLUMN runtime_capabilities jsonb,
 ADD COLUMN runtime_observed_at timestamptz,
 ADD CHECK ((runtime_capabilities IS NULL AND runtime_observed_at IS NULL)
  OR (runtime_capabilities IS NOT NULL AND runtime_observed_at IS NOT NULL
   AND jsonb_typeof(runtime_capabilities)='object'
   AND octet_length(runtime_capabilities::text)<=8192));
