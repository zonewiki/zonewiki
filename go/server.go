// Zonewiki's web server: one process, its start, its request checks and
// routes. Run: zonewiki [--addr :5080] [--public dir], the wiki in ZONE_DATA
// (default ~/zonewiki); main, its flags and the commands are main.go's.
package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// server is the web layer of one wiki: what serves its routes. Every
// function of a web file (layerFiles in layers_guard_test.go) that reaches
// the wiki is a method of *server, its receiver called sv, and reaches the
// wiki as sv.wk: sv.wk.canSee(…) asks the wiki, sv.page(…) is a handler.
// A method of another type in a web file that calls one of them takes
// sv *server first. An operation has a *Wiki and no server, so Go itself
// refuses a call from an operation to a handler.
//
// It holds nothing but its wiki, set where it is made and never changed:
// a goroutine or a closure that has sv has the same wiki for as long as it
// runs. It is cheap to make: main makes one for the wiki it serves
// (newWeb), and a test one where it calls a handler (web, in the tests).
type server struct {
	wk *Wiki
}

// newWeb: the server of the wiki main serves. It is the one server that
// hears of the wiki's own work: when the morning's mails looked into
// someone, the idle exit counts from then as from a request
// (Wiki.digestsSent). Made before the mails' loop starts, so the loop
// finds it set.
func newWeb(wk *Wiki) *server {
	sv := &server{wk: wk}
	wk.digestsSent = func() { idle.last.Store(sv.wk.now().UnixNano()) }
	return sv
}

// isHelp: whether arg asks for a command's usage.
func isHelp(arg string) bool {
	return arg == "-h" || arg == "-help" || arg == "--help" || arg == "help"
}

// openFolder: the settings (the environment's and the wiki's settings file),
// then the wiki's folder checked before Zonewiki writes anything in it, and
// the uploads' folder made; it returns the settings file.
func (sv *server) openFolder(initWiki bool) *Settings {
	c, s, err := sv.wk.loadConfig(environ)
	if err != nil {
		fatal(err)
	}
	sv.wk.cfg = c
	sv.wk.cfg.Init = sv.wk.cfg.Init || initWiki
	// Before Zonewiki writes anything in the wiki's folder (.zone/, _assets/):
	// a folder it won't use is left as it was.
	for _, check := range []func() error{sv.wk.wikiFolderError, sv.wk.unfinishedImport, sv.wk.newWikiError} {
		if err := check(); err != nil {
			fatal(err)
		}
	}
	_ = os.Mkdir(sv.wk.cfg.Uploads, 0o777)
	return s
}

// listenAddress: the address --addr names, as Zonewiki listens on it
// (listenAddr); one beyond loopback marks the wiki published.
func (sv *server) listenAddress(addr string) string {
	addr = listenAddr(addr, sv.wk.cfg.AllowRemote)
	if !sv.wk.cfg.PortMapped && beyondLoopback(addr) {
		sv.wk.cfg.Published = true // started by hand on the network: a login first (needsSetup)
	}
	return addr
}

// startFromSettings: the settings file taken, the wiki's format checked
// (a newer one stops the start) and the links of admins demoted while
// Zonewiki was down ended; it returns the format the wiki was in.
func (sv *server) startFromSettings(s *Settings) int {
	sv.wk.startSettings(s)
	format, err := sv.wk.checkWikiFormat() // a wiki a newer Zonewiki wrote isn't touched (wikiformat.go)
	if err != nil {
		fatal(err)
	}
	sv.wk.endFormerAdminsLinks(s) // demoted or removed while Zonewiki was down
	return format
}

