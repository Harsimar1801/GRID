package config

import (
	"testing"
	"time"
)

func TestControllerValidation(t *testing.T) {
	values := map[string]string{"GRID_RPC_ADDR": "127.0.0.1:55051", "GRID_TOKEN": "0123456789abcdef", "GRID_DATABASE_URL": "postgres://localhost/grid", "GRID_LEASE_SECONDS": "30"}
	get := func(k string) string { return values[k] }
	c, err := read("controller", get)
	if err != nil || c.HTTP != "127.0.0.1:55052" || c.ShutdownTimeout != 12*time.Second {
		t.Fatal("bad defaults", err)
	}
	for _, tc := range [][2]string{
		{"GRID_HTTP_ADDR", "0.0.0.0:8080"}, {"GRID_HTTP_ADDR", values["GRID_RPC_ADDR"]},
		{"GRID_RPC_ADDR", "host:99999"}, {"GRID_RPC_ADDR", "127.0.0.1:0"}, {"GRID_REDIS_ADDR", "host:abc"},
		{"GRID_DATABASE_URL", "postgres://"}, {"GRID_TOKEN", "abcdef1234567890\n"},
		{"GRID_SHUTDOWN_TIMEOUT", "0s"}, {"GRID_SHUTDOWN_TIMEOUT", "2m"}, {"GRID_LEASE_SECONDS", "4"},
		{"GRID_DATASET_MAX_FILE_BYTES", "0"}, {"GRID_DATASET_QUOTA_BYTES", "1"},
		{"GRID_OBJECT_ADDR", "localhost:9000"},
		{"GRID_SCHEDULER_STRATEGY", "invalid"},
		{"GRID_SCHEDULER_WEIGHTS", "0,0,0,0,0,0,0"},
		{"GRID_SCHEDULER_POLL_WINDOW", "0s"},
		{"GRID_ELASTIC_ENABLED", "maybe"},
		{"GRID_OVERLOAD_CPU_PERCENT", "101"},
		{"GRID_REBALANCE_MIN_GAIN", "-20ms"},
		{"GRID_REBALANCE_MIN_PERCENT", "0"},
		{"GRID_REBALANCE_COOLDOWN", "200ms"},
	} {
		k, bad := tc[0], tc[1]
		old := values[k]
		values[k] = bad
		if _, err := read("controller", get); err == nil {
			t.Error("accepted invalid", k)
		}
		values[k] = old
	}
}
