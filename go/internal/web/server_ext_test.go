package web_test

import (
	"net"
	"strconv"
	"testing"
	"zonewiki/internal/web"
	"zonewiki/internal/wiki/wikitest"
)

// --addr: a port alone is localhost's unless ZONE_ALLOW_REMOTE, so a Zonewiki
// started by hand with no login isn't on the network; what is beyond
// loopback counts as reachable (a login first).
func TestListenAddr(t *testing.T) {
	for _, c := range []struct {
		addr   string
		remote bool
		want   string
		beyond bool
	}{
		{":5000", false, "127.0.0.1:5000", false},
		{":5000", true, ":5000", true},
		{":0", false, "127.0.0.1:0", false},
		{"0.0.0.0:5000", false, "0.0.0.0:5000", true},
		{"[::]:5000", false, "[::]:5000", true},
		{"192.168.1.5:5000", false, "192.168.1.5:5000", true},
		{"wiki.local:5000", false, "wiki.local:5000", true},
		{"127.0.0.1:5001", false, "127.0.0.1:5001", false},
		{"127.0.0.1:5001", true, "127.0.0.1:5001", false},
		{"[::1]:5000", false, "[::1]:5000", false},
		{"localhost:5000", false, "localhost:5000", false},
		{"unix:/run/zone.sock", false, "unix:/run/zone.sock", false},
		{"fd:3", false, "fd:3", false},
		{"nonsense", false, "nonsense", false},
	} {
		got := web.ListenAddr(c.addr, c.remote)
		if got != c.want || web.BeyondLoopback(got) != c.beyond {
			t.Errorf("%q remote=%v: %q, beyond loopback %v", c.addr, c.remote, got, web.BeyondLoopback(got))
		}
	}
}

// A TCP socket Zonewiki was handed that listens beyond this machine counts as
// open to the network (a wiki without a login then asks for one first):
// "fd:3" doesn't say where it listens, the socket does. One on loopback,
// and a socket Zonewiki opened itself (--addr says where), don't.
func TestAHandedTCPSocketBeyondLoopback(t *testing.T) {
	wikitest.ConfigWiki(t, "")
	t.Cleanup(func() { web.OnSocket, web.HandedSocket = false, false })
	for _, c := range []struct {
		addr string
		want bool
	}{{"0.0.0.0:0", true}, {"127.0.0.1:0", false}} {
		holder, err := net.Listen("tcp4", c.addr)
		if err != nil {
			t.Fatal(err)
		}
		f, err := holder.(*net.TCPListener).File()
		if err != nil {
			t.Fatal(err)
		}
		web.HandedSocket = false
		if web.HandedBeyondLoopback(holder) {
			t.Errorf("%s, opened by Zonewiki: counted as handed", c.addr)
		}
		ln, err := web.Listen("fd:" + strconv.Itoa(int(f.Fd())))
		if err != nil {
			t.Fatal(err)
		}
		if got := web.HandedBeyondLoopback(ln); got != c.want || web.OnSocket {
			t.Errorf("%s handed: beyond loopback %v, onSocket %v", c.addr, got, web.OnSocket)
		}
		ln.Close()
		f.Close()
		holder.Close()
	}
}