// logStartWarnings: what a start warns of: no login where other devices
// reach the wiki, sign-up, a public wiki, pages in the users' and the
// groups' folders that no one sees.
func (sv *server) logStartWarnings(s *Settings) {
	if sv.needsSetup() {
		logf("other devices can reach this wiki and it has no login: Zonewiki asks for a password in the browser " +
			"before it shows anything (/setup). To run it without a login on purpose: zonewiki config set no-login yes")
	}
	if why := sv.wk.signupOffReason(s); why != "" {
		logf("%s", why)
	} else if sv.wk.signupOn(s) {
		logf("sign-up is on: anyone%s can make an account at %s/signup, as %s", signupWho(s), s.BaseURL, s.SignupRole)
	}
	if sv.wk.cfg.Public != "" && s.Users[visitorAuthor] != nil {
		logf("The user %q has the name a public wiki's visitors commit under (ZONE_PUBLIC): the history "+
			"can't tell their changes from a visitor's. Give them another name.", visitorAuthor)
	}
	switch {
	case sv.wk.cfg.Public != "" && s.Users == nil:
		logf("ZONE_PUBLIC=%s does nothing yet: a public wiki needs users, to tell its visitors from "+
			"(zonewiki user add NAME). Until then the wiki is as its settings file says.", sv.wk.cfg.Public)
	case sv.wk.cfg.Public == publicView:
		logf("this wiki is public: anyone reads its shared pages without signing in (ZONE_PUBLIC=view)")
	case sv.wk.cfg.Public == publicEdit:
		logf("this wiki is public: anyone reads and edits its shared pages without signing in (ZONE_PUBLIC=edit)")
	}
	for _, p := range sv.wk.strayGroups() {
		logf("%s is in %s/ but the folder of no group anyone is in: no one sees it. %s/<group>/ holds the pages of a "+
			"group's members: put someone in the group (zonewiki user group NAME +GROUP), or move it out of %s/.",
			p, groupsFolder(), groupsFolder(), groupsFolder())
	}
	for _, p := range sv.wk.strayPrivate() {
		logf("%s is in %s/ but no user's folder there: no one sees it (a removed user's?). "+
			"Move it to a user's folder (%s/<name>/) or out of %s/.", p, usersFolder(), usersFolder(), usersFolder())
	}
}

// makeReady: the wiki made ready to serve: the session key, git, the
// users' folders, the excludes, the home page, what an earlier run left
// (drafts, imports), the task files, the format note and the packing.
func (sv *server) makeReady(format int) {
	sv.wk.sessionKey = secretKey(sv.wk.cfg.Data)
	if err := sv.wk.gitSetup(); err != nil {
		fatal(err)
	}
	if err := sv.wk.missingUsers(); err != nil {
		fatal(err)
	}
	excludeState(sv.wk.cfg.Data) // .zone/: the settings file, the secret key, the caches
	noDeltaForUploads(sv.wk.cfg.Data)
	sv.ensureHomePage()
	sv.wk.cleanLeftDrafts()
	sv.wk.clearImports() // what waited when Zonewiki stopped (imports.go)
	sv.wk.setUpTasks()   // the task files as this Zonewiki keeps them (tasksetup.go)
	sv.wk.noteWikiFormat(format)
	sv.wk.packAtStart() // the repository's loose objects, in the background (gitstore.go)
}

// startSemantic: the semantic index, the tests' (--semantic-test) or the
// one ZONE_SEMANTIC_SEARCH asks for, with its worker started.
func (sv *server) startSemantic(spec string) {
	var err error
	if spec != "" {
		if sv.wk.semantic, err = sv.wk.semanticForTest(spec); err != nil {
			fatal(fmt.Errorf("--semantic-test: %w", err))
		}
	} else if sv.wk.semantic = sv.wk.semanticFromEnv(environ); sv.wk.semantic != nil {
		sv.wk.semantic.Start()
	}
}

// listenOn: the listener at addr; a handed socket other devices reach
// marks the wiki published, as --addr beyond loopback does.
func (sv *server) listenOn(addr string) net.Listener {
	// Localhost by default (listenAddr); in the container every interface
	// (the Containerfile's --addr 0.0.0.0:5080), so its network bridge can
	// forward connections, and exposure is the port mapping's (the compose files'
	// ZONE_BIND, 127.0.0.1 = localhost only). The Host check is the
	// DNS-rebinding defence, not a door. Or a Unix socket, for a reverse proxy.
	ln, err := listen(addr)
	if err != nil {
		fatal(portTaken(err))
	}
	if handedBeyondLoopback(ln) {
		// A TCP socket Zonewiki was handed (--addr fd:3) that other devices
		// reach: a login first, as with --addr beyond loopback (needsSetup).
		sv.wk.cfg.Published = true
		if sv.needsSetup() {
			logf("the socket Zonewiki was handed (%s) is open to other devices and the wiki has no login: Zonewiki asks for "+
				"a password in the browser before it shows anything (/setup)", ln.Addr())
		}
	}
	return ln
}

