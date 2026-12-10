package main

import (
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/web"
	"zonewiki/internal/wiki/wikitest"
)

// The usage text names the commands that commands runs, all of them and
// no other: a command added to one is added to the other. A name with
// dashes (--version) is another spelling of the command without them.
func TestTheUsageNamesEveryCommand(t *testing.T) {
	section := usage[strings.Index(usage, "\nCommands:\n")+len("\nCommands:\n"):]
	section = section[:strings.Index(section, "\n\n")]
	named := map[string]bool{}
	for _, line := range strings.Split(section, "\n") {
		if strings.HasPrefix(line, "  ") && !strings.HasPrefix(line, "   ") {
			named[strings.Fields(line)[0]] = true
		}
	}
	for name := range named {
		if commands[name] == nil {
			t.Errorf("the usage names %s, which commands doesn't run", name)
		}
	}
	for name := range commands {
		if plain := strings.TrimLeft(name, "-"); !named[plain] {
			t.Errorf("commands runs %s, which the usage doesn't name", name)
		} else if plain != name && commands[plain] == nil {
			t.Errorf("%s is no spelling of a command", name)
		}
	}
	if len(named) < 10 {
		t.Errorf("found %d commands in the usage, want the section's every one", len(named))
	}
}

// zonewiki health asks localhost at the port Zonewiki listens on.
func TestHealthURL(t *testing.T) {
	for args, want := range map[string]string{
		"":                 "http://localhost:5080/api/health",
		":8080":            "http://localhost:8080/api/health",
		"127.0.0.1:9000":   "http://localhost:9000/api/health",
		"nonsense":         "http://localhost:5080/api/health",
		"unix:/run/z.sock": "http://localhost/api/health",
	} {
		var a []string
		if args != "" {
			a = []string{args}
		}
		if got := healthURL(a); got != want {
			t.Errorf("%q: %s", args, got)
		}
	}
}

