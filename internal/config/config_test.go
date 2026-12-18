package config

import (
	"log/slog"
	"os"
	"testing"
)

func TestLocalSettingsStayOutOfChildEnvironment(t *testing.T) {
	t.Chdir(t.TempDir())
	defer slog.SetDefault(slog.Default())
	t.Setenv("GRID_PARTICIPATE", "false")
	t.Setenv("GRID_LOG_LEVEL", "")
	const key = "GRID_TEST_UNRELATED_CHILD_ENV_67457"
	if err := os.WriteFile(".env", []byte("GRID_PARTICIPATE=true\n"+key+"=fixture\n"), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := Load("worker")
	if err != nil || c.Participate {
		t.Fatal("environment override", err)
	}
	if _, ok := os.LookupEnv(key); ok {
		t.Fatal("unrelated setting exported")
	}
}

func TestStorageTransport(t *testing.T) {
	values := map[string]string{"GRID_OBJECT_ACCESS": "test", "GRID_OBJECT_SECRET": "test", "GRID_OBJECT_BUCKET": "grid"}
	for _, tc := range []struct {
		addr, tls string
		ok        bool
	}{
		{"localhost:9000", "false", true}, {"127.0.0.1:9000", "false", true}, {"[::1]:9000", "false", true},
		{"storage.example:9000", "false", false}, {"192.0.2.1:9000", "false", false}, {"storage.example:9000", "true", true},
	} {
		values["GRID_OBJECT_ADDR"] = tc.addr
		values["GRID_OBJECT_TLS"] = tc.tls
		_, err := readObjects(func(key string) string { return values[key] })
		if (err == nil) != tc.ok {
			t.Error(tc.addr, tc.tls, err)
		}
	}
}

func TestWorkerOptInAndBounds(t *testing.T) {
	env := map[string]string{"GRID_RPC_ADDR": "127.0.0.1:55051", "GRID_TOKEN": "0123456789abcdef", "GRID_WORKER_ID": "pc-2", "GRID_CPU_SLOTS": "1", "GRID_MEMORY_MIB": "128", "GRID_OBJECT_ACCESS": "key", "GRID_OBJECT_SECRET": "secret", "GRID_OBJECT_ADDR": "localhost:9000", "GRID_OBJECT_BUCKET": "grid", "GRID_OBJECT_TLS": "false"}
	get := func(k string) string { return env[k] }
	if c, err := read("worker", get); err != nil || c.Participate {
		t.Fatal("worker opted in implicitly", err)
	}
	env["GRID_PARTICIPATE"] = "true"
	env["GRID_EXECUTION_TIMEOUT"] = "0s"
	if _, err := read("worker", get); err == nil {
		t.Fatal("accepted zero timeout")
	}
	delete(env, "GRID_EXECUTION_TIMEOUT")
	if _, err := read("worker", get); err != nil {
		t.Fatal(err)
	}
	env["GRID_CPU_SLOTS"] = "4"
	env["GRID_MAX_CONCURRENT_TASKS"] = "3"
	delete(env, "GRID_OBJECT_ADDR")
	if c, err := read("worker", get); err != nil || !c.Participate || c.Offer.CPU != 4 || c.MaxConcurrentTasks != 3 {
		t.Fatal("worker limits without object storage", err)
	}
	if c, err := read("worker", get); err != nil || c.Token != "" {
		t.Fatal("operator token loaded for worker")
	}
	for k, v := range map[string]string{"GRID_CPU_SLOTS": "0", "GRID_MEMORY_MIB": "4294967424", "GRID_MAX_CONCURRENT_TASKS": "-1", "GRID_PARTICIPATE": "yes", "GRID_WORKER_ID": "../secret"} {
		old := env[k]
		env[k] = v
		if _, err := read("worker", get); err == nil {
			t.Error(k)
		}
		env[k] = old
	}
}

func TestPowerConfig(t *testing.T) {
	settings := map[string]string{"GRID_CHARGING_ONLY": "true", "GRID_MIN_BATTERY_PERCENT": "15", "GRID_BATTERY_DRAIN_PERCENT": "25", "GRID_WORKER_PAUSE_FILE": "pause"}
	get := func(key string) string { return settings[key] }
	p, err := readPower(get)
	if err != nil || !p.ChargingOnly || p.MinPercent != 15 || p.DrainPercent != 25 || p.PauseFile != "pause" {
		t.Fatal(p, err)
	}
	settings["GRID_BATTERY_DRAIN_PERCENT"] = "10"
	if _, err = readPower(get); err == nil {
		t.Fatal("accepted drain below hard stop")
	}
}

func TestWorkerEndpointScope(t *testing.T) {
	for addr, want := range map[string]bool{"203.0.113.1:55051": false, "host.example:55051": false, "0.0.0.0:55051": false, "100.76.1.3:55051": true, "192.168.1.2:55051": true, "localhost:55051": true} {
		_, err := WorkerSettings(map[string]string{"GRID_PARTICIPATE": "true", "GRID_CPU_SLOTS": "1", "GRID_MEMORY_MIB": "256", "GRID_RPC_ADDR": addr})
		if (err == nil) != want {
			t.Error(addr, err)
		}
	}
}