// newServer: the server of the wiki's routes, its requests counted.
func (sv *server) newServer() *http.Server {
	return &http.Server{
		Handler: sv.countRequests(sv.newHandler()),
		// A slow or idle client doesn't hold a connection for long: the
		// headers come in 10 s, and a body or a response that stands
		// still for a minute fails (stalls.go).
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
}

// printStarted: the start's first lines on stdout: the version and where
// Zonewiki listens, then where to open it.
func (sv *server) printStarted(ln net.Listener, baseURL string) {
	started := fmt.Sprintf("Zonewiki %s (%s) listening on %s\n", version, sv.wk.cfg.Build, listenName(ln))
	if u := sv.openURL(ln, baseURL); u != "" {
		started += fmt.Sprintf("Open %s in a browser. The wiki is %s\n", u, sv.wk.cfg.Data)
	}
	fmt.Print(started) // one write: whoever reads the first line has the second
}

// idleExit: with ZONE_IDLE_EXIT, Zonewiki exits after that long without a
// request, on a socket systemd handed it (--addr fd:3) alone.
func (sv *server) idleExit(srv *http.Server, addr string) {
	switch {
	case sv.wk.cfg.IdleExit == 0:
	case !handedSocket:
		logf("ZONE_IDLE_EXIT is set, but Zonewiki opened its own socket (--addr %s): nothing would start it again, so it stays. "+
			"It is for a Zonewiki that systemd starts on a socket it holds (--addr fd:3).", addr)
	default:
		idle.last.Store(sv.wk.now().UnixNano())
		go sv.exitWhenIdle(srv, sv.wk.cfg.IdleExit)
	}
}

// serve: srv answers on ln until Zonewiki ends.
func serve(srv *http.Server, ln net.Listener) {
	// One process: the task app's lock, the caches, the login throttle and the
	// semantic-search worker live in its memory. At most 100 connections,
	// those beyond the limit wait.
	err := srv.Serve(limitListener(ln, 100))
	if errors.Is(err, http.ErrServerClosed) {
		select {} // exitWhenIdle is ending Zonewiki, once what still runs is answered
	}
	fatal(err)
}

// openURL: where to open Zonewiki, for the line at start: base-url (the
// settings file's), else the port Zonewiki listens on at localhost (at the
// address it listens on, when that is one of the machine's others); "" on
// a socket, and behind compose's port mapping, whose host port Zonewiki
// doesn't know (cfg.PortMapped).
func (sv *server) openURL(ln net.Listener, baseURL string) string {
	if baseURL != "" {
		return baseURL
	}
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok || sv.wk.cfg.PortMapped {
		return ""
	}
	host := "localhost"
	if !addr.IP.IsUnspecified() && !addr.IP.IsLoopback() {
		host = addr.IP.String()
	}
	return "http://" + net.JoinHostPort(host, strconv.Itoa(addr.Port))
}

// portTaken: a listen error, with what to do when another program has the
// port: often a Zonewiki started before, in another terminal; on 5000, a
// Mac's AirPlay Receiver, which is why Zonewiki's default is not 5000.
func portTaken(err error) error {
	if !errors.Is(err, syscall.EADDRINUSE) {
		return err
	}
	who := "a Zonewiki started before?"
	var op *net.OpError
	if errors.As(err, &op) && op.Addr != nil && strings.HasSuffix(op.Addr.String(), ":5000") {
		who = "on a Mac, AirPlay Receiver has 5000"
	}
	return fmt.Errorf("%w. Another program has that port (%s): "+
		"start Zonewiki on another one, as zonewiki --addr :5081", err, who)
}

// socketPrefix: an --addr that names a Unix socket's path, not a TCP address.
const socketPrefix = "unix:"

// onSocket: Zonewiki listens on a Unix socket. Its peers have no address: each
// is the reverse proxy the socket is for (clientAddr).
var onSocket bool

// listen: the listener of --addr, a TCP address or unix:PATH. A socket is
// for a reverse proxy on the same machine, with no port for anyone else: who
// may connect is who may reach the path, so the socket itself is open to all
// (0666, as a port on localhost is to every local user) and the folder it is
// in decides. A socket file a Zonewiki that was killed left is replaced; one
// something still listens on, or a file that is no socket, is refused.
// listenAddr: the address Zonewiki listens on for --addr. A port alone
// (":5080", the default) is this machine's alone (127.0.0.1), unless
// ZONE_ALLOW_REMOTE opens Zonewiki to the network: a Zonewiki started by hand has
// no login, and the Host check wouldn't keep the network out (a client on
// the LAN sends Host: localhost). An address with a host, a socket or a
// handed one (fd:N) is taken as written.
func listenAddr(addr string, remote bool) string {
	if remote || strings.HasPrefix(addr, fdPrefix) || strings.HasPrefix(addr, socketPrefix) {
		return addr
	}
	if host, port, err := net.SplitHostPort(addr); err == nil && host == "" {
		return net.JoinHostPort("127.0.0.1", port)
	}
	return addr
}

// beyondLoopback: whether other devices can reach Zonewiki listening on addr
// (as listenAddr made it): a TCP address that isn't this machine's
// loopback, every interface (no host) or a name included. A socket, or one
// handed over, is its owner's to open, and isn't counted.
func beyondLoopback(addr string) bool {
	if strings.HasPrefix(addr, fdPrefix) || strings.HasPrefix(addr, socketPrefix) {
		return false
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil || strings.EqualFold(host, "localhost") {
		return false // net.Listen refuses what doesn't split
	}
	ip, err := netip.ParseAddr(host)
	return err != nil || !ip.IsLoopback()
}

// handedBeyondLoopback: ln is a TCP socket Zonewiki was handed (--addr fd:N)
// and other devices reach it: beyondLoopback can't tell from "fd:3", only
// the socket says where it listens. A Unix socket is its owner's to open.
func handedBeyondLoopback(ln net.Listener) bool {
	if !handedSocket {
		return false
	}
	tcp, ok := ln.Addr().(*net.TCPAddr)
	return ok && !tcp.IP.IsLoopback()
}

func listen(addr string) (net.Listener, error) {
	if fd, handed := strings.CutPrefix(addr, fdPrefix); handed {
		return handedListener(fd)
	}
	path, socket := strings.CutPrefix(addr, socketPrefix)
	if !socket {
		return net.Listen("tcp", addr)
	}
	if path == "" {
		return nil, errors.New("--addr unix: takes the socket's path, as unix:/run/zone/zone.sock")
	}
	if st, err := os.Lstat(path); err == nil {
		if st.Mode()&os.ModeSocket == 0 {
			return nil, fmt.Errorf("--addr %s: %s is there and is no socket", addr, path)
		}
		if c, err := net.DialTimeout("unix", path, time.Second); err == nil {
			c.Close()
			return nil, fmt.Errorf("--addr %s: something listens on %s already", addr, path)
		}
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o666); err != nil {
		ln.Close()
		return nil, err
	}
	onSocket = true
	return ln, nil
}

// fdPrefix: an --addr that names a listening socket Zonewiki was started with,
// by its file descriptor: fd:3 is the first one systemd hands a service it
// starts for a socket unit (socket activation), also into a container.
const fdPrefix = "fd:"

// handedSocket: Zonewiki listens on a socket it was handed (--addr fd:N), not
// one it opened: whoever holds it starts Zonewiki again when a connection
// comes, so Zonewiki may exit while nobody asks (ZONE_IDLE_EXIT).
var handedSocket bool

// handedListener: the listener on file descriptor fd, which must be a
// listening socket. A Unix socket's peers are the proxy's, as with
// unix:PATH; its file is the holder's, and stays when Zonewiki closes it.
func handedListener(fd string) (net.Listener, error) {
	n, err := strconv.Atoi(fd)
	if err != nil || n < 3 {
		return nil, fmt.Errorf("--addr fd:%s: it takes the number of a file descriptor Zonewiki was started with, as fd:3", fd)
	}
	f := os.NewFile(uintptr(n), "socket "+fd)
	if f == nil {
		return nil, fmt.Errorf("--addr fd:%s: Zonewiki was started without that file descriptor", fd)
	}
	defer f.Close() // the listener has its own copy
	ln, err := net.FileListener(f)
	if err != nil {
		return nil, fmt.Errorf("--addr fd:%s: not a listening socket Zonewiki was started with (%v)", fd, err)
	}
	handedSocket = true
	onSocket = ln.Addr().Network() == "unix"
	return ln, nil
}

// idle: when the last request came (or ended), and how many run now, for
// exitWhenIdle. The healthcheck isn't one: whoever watches Zonewiki would keep
// it up for ever.
var idle struct {
	last atomic.Int64 // UnixNano
	busy atomic.Int64
	// asked: a request reached this Zonewiki since it started. One that
	// nobody asked was started for its own work (the morning's mail, a
	// health check) and doesn't wait long to sleep again (idleAfter).
	asked atomic.Bool
}

// unaskedIdle: how long a Zonewiki that no request reached stays, after
// its start or after its morning's mails are out.
const unaskedIdle = time.Minute

// idleAfter: how long without a request before Zonewiki exits: the setting
// (ZONE_IDLE_EXIT), and no longer than unaskedIdle while nobody asked.
func idleAfter(after time.Duration) time.Duration {
	if !idle.asked.Load() {
		return min(after, unaskedIdle)
	}
	return after
}

// countRequests keeps idle up to date around next.
func (sv *server) countRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/health" {
			next.ServeHTTP(w, r)
			return
		}
		idle.busy.Add(1)
		idle.asked.Store(true)
		idle.last.Store(sv.wk.now().UnixNano())
		defer func() {
			sv.wk.flushUsageSoon()
			idle.last.Store(sv.wk.now().UnixNano())
			idle.busy.Add(-1)
		}()
		next.ServeHTTP(w, r)
	})
}