// --addr unix:PATH: Zonewiki answers on a socket anyone who reaches the path may
// connect to, zonewiki health asks over it, and a socket file a killed Zonewiki
// left is replaced, but not one still listened on, nor another file.
func TestListenOnSocket(t *testing.T) {
	wk, _ := wikitest.ConfigWiki(t, "")
	t.Cleanup(func() { web.OnSocket = false })
	path := filepath.Join(t.TempDir(), "zone.sock")
	addr := web.SocketPrefix + path

	// What a killed Zonewiki leaves: the file, and nobody listening.
	dead, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	dead.(*net.UnixListener).SetUnlinkOnClose(false)
	dead.Close()

	ln, err := web.Listen(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if st, err := os.Stat(path); err != nil || st.Mode().Perm() != 0o666 {
		t.Errorf("the socket's mode: %v, %v", st.Mode(), err)
	}
	if got := web.ListenName(ln); got != addr {
		t.Errorf("listenName: %q", got)
	}
	go http.Serve(ln, web.New(wk).NewHandler())
	if code := health(healthClient([]string{addr}), healthURL([]string{addr})); code != 0 {
		t.Errorf("health over the socket: %d", code)
	}
	if _, err := web.Listen(addr); err == nil || !strings.Contains(err.Error(), "listens") {
		t.Errorf("a second Zonewiki on the socket: %v", err)
	}

	file := filepath.Join(t.TempDir(), "notes.md")
	os.WriteFile(file, []byte("text"), 0o600)
	if _, err := web.Listen(web.SocketPrefix + file); err == nil || !strings.Contains(err.Error(), "no socket") {
		t.Errorf("a file in the socket's place: %v", err)
	}
	if text, _ := os.ReadFile(file); string(text) != "text" {
		t.Error("the file in the socket's place was touched")
	}
	if _, err := web.Listen(web.SocketPrefix); err == nil {
		t.Error("unix: without a path")
	}
}

// --addr fd:N: Zonewiki serves on a listening socket it was started with, as
// systemd hands one to a service of a socket unit. A Unix socket's file
// stays when Zonewiki closes its listener: it is the holder's.
func TestListenOnAHandedSocket(t *testing.T) {
	wk, _ := wikitest.ConfigWiki(t, "")
	t.Cleanup(func() { web.OnSocket, web.HandedSocket = false, false })
	path := filepath.Join(t.TempDir(), "zone.sock")
	holder, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close()
	f, err := holder.(*net.UnixListener).File()
	if err != nil {
		t.Fatal(err)
	}
	ln, err := web.Listen("fd:" + strconv.Itoa(int(f.Fd())))
	if err != nil {
		t.Fatal(err)
	}
	if !web.HandedSocket || !web.OnSocket || web.HandedBeyondLoopback(ln) {
		t.Errorf("handedSocket %v, onSocket %v, beyond loopback %v", web.HandedSocket, web.OnSocket, web.HandedBeyondLoopback(ln))
	}
	if got := web.ListenName(ln); got != web.SocketPrefix+path {
		t.Errorf("listenName: %q", got)
	}
	go http.Serve(ln, web.New(wk).NewHandler())
	addr := web.SocketPrefix + path
	if code := health(healthClient([]string{addr}), healthURL([]string{addr})); code != 0 {
		t.Errorf("health over the handed socket: %d", code)
	}
	ln.Close()
	if _, err := os.Stat(path); err != nil {
		t.Errorf("the holder's socket file went with Zonewiki's listener: %v", err)
	}
	for _, bad := range []string{"fd:", "fd:x", "fd:2", "fd:987"} {
		if _, err := web.Listen(bad); err == nil {
			t.Errorf("%s was taken", bad)
		}
	}
	file, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err := web.Listen("fd:" + strconv.Itoa(int(file.Fd()))); err == nil || !strings.Contains(err.Error(), "listening socket") {
		t.Errorf("a file that is no socket: %v", err)
	}
}

// --addr unix:PATH is for a reverse proxy, which may hand on anyone's
// request as Host: localhost: a wiki on a socket counts as published, and
// waits for a login first (needsSetup). A handed Unix socket (fd:N) too.
func TestSocketCountsAsPublished(t *testing.T) {
	wk, _ := wikitest.ConfigWiki(t, "")
	if got := listenAddress(wk, web.SocketPrefix+"/run/zone/zone.sock"); got != web.SocketPrefix+"/run/zone/zone.sock" || !wk.Cfg.Published {
		t.Errorf("unix: %q, published %v", got, wk.Cfg.Published)
	}
	wk, _ = wikitest.ConfigWiki(t, "")
	if listenAddress(wk, ":5080"); wk.Cfg.Published {
		t.Error("a port alone, on localhost, counts as published")
	}

	t.Cleanup(func() { web.OnSocket, web.HandedSocket = false, false })
	holder, err := net.Listen("unix", filepath.Join(t.TempDir(), "zone.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close()
	f, err := holder.(*net.UnixListener).File()
	if err != nil {
		t.Fatal(err)
	}
	ln := web.New(wk).ListenOn("fd:" + strconv.Itoa(int(f.Fd())))
	defer ln.Close()
	if !wk.Cfg.Published {
		t.Error("a handed Unix socket doesn't count as published")
	}

	// A handed TCP socket on loopback (systemd's ListenStream=127.0.0.1:5080)
	// is this machine's alone: not published.
	web.OnSocket, web.HandedSocket = false, false
	wk, _ = wikitest.ConfigWiki(t, "")
	tcp, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer tcp.Close()
	tf, err := tcp.(*net.TCPListener).File()
	if err != nil {
		t.Fatal(err)
	}
	lo := web.New(wk).ListenOn("fd:" + strconv.Itoa(int(tf.Fd())))
	defer lo.Close()
	if wk.Cfg.Published {
		t.Error("a handed TCP socket on loopback counts as published")
	}
}
