package config

import (
	"testing"
	"time"
)

func TestHealthConfiguration(t *testing.T) {
	env := map[string]string{"GRID_TOKEN": "0123456789abcdef", "GRID_RPC_ADDR": "127.0.0.1:55051", "GRID_DATABASE_URL": "postgres://localhost/grid", "GRID_LEASE_SECONDS": "30"}
	get := func(key string) string { return env[key] }
	c, err := read("controller", get)
	if err != nil || c.CheckpointRetention != 24*time.Hour || c.Health.Interval != 10*time.Second || c.Health.SuspectAfter != 3 || c.Health.OfflineAfter != 6 {
		t.Fatal(err, c.Health)
	}
	for k, v := range map[string]string{"GRID_CHECKPOINT_RETENTION": "30s", "GRID_HEARTBEAT_INTERVAL": "1.5s", "GRID_HEARTBEAT_SUSPECT_AFTER": "1", "GRID_HEARTBEAT_OFFLINE_AFTER": "3"} {
		env[k] = v
		if _, err := read("controller", get); err == nil {
			t.Fatal("accepted", k)
		}
		delete(env, k)
	}
	env["GRID_HEARTBEAT_INTERVAL"] = "5s"
	env["GRID_HEARTBEAT_SUSPECT_AFTER"] = "2"
	env["GRID_HEARTBEAT_OFFLINE_AFTER"] = "4"
	if c, err := read("controller", get); err != nil || c.Health.Interval != 5*time.Second || c.Health.SuspectAfter != 2 || c.Health.OfflineAfter != 4 {
		t.Fatal(err, c.Health)
	}
}