// idleLongEnough: nothing was asked for after, nothing runs, and nothing
// that lives only in memory would be lost that someone counts on: a client
// who guessed a password wrong is remembered by the throttles for a day,
// and an exit would hand a guesser five new tries each time.
// Nor while the repository is packed: a join of its packs stopped halfway
// is its work lost, and done again from the start the next time. Nor while
// the morning's mails go out (digest.go): a Zonewiki started for them
// sends them all first.
func (sv *server) idleLongEnough(after time.Duration) bool {
	return idle.busy.Load() == 0 && sv.wk.now().Sub(time.Unix(0, idle.last.Load())) >= after &&
		!sv.wk.loginThrottle.remembers(sv.wk) && !sv.wk.mcpThrottle.remembers(sv.wk) && !sv.wk.packingNow() && !sv.wk.digestsRunning.Load()
}

// exitWhenIdle ends Zonewiki, with exit code 0, once idleLongEnough: requests
// that came meanwhile are answered first, and connections that come after
// wait in the socket, which its holder starts Zonewiki on again. Everything
// Zonewiki keeps is in the wiki's files (the search index too), so the next
// start loses nothing but what the caches held, and what an editor's save
// is merged from: a tab left open over a sleep saves as after any restart
// (a conflict to settle by hand, if the page changed meanwhile). Who wrote
// the drafts not yet committed is the one thing only memory has: they are
// committed in their authors' names first (commitDrafts).
func (sv *server) exitWhenIdle(srv *http.Server, after time.Duration) {
	for {
		time.Sleep(min(after/4, 15*time.Second))
		wait := idleAfter(after)
		if !sv.idleLongEnough(wait) {
			continue
		}
		if idle.asked.Load() {
			logf("no request for %s: exiting; the next one starts Zonewiki again", wait)
		} else {
			logf("no request since the start, %s ago or more: exiting; the next one starts Zonewiki again", wait)
		}
		sv.wk.writeWake(sv.wk.now())
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		srv.Shutdown(ctx)
		cancel()
		sv.wk.commitDrafts()
		sv.wk.flushUsage()
		os.Exit(0)
	}
}

