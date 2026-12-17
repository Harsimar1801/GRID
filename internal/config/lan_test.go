package config

import "testing"

func TestLANWorkerBinding(t *testing.T) {
	values := map[string]string{
		"GRID_TOKEN": "0123456789abcdef", "GRID_DATABASE_URL": "postgres://localhost/grid", "GRID_LEASE_SECONDS": "60",
	}
	for _, test := range []struct {
		rpc, lan, http string
		valid          bool
	}{
		{"127.0.0.1:55051", "", "", true},
		{"192.168.0.5:55051", "", "", false},
		{"192.168.0.5:55051", "true", "", true},
		{"172.16.10.10:55051", "true", "", true},
		{"10.1.2.3:55051", "true", "", true},
		{"192.168.0.5:55051", "true", "192.168.0.5:55052", false},
		{"0.0.0.0:55051", "true", "", false},
		{"8.8.8.8:55051", "true", "", false},
		{"[::ffff:192.168.0.5]:55051", "true", "", false},
		{"lan.local:55051", "true", "", false},
		{"127.0.0.1:55051", "true", "", false},
		{"127.0.0.1:55051", "yes", "", false},
	} {
		values["GRID_RPC_ADDR"], values["GRID_LAN_WORKERS"], values["GRID_HTTP_ADDR"] = test.rpc, test.lan, test.http
		c, err := read("controller", func(key string) string { return values[key] })
		if (err == nil) != test.valid || test.valid && c.LANWorkers != (test.lan == "true") {
			t.Errorf("rpc=%s lan=%q http=%q unexpected config error %v", test.rpc, test.lan, test.http, err)
		}
	}
}

func TestTailscaleWorkerBinding(t *testing.T) {
	values := map[string]string{
		"GRID_TOKEN": "0123456789abcdef", "GRID_DATABASE_URL": "postgres://localhost/grid", "GRID_LEASE_SECONDS": "60",
	}
	for _, test := range []struct {
		rpc, lan, overlay, http string
		valid                   bool
	}{
		{"100.64.1.2:55051", "", "true", "", true},
		{"100.64.1.2:55051", "", "", "", false},
		{"100.64.1.2:55051", "true", "true", "", false},
		{"100.64.1.2:55051", "true", "", "", false},
		{"100.64.1.2:55051", "", "true", "100.64.1.2:55052", false},
		{"0.0.0.0:55051", "", "true", "", false},
		{"8.8.8.8:55051", "", "true", "", false},
		{"192.168.1.2:55051", "", "true", "", false},
		{"[::ffff:100.64.1.2]:55051", "", "true", "", false},
		{"worker.tailnet.ts.net:55051", "", "true", "", false},
	} {
		values["GRID_RPC_ADDR"], values["GRID_LAN_WORKERS"], values["GRID_TAILSCALE_WORKERS"], values["GRID_HTTP_ADDR"] = test.rpc, test.lan, test.overlay, test.http
		c, err := read("controller", func(key string) string { return values[key] })
		if (err == nil) != test.valid || test.valid && (!c.RemoteWorkers() || !c.TailscaleWorkers || c.LANWorkers) {
			t.Errorf("%+v: %v", test, err)
		}
	}
}
