package tailnet

import (
	"net"
	"testing"
	"time"
)

func TestOverlayIPv4(t *testing.T) {
	for _, host := range []string{"100.64.0.1", "100.127.255.254"} {
		if !IPv4(host) {
			t.Fatal(host)
		}
	}
	for _, host := range []string{"100.63.255.255", "100.128.0.1", "10.0.0.1", "::ffff:100.64.0.1", "100.64.0.01", "controller.tailnet.ts.net"} {
		if IPv4(host) {
			t.Fatal(host)
		}
	}
}

func TestLocalIPv4RequiresRunningAssignedAddress(t *testing.T) {
	_, network, _ := net.ParseCIDR("100.66.1.1/32")
	addrs := []net.Addr{network}
	for _, test := range []struct{ status, want string }{
		{`{"BackendState":"Running","TailscaleIPs":["fd7a:115c:a1e0::1","100.66.1.1"]}`, "100.66.1.1"},
		{`{"BackendState":"Running","TailscaleIPs":["100.66.1.2"]}`, ""},
		{`{"BackendState":"NeedsLogin","TailscaleIPs":["100.66.1.1"]}`, ""},
		{`{"BackendState":"Running","Peer":{"other":{"TailscaleIPs":["100.66.1.1"]}}}`, ""},
		{`not JSON`, ""},
	} {
		got, err := localIPv4([]byte(test.status), addrs)
		if got != test.want || (err == nil) != (test.want != "") {
			t.Fatalf("%s: got %q, %v", test.status, got, err)
		}
	}
}

func TestLANAndOfflineDialersDoNotRequireTailscale(t *testing.T) {
	for _, endpoint := range []string{"127.0.0.1:55051", "192.168.1.1:55051"} {
		d, err := Dialer(t.Context(), endpoint, time.Second)
		if err != nil || d.LocalAddr != nil || d.Timeout != time.Second {
			t.Fatalf("%s: %+v, %v", endpoint, d, err)
		}
	}
}