// listenName: where ln listens, as --addr takes it.
func listenName(ln net.Listener) string {
	if ln.Addr().Network() == "unix" {
		return socketPrefix + ln.Addr().String()
	}
	return ln.Addr().String()
}

// fatal says what stops Zonewiki from starting (or serving), and exits.
func fatal(err error) {
	fmt.Fprintln(os.Stderr, "Zonewiki:", err)
	os.Exit(1)
}

// ensureHomePage gives a wiki without index.md (a new one) its home page,
// committed: "/" opens it, and it can't be renamed or deleted.
func (sv *server) ensureHomePage() {
	path := filepath.Join(sv.wk.cfg.Data, "index.md")
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		if os.WriteFile(path, []byte("# Home\n\n"), 0o666) == nil {
			sv.wk.gitCommit("", "Create index", path)
		}
	}
}

func (sv *server) newHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/page/index", http.StatusFound)
	})
	mux.HandleFunc("GET /login", sv.login)
	mux.HandleFunc("POST /login", sv.login)
	mux.HandleFunc("POST /logout", sv.logout)
	mux.HandleFunc("GET /setup", sv.setupRoute)
	mux.HandleFunc("POST /setup", sv.setupRoute)
	mux.HandleFunc("GET /api/version", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"version": version, "build": sv.wk.cfg.Build})
	})
	mux.HandleFunc("GET /api/health", sv.apiHealth)
	mux.HandleFunc("POST /api/upload", sv.apiUpload)
	mux.HandleFunc("GET /public/{path...}", servePublic)
	mux.HandleFunc("GET /_assets/{path...}", sv.serveUpload)
	mux.HandleFunc("GET /private/{user}/_assets/{file}", sv.servePrivateUpload)
	mux.HandleFunc("GET /groups/{group}/_assets/{file}", sv.serveGroupUpload)
	mux.HandleFunc("GET /_tasks/files/{task}/_assets/{file}", sv.serveTaskUpload)
	mux.HandleFunc("/mcp", sv.mcpEndpoint)
	sv.pageRoutes(mux)
	sv.helpRoutes(mux)
	sv.historyRoutes(mux)
	sv.tasksRoutes(mux)
	sv.adminRoutes(mux)
	sv.signupRoutes(mux)
	sv.assistantRoutes(mux)
	sv.passwordRoutes(mux)
	sv.emailRoutes(mux)
	sv.updatesRoutes(mux)
	sv.usageRoutes(mux)
	sv.oauthRoutes(mux)
	sv.importRoutes(mux)
	sv.gettingStartedRoutes(mux)
	return noStalls(sv.oauthLog(sv.checks(sv.visitorGate(mux, sv.usageGate(mux, gzipTasks(sv.viewerGate(mux)))))))
}

