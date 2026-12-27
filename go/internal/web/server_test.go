package web

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"zonewiki/internal/wiki/wikitest"
)

// A socket's peer has no address: it is the reverse proxy, so its
// X-Forwarded-For names the client, whatever trusted-proxies holds (a wiki
// moved from a port to a socket keeps the proxy's old address there).
func TestClientKeyOnSocket(t *testing.T) {
	wk, _ := wikitest.ConfigWiki(t, "")
	OnSocket = true
	t.Cleanup(func() { OnSocket = false })
	for _, c := range []struct{ forwarded, want string }{
		{"203.0.113.9", "203.0.113.9"},
		{"6.6.6.6, 203.0.113.9", "203.0.113.9"},
		{"", "127.0.0.1"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = "@"
		if c.forwarded != "" {
			r.Header.Set("X-Forwarded-For", c.forwarded)
		}
		if got := web(wk).clientKey(r); got != c.want {
			t.Errorf("%v: %q", c, got)
		}
	}
	wk, _ = wikitest.ConfigWiki(t, "trusted-proxies = 172.17.0.1\n")
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "@"
	r.Header.Set("X-Forwarded-For", "203.0.113.9")
	if got := web(wk).clientKey(r); got != "203.0.113.9" {
		t.Errorf("trusted-proxies without localhost: %q", got)
	}
	// The setting still says which entries before the last are proxies too.
	r.Header.Set("X-Forwarded-For", "6.6.6.6, 203.0.113.9, 172.17.0.1")
	if got := web(wk).clientKey(r); got != "203.0.113.9" {
		t.Errorf("a proxy in front of the proxy: %q", got)
	}
}

// A Zonewiki that no request reached since its start (one started for the
// morning's mail, or by a health check) waits a minute to sleep again, not
// ZONE_IDLE_EXIT; a health check isn't a request, and the minute counts
// anew from when the morning's mails are out.
func TestAZonewikiNobodyAskedSleepsSoon(t *testing.T) {
	wk, _ := wikitest.ConfigWiki(t, "")
	at := wikitest.Clock(t, wk, time.Unix(3_000_000, 0))
	idle.asked.Store(false)
	idle.last.Store(at.UnixNano()) // the start
	t.Cleanup(func() { idle.asked.Store(false) })
	h := web(wk).countRequests(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	ask := func(path string) { h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", path, nil)) }
	const setting = 15 * time.Minute
	if idleAfter(setting) != time.Minute || idleAfter(2*time.Second) != 2*time.Second {
		t.Fatalf("nobody asked: %s, %s", idleAfter(setting), idleAfter(2*time.Second))
	}
	ask("/api/health")
	*at = at.Add(59 * time.Second)
	if web(wk).idleLongEnough(idleAfter(setting)) {
		t.Error("idle before its minute is over")
	}
	*at = at.Add(time.Second)
	if !web(wk).idleLongEnough(idleAfter(setting)) {
		t.Error("not idle a minute after a start nobody asked for")
	}
	// While the morning's mails go out it stays, and its minute counts from
	// their end.
	wk.News.DigestsRunning.Store(true)
	if web(wk).idleLongEnough(idleAfter(setting)) {
		t.Error("idle while the morning's mails go out")
	}
	wk.News.DigestsRunning.Store(false)
	idle.last.Store(at.UnixNano())
	if web(wk).idleLongEnough(idleAfter(setting)) {
		t.Error("idle right after the morning's mails")
	}
	// Someone came: the setting's time from then on.
	ask("/page/main/index")
	*at = at.Add(14 * time.Minute)
	if idleAfter(setting) != setting || web(wk).idleLongEnough(idleAfter(setting)) {
		t.Errorf("after a request: %s", idleAfter(setting))
	}
	*at = at.Add(time.Minute)
	if !web(wk).idleLongEnough(idleAfter(setting)) {
		t.Error("not idle 15 minutes after the request")
	}
}

// The server main makes hears of the morning's mails: when a run looked
// into someone, the idle exit counts from that moment as from a request.
func TestTheServerHearsOfTheMorningsMail(t *testing.T) {
	wk, _ := wikitest.ConfigWiki(t, "")
	at := wikitest.Clock(t, wk, time.Unix(4_000_000, 0))
	was := idle.last.Load()
	t.Cleanup(func() { idle.last.Store(was) })
	if wk.News.DigestsSent != nil {
		t.Fatal("a wiki no server was made for tells someone of its mails")
	}
	New(wk)
	*at = at.Add(time.Minute)
	wk.News.DigestsSent()
	if got := idle.last.Load(); got != at.UnixNano() {
		t.Errorf("the idle exit counts from %s, want %s", time.Unix(0, got), *at)
	}
}

// Zonewiki is idle long enough to exit when nothing was asked for that long,
// nothing runs, and no throttle remembers a wrong try; the healthcheck is
// no request.
func TestIdleLongEnough(t *testing.T) {
	wk, _ := wikitest.ConfigWiki(t, "")
	sv := web(wk) // its throttles are the server's: one for the whole test
	at := wikitest.Clock(t, wk, time.Unix(2_000_000, 0))
	h := sv.countRequests(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if idle.busy.Load() != 1 && r.URL.Path != "/api/health" {
			t.Errorf("%s: %d requests counted while it runs", r.URL.Path, idle.busy.Load())
		}
	}))
	ask := func(path string) { h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", path, nil)) }
	const after = 15 * time.Minute
	ask("/page/main/index")
	if sv.idleLongEnough(after) {
		t.Error("idle right after a request")
	}
	*at = at.Add(14 * time.Minute)
	ask("/api/health")
	*at = at.Add(time.Minute)
	if !sv.idleLongEnough(after) {
		t.Error("not idle 15 minutes after the last request, with a healthcheck between")
	}
	idle.busy.Add(1)
	if sv.idleLongEnough(after) {
		t.Error("idle while a request runs")
	}
	idle.busy.Add(-1)
	sv.loginThrottle.Failed(wk.Store, "203.0.113.9", "alice")
	*at = at.Add(23 * time.Hour)
	if sv.idleLongEnough(after) {
		t.Error("idle while the throttle remembers a wrong password")
	}
	*at = at.Add(2 * time.Hour)
	if !sv.idleLongEnough(after) {
		t.Error("not idle a day after the wrong password")
	}
	sv.loginThrottle.Failed(wk.Store, "203.0.113.9", "alice")
	sv.loginThrottle.Succeeded("203.0.113.9", "alice")
	*at = at.Add(after)
	if !sv.idleLongEnough(after) {
		t.Error("not idle after the right password cleared the account")
	}
	// Nor while the repository is packed: a join stopped halfway starts anew.
	wikitest.OnDiskOnly(t, "git's packing of its repository")
	setPacking := func(on bool) {
		wk.Store.Packing.Lock()
		wk.Store.Packing.Running = on
		wk.Store.Packing.Unlock()
	}
	setPacking(true)
	t.Cleanup(func() { setPacking(false) })
	if sv.idleLongEnough(after) {
		t.Error("idle while the repository is packed")
	}
	setPacking(false)
	if !sv.idleLongEnough(after) {
		t.Error("not idle after the pack ended")
	}
}

// The line at start says where to open Zonewiki: base-url, else localhost at
// its port; nothing on a socket or behind compose's port mapping.
func TestOpenURL(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	if got := web(wk).openURL(ln, ""); got != "http://localhost:"+port {
		t.Errorf("%q", got)
	}
	if got := web(wk).openURL(ln, "https://wiki.example.org"); got != "https://wiki.example.org" {
		t.Errorf("base-url: %q", got)
	}
	wk.Store.Cfg.PortMapped = true
	if got := web(wk).openURL(ln, ""); got != "" {
		t.Errorf("behind compose: %q", got)
	}
	wk.Store.Cfg.PortMapped = false
	sock, err := net.Listen("unix", filepath.Join(t.TempDir(), "z.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer sock.Close()
	if got := web(wk).openURL(sock, ""); got != "" {
		t.Errorf("a socket: %q", got)
	}
	for bind, mapped := range map[string]bool{"": false, "127.0.0.1": true, "0.0.0.0": true} {
		c, err := wk.Store.LoadWiki(func(k string) string { return map[string]string{"ZONE_DATA": wk.Store.Cfg.Data, "ZONE_BIND": bind}[k] })
		if err != nil || c.PortMapped != mapped {
			t.Errorf("ZONE_BIND=%s: %v %v", bind, c, err)
		}
	}
}

// A port another program has: the error says to start Zonewiki on another one.
func TestPortTaken(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	_, err = Listen(ln.Addr().String())
	if err == nil || !strings.Contains(portTaken(err).Error(), "zonewiki --addr :5081") {
		t.Errorf("%v", portTaken(err))
	}
	// AirPlay Receiver is named for 5000 alone, which it has on a Mac.
	if strings.Contains(portTaken(err).Error(), "AirPlay") {
		t.Errorf("AirPlay named for port %s: %v", ln.Addr(), portTaken(err))
	}
	at5000 := &net.OpError{Op: "listen", Net: "tcp", Addr: &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 5000},
		Err: os.NewSyscallError("bind", syscall.EADDRINUSE)}
	if !strings.Contains(portTaken(at5000).Error(), "AirPlay Receiver has 5000") {
		t.Errorf("port 5000: %v", portTaken(at5000))
	}
	if other := os.ErrNotExist; portTaken(other) != other {
		t.Error("another error changed")
	}
}

// Who connected before the idle exit and asks only once it has begun is still
// answered, and the exit doesn't wait on.
func TestTheExitAnswersWhoHasConnected(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ended := make(chan bool)
	l := limitListener(ln, 2)
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "here") })}
	go srv.Serve(l)
	c, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for len(l.sem) < 2 { // until it is accepted, and the next Accept waits
		time.Sleep(time.Millisecond)
	}
	go func() { l.shutDown(srv); close(ended) }()
	for len(l.sem) > 1 { // until the listener is closed, its Accept over
		time.Sleep(time.Millisecond)
	}
	io.WriteString(c, "GET / HTTP/1.1\r\nHost: zone\r\n\r\n")
	r, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		t.Fatalf("not answered: %v", err)
	}
	if body, _ := io.ReadAll(r.Body); string(body) != "here" {
		t.Errorf("answered %q", body)
	}
	<-ended
}
