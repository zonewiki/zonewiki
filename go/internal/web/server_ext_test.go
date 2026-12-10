package web_test

import (
	"testing"
	"zonewiki/internal/web"
)

// --addr: a port alone is localhost's unless ZONE_ALLOW_REMOTE, so a Zonewiki
// started by hand isn't on the network.
func TestListenAddr(t *testing.T) {
	for _, c := range []struct {
		addr   string
		remote bool
		want   string
	}{
		{":5000", false, "127.0.0.1:5000"},
		{":5000", true, ":5000"},
		{":0", false, "127.0.0.1:0"},
		{"0.0.0.0:5000", false, "0.0.0.0:5000"},
		{"[::]:5000", false, "[::]:5000"},
		{"192.168.1.5:5000", false, "192.168.1.5:5000"},
		{"wiki.local:5000", false, "wiki.local:5000"},
		{"127.0.0.1:5001", false, "127.0.0.1:5001"},
		{"127.0.0.1:5001", true, "127.0.0.1:5001"},
		{"[::1]:5000", false, "[::1]:5000"},
		{"localhost:5000", false, "localhost:5000"},
		{"unix:/run/zone.sock", false, "unix:/run/zone.sock"},
		{"fd:3", false, "fd:3"},
		{"nonsense", false, "nonsense"},
	} {
		if got := web.ListenAddr(c.addr, c.remote); got != c.want {
			t.Errorf("%q remote=%v: %q", c.addr, c.remote, got)
		}
	}
}