// visitorRoutes: what a visitor of a public wiki (ZONE_PUBLIC; access.go)
// reaches, by route: the shared pages, their history, search and uploads.
// Everything else answers a visitor as it answers anyone not signed in
// where the wiki isn't public: with the way to sign in. So a new route is
// closed to visitors until it is listed here (tests/test_public.py probes
// each route). No route of tasks or notes is here: a visitor sees neither.
// What needs no login anyway (authExempt: /login, /signup, /public/ …)
// never comes this far.
var visitorRoutes = map[string]bool{
	"GET /{$}": true, "GET /page/{slug...}": true, "GET /api/page-preview/{slug...}": true,
	"GET /pages": true, "GET /api/pages-list": true, "GET /api/pages": true,
	"GET /search": true, "GET /api/search": true,
	"GET /history/{slug...}": true, "GET /revision/{rest...}": true, "GET /diff/{rest...}": true,
	"GET /_assets/{path...}": true, "GET /api/version": true,
	"GET /help": true, "GET /help/{name...}": true,
}

// visitorEdits: what a visitor reaches besides, where the wiki is public to
// edit (ZONE_PUBLIC=edit): the editor, with its saves and its preview, a new
// page, a checkbox ticked on a page. Not uploads, renames, deletes or
// restores (spam, and what is lost), and nothing of tasks or notes.
var visitorEdits = map[string]bool{
	"GET /edit/{slug...}": true, "POST /edit/{slug...}": true, "POST /api/save/{slug...}": true,
	"GET /new": true, "POST /new": true, "POST /api/preview": true,
	"POST /api/toggle-checkbox/{slug...}": true,
}

// visitorGate lets a visitor through to the routes that are a visitor's
// (visitorRoutes, and visitorEdits where visitors edit); any other sends
// them to sign in, before the route runs.
func (sv *server) visitorGate(mux *http.ServeMux, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if userOf(r).Name == visitor {
			_, pattern := mux.Handler(r)
			if !visitorRoutes[pattern] && !(sv.wk.publicMode() == publicEdit && visitorEdits[pattern]) {
				toLogin(w, r)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// toLogin sends a request without a session to the login page, which comes
// back to what was asked.
func toLogin(w http.ResponseWriter, r *http.Request) {
	next := r.URL.Path
	if next == "/oauth/authorize" && r.Method == "GET" {
		next = r.URL.RequestURI() // what the client asks is in the query
	}
	http.Redirect(w, r, "/login?next="+url.QueryEscape(next), http.StatusFound)
}

// viewerWrites: the routes taking a POST (or another write method) that a
// viewer may use: none of them changes the wiki. Every other write is
// refused to a viewer before it runs (viewerGate), so a new route is
// closed to them until it is listed here (tests/test_roles.py probes each).
// /mcp refuses a viewer's writing tools itself (callMCPTool).
var viewerWrites = map[string]bool{
	"POST /login": true, "POST /logout": true, "POST /welcome/{token}": true, "/mcp": true,
	"POST /api/preview": true, "POST /api/render-notes": true, // render only
	"POST /assistant/token": true, "POST /assistant/revoke": true, // their own MCP token, whose writing tools are refused
	"POST /password": true,                                                                  // their own password
	"POST /email":    true, "POST /email/resend": true, "POST /email/confirm/{token}": true, // their own mail address
	"POST /watch": true, "POST /watch/read": true, // what they watch and have seen of it: theirs, nothing of the wiki
	"POST /notifications":  true, // which mail they want: kept with their watches
	"POST /updates/read":   true, // the mentions of them read: kept with their watches
	"POST /updates/unread": true, // and unread again
	"POST /tell/{slug...}": true, // telling others of a page they read: kept in those users' watch files, nothing of the wiki
	// a connection of their own, whose writing tools are refused; the other three carry no session
	"POST /oauth/authorize": true, "POST /oauth/token": true, "POST /oauth/register": true, "POST /oauth/revoke": true,
	"POST /assistant/connections/{id}/revoke": true, "POST /assistant/connections/{id}/change": true,
}

// viewerGate refuses a viewer's write (POST, PUT, PATCH, DELETE) to a
// route not in viewerWrites: 403, before the route runs.
func (sv *server) viewerGate(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case "POST", "PUT", "PATCH", "DELETE":
			if sv.wk.settings().isViewer(sv.wk, userOf(r).Name) {
				if _, pattern := mux.Handler(r); pattern != "" && !viewerWrites[pattern] {
					http.Error(w, msgReadOnly.with().String(), http.StatusForbidden)
					return
				}
			}
		}
		mux.ServeHTTP(w, r)
	})
}

