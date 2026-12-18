-- Advisory acknowledgement latency only. Reset on every new session.
ALTER TABLE workers ADD COLUMN rpc_rtt_seconds double precision
 CHECK (rpc_rtt_seconds > 0 AND rpc_rtt_seconds <= 5);