// apiHealth: Zonewiki answers, and took its settings file's last change (503
// with the error if not: Zonewiki runs on the settings from before), for
// zonewiki health. It needs no login, and the error may name users: the error
// itself only to whoever may read the wiki, everyone else is pointed to
// the log.
func (sv *server) apiHealth(w http.ResponseWriter, r *http.Request) {
	if msg := sv.wk.settingsError(); msg != "" {
		if _, ok, _ := sv.signedIn(r); sv.wk.settings().authOn() && !ok {
			msg = configName() + " has an error, or a change Zonewiki doesn't take while it runs: see Zonewiki's log " +
				"(./run.sh logs), or run zonewiki config check"
		}
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": msg})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// checks runs the request checks before every route (Host, Origin, the
// login gate) and gives every response the page policy.
func (sv *server) checks(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w = &policyWriter{ResponseWriter: w, sv: sv}
		sv.wk.reloadSettings()
		sv.wk.beginRequest()
		defer sv.wk.endRequest()
		if !sv.hostAllowed(r.Host) {
			sv.hostRefused(w, r.Host)
			return
		}
		if dotSegments(r.URL.Path) {
			// "/page/../x": refused (400), never resolved; Go's
			// router would redirect to the cleaned path instead.
			http.Error(w, "Bad Request", http.StatusBadRequest)
			return
		}
		if crossSite(r) && !oauthOpen(r.URL.Path) {
			http.Error(w, "Cross-site request refused", http.StatusForbidden)
			return
		}
		if isPing(r) {
			http.Error(w, "A link's ping changes nothing", http.StatusForbidden)
			return
		}
		limit := int64(bodyMax)
		switch {
		case r.URL.Path == "/api/upload":
			limit = sv.wk.settings().uploadMax()
		case r.URL.Path == "/import" && r.Method == "POST":
			// A zip of notes, and the form's few fields (imports.go).
			limit = sv.wk.settings().uploadMax() + importFormMax
		}
		if r.ContentLength > limit {
			if r.URL.Path == "/import" {
				http.Error(w, "The zip is too large: an upload may be at most "+formatSize(sv.wk.settings().uploadMax())+
					" (upload-max in the wiki's settings).", http.StatusRequestEntityTooLarge)
				return
			}
			tooLargeError(w, limit)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		if sv.needsSetup() && !setupExempt(r) {
			// Reachable from other devices, and no login yet: nothing is
			// shown or changed before one is set (setup.go).
			if r.Method == "GET" && !strings.HasPrefix(r.URL.Path, "/api/") {
				http.Redirect(w, r, "/setup", http.StatusFound)
			} else {
				http.Error(w, setupFirstMsg, http.StatusForbidden)
			}
			return
		}
		if tokenForFiles(r) {
			// An assistant's upload or download, with its MCP token in
			// place of a session (mcpfiles.go).
			var ok bool
			if r, ok = sv.tokenRequest(w, r); !ok {
				return
			}
		} else if sv.wk.settings().authOn() && !authExempt(r) {
			user, ok, renew := sv.signedIn(r)
			switch {
			case ok:
				if renew {
					sv.renewSession(w, r)
				}
				sv.wk.usageActive(user)
				r = withUser(r, user)
			case sv.wk.publicMode() != "":
				// A public wiki: a visitor, for the routes visitorGate lets
				// them reach.
				r = withUser(r, visitor)
			default:
				toLogin(w, r)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// A request's body is at most bodyMax (a page, a task, an MCP call), an
// upload's upload-max (100 MB unless set; Settings.uploadMax), an import's zip
// upload-max and its form (importFormMax): a bigger one
// gets 413 before it is read, or, sent without a length, a read error at
// the limit (tooLarge).
const bodyMax = 16 << 20

// tooLarge: err is a body read past its limit.
func tooLarge(err error) bool {
	var e *http.MaxBytesError
	return errors.As(err, &e)
}

// tooLargeError answers a body over limit with 413.
func tooLargeError(w http.ResponseWriter, limit int64) {
	http.Error(w, "Too large: at most "+formatSize(limit), http.StatusRequestEntityTooLarge)
}

// dotSegments: a path with a "." or ".." segment.
func dotSegments(p string) bool {
	for _, part := range strings.Split(p, "/") {
		if part == "." || part == ".." {
			return true
		}
	}
	return false
}

// authExempt: what needs no login. /mcp checks its own bearer token (an
// MCP client can't log in), a welcome link its own token; the browser code and the home-screen app's
// files may be fetched without the session cookie, and the healthcheck
// asks without one. So do an MCP client's OAuth calls (oauthOpen), but not
// /oauth/authorize, where its user allows it.
func authExempt(r *http.Request) bool {
	switch p := r.URL.Path; {
	case p == "/login", p == "/logout", p == "/mcp", p == "/api/health", p == "/setup", p == "/signup":
		return true
	case strings.HasPrefix(p, "/welcome/"):
		return true // an invite or reset link: the person has no password yet (links.go)
	case oauthOpen(p):
		return true
	case strings.HasPrefix(p, "/public/"):
		return r.Method == "GET" || r.Method == "HEAD"
	}
	return false
}

// policyWriter gives a response the page policy's headers as it starts.
type policyWriter struct {
	http.ResponseWriter
	started bool
	sv      *server // the server answering, whose policy it is
}

func (p *policyWriter) WriteHeader(status int) {
	if !p.started {
		p.started = true
		p.sv.contentPolicy(p.Header())
	}
	p.ResponseWriter.WriteHeader(status)
}

func (p *policyWriter) Write(b []byte) (int, error) {
	if !p.started {
		p.WriteHeader(http.StatusOK)
	}
	return p.ResponseWriter.Write(b)
}

func (p *policyWriter) Unwrap() http.ResponseWriter { return p.ResponseWriter }

// writeJSON answers with v as JSON.
func writeJSON(w http.ResponseWriter, status int, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	b = append(b, '\n')
	w.Header().Set("Content-Type", "application/json")
	if len(b) >= gzipFrom && takesGzip(w) {
		var buf bytes.Buffer
		zw, _ := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
		_, _ = zw.Write(b)
		_ = zw.Close()
		b = buf.Bytes()
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Add("Vary", "Accept-Encoding")
	}
	w.WriteHeader(status)
	_, _ = w.Write(b)
}

// The tasks' answers go gzipped to a browser that takes it: a list of a
// team's tasks is megabytes of JSON that compress to a tenth (All tasks at
// a team's size: 3.3 MB, measured 2026-11-15). Only what GET /api/tasks…
// answers: tasks, counts, the closed ones. It holds the user's text and
// nothing secret beside it (no token, no form's field), which is what
// compressing the two together would give away (BREACH); pages, which hold
// a session's forms, go as they are.
const gzipFrom = 1024 // bytes: below that the header costs what it saves

// gzipTasks marks the answers of GET /api/tasks… as ones writeJSON may
// gzip, for a request that takes it.
func gzipTasks(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && (r.URL.Path == "/api/tasks" || strings.HasPrefix(r.URL.Path, "/api/tasks/")) && acceptsGzip(r) {
			w = &gzipOK{w}
		}
		next.ServeHTTP(w, r)
	})
}

// gzipOK: a response writeJSON may gzip (takesGzip).
type gzipOK struct{ http.ResponseWriter }

func (g *gzipOK) Unwrap() http.ResponseWriter { return g.ResponseWriter }

// takesGzip: w is, or wraps, a response marked by gzipTasks.
func takesGzip(w http.ResponseWriter) bool {
	for {
		if _, ok := w.(*gzipOK); ok {
			return true
		}
		u, ok := w.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			return false
		}
		w = u.Unwrap()
	}
}

// limitListener accepts at most n connections at once; more wait.
func limitListener(l net.Listener, n int) net.Listener {
	return &limited{Listener: l, sem: make(chan struct{}, n)}
}

type limited struct {
	net.Listener
	sem chan struct{}
}

func (l *limited) Accept() (net.Conn, error) {
	l.sem <- struct{}{}
	c, err := l.Listener.Accept()
	if err != nil {
		<-l.sem
		return nil, err
	}
	return &limitedConn{Conn: c, release: func() { <-l.sem }}, nil
}

type limitedConn struct {
	net.Conn
	once    sync.Once
	release func()
}

func (c *limitedConn) Close() error {
	err := c.Conn.Close()
	c.once.Do(c.release)
	return err
}
