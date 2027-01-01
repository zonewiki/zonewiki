// Zonewiki's web server: one process, where it listens, its start's
// warnings and first lines, its idle exit, its request checks and routes
// (the wiki's own start before it is served is startup.go's). Run:
// zonewiki [--addr :5080] [--public dir], the wiki in ZONE_DATA (default
// ~/zonewiki); main, its flags and the commands are main.go's.

package web

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/slots"
	"zonewiki/internal/spaces"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// Server is the web layer of one wiki: what serves its routes. Every
// function of the package that reaches the wiki is a method of *Server,
// its receiver called sv, and reaches the wiki as sv.wk:
// sv.wk.Access.CanSee(…) asks the wiki, sv.page(…) is a handler. A method of another type here
// that calls one of them takes sv *Server first. An operation has a *Wiki
// and no server, so Go itself refuses a call from an operation to a
// handler.
//
// It holds its wiki, set where it is made and never changed: a goroutine
// or a closure that has sv has the same wiki for as long as it runs; and
// what only the web keeps in memory, each with its own lock. All of it is
// made in newServer, the one place a Server is made: one made elsewhere
// would lack it. main makes one for the wiki it serves (New), and a test
// one where it calls a handler (web in this package's tests, New in the
// others'); what it keeps lasts as long as that one server.
type Server struct {
	wk *wiki.Wiki
	// views: the web's view of each kind of embed of the wiki's registry
	// (wk.Kinds), in its order (viewsOf), and the patterns the two task
	// views take from their kinds: [[tasks: …]]'s, and a [[task:…]] or a
	// token of one (maskTaskRefs). Set once, by newServer.
	views                    []kindView
	tasksRE, taskRefMaskedRE *regexp.Regexp

	// pageChanges: the pages' ChangeFacts by slug. A gone page's entry
	// stays until the map is emptied, at changesMax. Its own lock.
	pageChanges struct {
		sync.Mutex
		pages map[string]wiki.ChangeFacts
	}
	// changeLookups counts the times git was asked (the tests').
	changeLookups atomic.Int64
	// forwarders: the untrusted peers that sent X-Forwarded-For, said once
	// each.
	forwarders struct {
		sync.Mutex
		seen map[netip.Addr]bool
	}
	// refusedHosts: the names a request was refused for, each told to the
	// log once (hostRefused), the first hostsLogMax.
	refusedHosts struct {
		sync.Mutex
		seen map[string]bool
	}
	// confirmsMu with the file lock: one count of the confirmation links
	// sent at a time (countMail).
	confirmsMu sync.Mutex
	// signedOut: the sessions signed out, by id, each with the time until
	// which it is kept; in memory as the file at path has them (only the
	// server writes it), read at the first ask (loadSignedOut); nil until
	// it could be read. held: those signed out before that; said: why it
	// couldn't, as the log last said.
	signedOut struct {
		sync.Mutex
		path        string
		until, held map[string]time.Time
		said        string
	}
	// loginThrottle slows down a guesser of passwords, mcpThrottle one of
	// MCP tokens (wiki.Throttle); each its own lock.
	loginThrottle, mcpThrottle *store.Throttle
	// welcomeThrottle: a client trying links that don't work is slowed down
	// as one guessing passwords.
	welcomeThrottle *store.Throttle
	// spaceNameThrottle: a client asking for space names that are taken is
	// slowed down as one guessing passwords: "taken" tells that a space of
	// the name is or was.
	spaceNameThrottle *store.Throttle
	// reportThrottle: a user sending one problem report after the other is
	// slowed down, each report counted as a wrong try is (report.go).
	reportThrottle *store.Throttle
	// gitSlots: the packs the /git/ door sends now (gitweb.go); its own
	// lock.
	gitSlots *slots.Slots
	// shareSlots: the pages worked out for share links now, by link
	// (shareweb.go); its own lock.
	shareSlots *slots.Slots
	// shareFileSlots: their files on the way to being sent, apart from the
	// pages, which so never wait behind them.
	shareFileSlots *slots.Slots
}

// newServer: a server of wk, with what it keeps made.
func newServer(wk *wiki.Wiki) *Server {
	sharePages, shareFiles := shareTurns()
	sv := &Server{wk: wk, gitSlots: slots.New(gitSlotsAll), shareSlots: sharePages, shareFileSlots: shareFiles}
	sv.views = sv.viewsOf(wk.Pages.Kinds)
	sv.pageChanges.pages = map[string]wiki.ChangeFacts{}
	sv.forwarders.seen = map[netip.Addr]bool{}
	sv.refusedHosts.seen = map[string]bool{}
	sv.loginThrottle, sv.mcpThrottle = store.NewThrottle(), store.NewThrottle()
	sv.welcomeThrottle, sv.spaceNameThrottle = store.NewThrottle(), store.NewThrottle()
	sv.reportThrottle = store.NewThrottle()
	return sv
}

// New: the server of the wiki main serves. It is the one server that
// hears of the wiki's own work: when the morning's mails looked into
// someone, or the work on an upload to import ended, the idle exit counts
// from then as from a request (News.DigestsSent, Wiki.ImportEnded). Made
// before the mails' loop and any upload start, so they find it set.
func New(wk *wiki.Wiki) *Server {
	sv := newServer(wk)
	countFromNow := func() { idle.last.Store(sv.wk.Store.Now().UnixNano()) }
	wk.News.DigestsSent, wk.ImportEnded = countFromNow, countFromNow
	return sv
}

// logUnlisted: where, an admin's page, lists what lies in the spaces'
// folder as far as it could be read: the error said in the log, never
// read as nothing there.
func logUnlisted(where string, err error) {
	if err != nil {
		oplog.Logf("%s lists only what could be read: %v", where, err)
	}
}

// LogStartWarnings: what a start warns of: a wiki that waits for its first
// user, sign-up, require-email where it does nothing (without
// users or mail: WarnRequireEmailIdle, which a reload asks too), a public wiki,
// pages in the users' and the groups' folders that no one sees (those
// with a "~" where no page's name may hold one: MakeReady, from the
// start's one walk of the wiki).
func (sv *Server) LogStartWarnings(s *wiki.Settings) {
	if needsSetup(sv.wk.Store.Settings()) {
		oplog.Logf("this wiki has no users yet: it shows nothing before its first user, an admin, is set in the browser " +
			"(/setup) or on the host (zonewiki user add NAME)")
	}
	if why := sv.wk.Spaces.SignupOffReason(s); why != "" {
		oplog.Logf("%s", why)
	} else if sv.wk.Spaces.SignupOn(s) {
		oplog.Logf("sign-up is on: anyone%s can make an account at %s/signup, as %s", spaces.SignupWho(s), s.BaseURL, s.SignupRole)
	}
	sv.wk.Store.WarnRequireEmailIdle(nil, s)
	sv.wk.Store.Cfg.Mail.WarnReportsIdle()
	if sv.wk.Store.Cfg.Public != "" && s.Users[people.VisitorAuthor] != nil {
		oplog.Logf("The user %q has the name a public wiki's visitors commit under (ZONE_PUBLIC): the history "+
			"can't tell their changes from a visitor's. Give them another name.", people.VisitorAuthor)
	}
	switch {
	case sv.wk.Store.Cfg.Public != "" && s.Users == nil:
		oplog.Logf("ZONE_PUBLIC=%s does nothing yet: a public wiki needs users, to tell its visitors from "+
			"(zonewiki user add NAME). Until then the wiki shows nothing but its setup page.", sv.wk.Store.Cfg.Public)
	case sv.wk.Store.Settings().NobodyInMain(): // no page is shown to visitors: SpacesStartLines says so
	case sv.wk.Store.Cfg.Public == store.PublicView:
		oplog.Logf("this wiki is public: anyone reads its shared pages without signing in (ZONE_PUBLIC=view)")
	case sv.wk.Store.Cfg.Public == store.PublicEdit:
		oplog.Logf("this wiki is public: anyone reads and edits its shared pages without signing in (ZONE_PUBLIC=edit)")
	}
	for _, line := range sv.wk.Spaces.SpacesStartLines() {
		oplog.Logf("%s", line)
	}
	stray, err := sv.wk.Access.StrayPrivate()
	if err != nil {
		oplog.Logf("what lies outside the users' folders that no one sees isn't known: %v", err)
	}
	users := place.UserFolder("<name>")
	top, _, _ := strings.Cut(users, "/") // what holds the users' folders: spaces/, ~/
	for _, p := range stray {
		if s.Users == nil {
			oplog.Logf("%s lies in no user's folder, as this wiki is not named yet: no one sees it, nor after the naming, but "+
				"a folder %s/ becomes the user's of that name once one is added. Move what is everyone's out before naming.",
				p, users)
			continue
		}
		oplog.Logf("%s is in %s/ but no user's folder there: no one sees it (a removed user's?). "+
			"Move it to a user's folder (%s/) or out of %s/.", p, top, users, top)
	}
}

// warnMainSpace: the start's warning of a main space that is no one's
// (MainSpaceLine), in the log as the wiki is named while it runs, not only
// at its next start.
func (sv *Server) warnMainSpace() {
	if line := sv.wk.Spaces.MainSpaceLine(); line != "" {
		oplog.Logf("%s", line)
	}
}

// ListenOn: the listener at addr.
func (sv *Server) ListenOn(addr string) net.Listener {
	// Localhost by default (ListenAddr); in the container every interface
	// (the Containerfile's --addr 0.0.0.0:5080), so its network bridge can
	// forward connections, and exposure is the port mapping's (the compose files'
	// ZONE_BIND, 127.0.0.1 = localhost only). The Host check is the
	// DNS-rebinding defence, not a door. Or a Unix socket, for a reverse proxy.
	ln, err := Listen(addr)
	if err != nil {
		wiki.Fatal(portTaken(err))
	}
	return ln
}

// HTTPServer: the server of the wiki's routes, its requests counted.
func (sv *Server) HTTPServer() *http.Server {
	return &http.Server{
		Handler: sv.countRequests(sv.NewHandler()),
		// A slow or idle client doesn't hold a connection for long: the
		// headers come in 10 s, and a body or a response that stands
		// still for a minute fails (stalls.go).
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
}

// PrintStarted: the start's first lines on stdout: the version and where
// Zonewiki listens, then where to open it.
func (sv *Server) PrintStarted(ln net.Listener, baseURL string) {
	started := fmt.Sprintf("Zonewiki %s (%s) listening on %s\n", store.Version, sv.wk.Store.Cfg.Build, ListenName(ln))
	if u := sv.openURL(ln, baseURL); u != "" {
		started += fmt.Sprintf("Open %s in a browser. The wiki is %s\n", u, sv.wk.Store.Cfg.Data)
	}
	fmt.Print(started) // one write: whoever reads the first line has the second
}

// idleExit: with ZONE_IDLE_EXIT, Zonewiki exits after that long without a
// request, on a socket systemd handed it (--addr fd:3) alone.
func (sv *Server) idleExit(srv *http.Server, ln *limited, addr string) {
	switch {
	case sv.wk.Store.Cfg.IdleExit == 0:
	case !HandedSocket:
		oplog.Logf("ZONE_IDLE_EXIT is set, but Zonewiki opened its own socket (--addr %s): nothing would start it again, so it stays. "+
			"It is for a Zonewiki that systemd starts on a socket it holds (--addr fd:3).", addr)
	default:
		idle.last.Store(sv.wk.Store.Now().UnixNano())
		go sv.exitWhenIdle(srv, ln, sv.wk.Store.Cfg.IdleExit)
	}
}

// Serve: srv answers on ln (--addr addr) until Zonewiki ends.
func (sv *Server) Serve(srv *http.Server, ln net.Listener, addr string) {
	// One process: the task app's lock, the caches, the login throttle and the
	// semantic-search worker live in its memory. At most 100 connections,
	// those beyond the limit wait.
	l := limitListener(ln, 100)
	sv.idleExit(srv, l, addr)
	err := srv.Serve(l)
	if errors.Is(err, http.ErrServerClosed) || errors.Is(err, net.ErrClosed) {
		select {} // exitWhenIdle is ending Zonewiki, once what still runs is answered
	}
	wiki.Fatal(err)
}

// openURL: where to open Zonewiki, for the line at start: base-url (the
// settings file's), else the port Zonewiki listens on at localhost (at the
// address it listens on, when that is one of the machine's others); "" on
// a socket, and behind compose's port mapping, whose host port Zonewiki
// doesn't know (cfg.PortMapped).
func (sv *Server) openURL(ln net.Listener, baseURL string) string {
	if baseURL != "" {
		return baseURL
	}
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok || sv.wk.Store.Cfg.PortMapped {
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

// SocketPrefix: an --addr that names a Unix socket's path, not a TCP address.
const SocketPrefix = "unix:"

// OnSocket: Zonewiki listens on a Unix socket. Its peers have no address: each
// is the reverse proxy the socket is for (clientAddr).
var OnSocket bool

// ListenAddr: the address Zonewiki listens on for --addr. A port alone
// (":5080", the default) is this machine's alone (127.0.0.1), unless
// ZONE_ALLOW_REMOTE opens Zonewiki to the network: before its first user a
// Zonewiki answers only its first-run page, and the Host check wouldn't keep the network out (a client on
// the LAN sends Host: localhost). An address with a host, a socket or a
// handed one (fd:N) is taken as written.
func ListenAddr(addr string, remote bool) string {
	if remote || strings.HasPrefix(addr, fdPrefix) || strings.HasPrefix(addr, SocketPrefix) {
		return addr
	}
	if host, port, err := net.SplitHostPort(addr); err == nil && host == "" {
		return net.JoinHostPort("127.0.0.1", port)
	}
	return addr
}

// Listen: the listener of --addr, a TCP address, unix:PATH, or fd:N, a
// socket Zonewiki was handed (handedListener). A Unix socket is for a
// reverse proxy on the same machine, with no port for anyone else: who
// may connect is who may reach the path, so the socket itself is open to all
// (0666, as a port on localhost is to every local user) and the folder it is
// in decides. A socket file a Zonewiki that was killed left is replaced; one
// something still listens on, or a file that is no socket, is refused.
func Listen(addr string) (net.Listener, error) {
	if fd, handed := strings.CutPrefix(addr, fdPrefix); handed {
		return handedListener(fd)
	}
	path, socket := strings.CutPrefix(addr, SocketPrefix)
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
	OnSocket = true
	return ln, nil
}

// fdPrefix: an --addr that names a listening socket Zonewiki was started with,
// by its file descriptor: fd:3 is the first one systemd hands a service it
// starts for a socket unit (socket activation), also into a container.
const fdPrefix = "fd:"

// HandedSocket: Zonewiki listens on a socket it was handed (--addr fd:N), not
// one it opened: whoever holds it starts Zonewiki again when a connection
// comes, so Zonewiki may exit while nobody asks (ZONE_IDLE_EXIT).
var HandedSocket bool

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
	HandedSocket = true
	OnSocket = ln.Addr().Network() == "unix"
	return ln, nil
}

// idle: when the last request came (or ended), and how many run now, for
// exitWhenIdle. The healthcheck isn't one: whoever watches Zonewiki would keep
// it up for ever; nor an open editor's question whether its page changed
// (apiPageHash), which the editor asks on its own, not its user.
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
func (sv *Server) countRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/health" || strings.HasPrefix(r.URL.Path, "/api/page-hash/") {
			next.ServeHTTP(w, r)
			return
		}
		idle.busy.Add(1)
		idle.asked.Store(true)
		idle.last.Store(sv.wk.Store.Now().UnixNano())
		defer func() {
			sv.wk.Store.FlushUsageSoon()
			idle.last.Store(sv.wk.Store.Now().UnixNano())
			idle.busy.Add(-1)
		}()
		next.ServeHTTP(w, r)
	})
}

// idleLongEnough: nothing was asked for after, nothing runs, and nothing
// that lives only in memory would be lost that someone counts on: a client
// who guessed a password wrong is remembered by the throttles for a day,
// and an exit would hand a guesser five new tries each time. Not
// reportThrottle's count, which an exit forgets: a wiki kept awake a day for
// each problem report costs more than a few reports sooner.
// Nor while the store's upkeep runs (StoreBusy: the repository is
// packed): a join of its packs stopped halfway is its work lost, and done
// again from the start the next time. Nor while the morning's mails go out (news's digest.go): a Zonewiki started for them
// sends them all first. Nor while an upload to import is worked on, whose
// uploader may have closed the page (ImportsBusy). The work that moves
// idle.last as it ends is asked first, so an end in between is counted.
func (sv *Server) idleLongEnough(after time.Duration) bool {
	return !sv.wk.News.DigestsRunning.Load() && !sv.wk.ImportsBusy() &&
		idle.busy.Load() == 0 && sv.wk.Store.Now().Sub(time.Unix(0, idle.last.Load())) >= after &&
		!sv.loginThrottle.Remembers(sv.wk.Store) && !sv.mcpThrottle.Remembers(sv.wk.Store) && !sv.wk.StoreBusy()
}

// exitWhenIdle ends Zonewiki, with exit code 0, once idleLongEnough: requests
// that came meanwhile are answered first, and connections that come after
// wait in the socket, which its holder starts Zonewiki on again. Everything
// Zonewiki keeps is in the wiki's files (the search index too), so the next
// start loses nothing but what the caches held, and what an editor's save
// is merged from: a tab left open over a sleep saves as after any restart
// (a conflict to settle by hand, if the page changed meanwhile). Who wrote
// the drafts not yet committed is the one thing only memory has: they are
// committed in their authors' names first (CommitDrafts).
func (sv *Server) exitWhenIdle(srv *http.Server, ln *limited, after time.Duration) {
	for {
		time.Sleep(min(after/4, 15*time.Second))
		wait := idleAfter(after)
		if !sv.idleLongEnough(wait) {
			continue
		}
		if idle.asked.Load() {
			oplog.Logf("no request for %s: exiting; the next one starts Zonewiki again", wait)
		} else {
			oplog.Logf("no request since the start, %s ago or more: exiting; the next one starts Zonewiki again", wait)
		}
		sv.wk.News.WriteWake(sv.wk.Store.Now())
		ln.shutDown(srv)
		sv.wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { sv.wk.Content.CommitDrafts(ph) })
		sv.wk.Store.FlushUsage()
		sv.wk.Settle() // a pack waited for, a store's database closed
		os.Exit(0)
	}
}

// ListenName: where ln listens, as --addr takes it.
func ListenName(ln net.Listener) string {
	if ln.Addr().Network() == "unix" {
		return SocketPrefix + ln.Addr().String()
	}
	return ln.Addr().String()
}

// NewHandler: the wiki's routes, each with the gates it needs, inside those
// every request passes (checks: Host, Origin, the login gate and the page
// policy; then visitors', viewers', usage, stalls): what HTTPServer serves,
// and what a test serves as it is.
func (sv *Server) NewHandler() http.Handler {
	mux := sv.routes()
	return sv.requestChecks(mux, sv.signedInGates(mux))
}

// requestChecks: what every request passes up to and including the login gate
// (stalls, the OAuth log, checks, which asks mux for a route), then next.
func (sv *Server) requestChecks(mux *http.ServeMux, next http.Handler) http.Handler {
	return noStalls(sv.oauthLog(sv.checks(mux, next)))
}

// signedInGates: the gates past the login gate, around the routes mux
// (mail, visitors, usage, viewers).
func (sv *Server) signedInGates(mux *http.ServeMux) http.Handler {
	return sv.emailGate(mux, sv.visitorGate(mux, sv.usageGate(mux, gzipTasks(sv.viewerGate(mux)))))
}

// routes: every route of the wiki, each with the gates it needs.
func (sv *Server) routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", sv.home)
	mux.HandleFunc("GET /login", sv.login)
	mux.HandleFunc("POST /login", sv.login)
	mux.HandleFunc("POST /logout", sv.logout)
	mux.HandleFunc("GET /setup", sv.setupRoute)
	mux.HandleFunc("POST /setup", sv.setupRoute)
	mux.HandleFunc("GET /api/version", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"version": store.Version, "build": sv.wk.Store.Cfg.Build})
	})
	mux.HandleFunc("GET /api/health", sv.apiHealth)
	mux.HandleFunc("POST /api/upload", sv.apiUpload)
	mux.HandleFunc("GET /public/{path...}", servePublic)
	sv.shareRoutes(mux)
	mux.HandleFunc("GET /_assets/{path...}", sv.serveUpload)
	mux.HandleFunc("GET /spaces/{space}/_assets/{file}", sv.serveUpload)
	mux.HandleFunc("GET /spaces/{space}/{sub}/_assets/{file}", sv.serveUpload)
	mux.HandleFunc("GET /_tasks/files/{task}/_assets/{file}", sv.serveUpload)
	// The main space's on a route of its own, which visitorRoutes lets
	// a visitor reach; every other space's under the rest.
	mux.HandleFunc("GET /uploads/main/{file}", sv.serveUpload)
	mux.HandleFunc("GET /uploads/{path...}", sv.serveUpload)
	mux.HandleFunc("GET /view/uploads/main/{file}", sv.viewFile) // a visitor's, as above
	mux.HandleFunc("GET /view/{path...}", sv.viewFile)
	mux.HandleFunc("/mcp", sv.mcpEndpoint)
	mux.HandleFunc("GET /git/{repo...}", sv.gitDoor) // a space's history cloned (gitweb.go)
	mux.HandleFunc("POST /git/{repo...}", sv.gitDoor)
	sv.pageRoutes(mux)
	sv.helpRoutes(mux)
	sv.historyRoutes(mux)
	sv.guideProposalsRoutes(mux)
	sv.tasksRoutes(mux)
	sv.adminRoutes(mux)
	sv.signupRoutes(mux)
	sv.forgotRoutes(mux)
	sv.assistantRoutes(mux)
	sv.passwordRoutes(mux)
	sv.appearanceRoutes(mux)
	sv.emailRoutes(mux)
	sv.updatesRoutes(mux)
	sv.usageRoutes(mux)
	sv.oauthRoutes(mux)
	sv.importRoutes(mux)
	sv.gettingStartedRoutes(mux)
	sv.reportRoutes(mux)
	return mux
}

// emailExempt: the routes a user signed in without a confirmed mail
// address reaches where the wiki requires one (require-email, emailGate):
// the Notifications tab and what sets and confirms the address, signing
// out, their password (an account made with a temporary one changes it
// first), OAuth's pages, so an assistant can still be connected, and a
// problem report (report.go), which every signed-in user can send: whom the
// confirmation's mail doesn't reach has one to report. What
// needs no login (authExempt: /login, /logout, /public/ …) never has a
// session's user, so it is let through anyway. A new route is closed to
// them until it is listed here.
var emailExempt = map[string]bool{
	"GET /notifications": true, "POST /notifications": true,
	"POST /email": true, "POST /email/resend": true,
	"GET /email/confirm/{token}": true, "POST /email/confirm/{token}": true,
	"POST /logout": true, "GET /password": true, "POST /password": true,
	"GET /oauth/authorize": true, "POST /oauth/authorize": true,
	"POST /api/report": true,
}

// emailGate holds a user signed in in the browser who has no confirmed mail
// address, where the wiki requires one (NeedsEmail), to emailExempt's
// routes: a GET (or HEAD) of a page goes to the Notifications tab, which says why,
// anything else is refused (403). A request with an MCP token (byToken) is
// an assistant's, which goes on working; no session's user, nothing to hold.
func (sv *Server) emailGate(mux *http.ServeMux, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s := sv.wk.Store.Settings()
		if user := userOf(r); user.Name == "" || byToken(r) || !sv.wk.Store.NeedsEmail(s, s.Users[user.Name]) {
			next.ServeHTTP(w, r)
			return
		}
		if _, pattern := mux.Handler(r); emailExempt[pattern] {
			next.ServeHTTP(w, r)
			return
		}
		if (r.Method == "GET" || r.Method == "HEAD") && !strings.HasPrefix(r.URL.Path, "/api/") {
			http.Redirect(w, r, notificationsHref, http.StatusFound)
			return
		}
		http.Error(w, wiki.MsgEmailRequired.With().String(), http.StatusForbidden)
	})
}

// visitorRoutes: what a visitor of a public wiki (ZONE_PUBLIC; access.go)
// reaches, by route: the shared pages, their history, search and uploads
// (the main space's alone: /_assets/… and /uploads/main/…, never the rest
// of /uploads/).
// Everything else answers a visitor as it answers anyone not signed in
// where the wiki isn't public: with the way to sign in. So a new route is
// closed to visitors until it is listed here (tests/test_public.py probes
// each route). No route of tasks or notes is here: a visitor sees neither.
// What needs no login anyway (authExempt: /login, /signup, /public/ …)
// never comes this far.
var visitorRoutes = map[string]bool{
	"GET /{$}": true, "GET /page/{slug...}": true, "GET /api/page-preview/{slug...}": true,
	"GET /pages": true, "GET /api/pages-list": true, "GET /api/pages": true, "GET /folder/{path...}": true,
	"GET /search": true, "GET /api/search": true,
	"GET /history/{slug...}": true, "GET /revision/{rest...}": true, "GET /diff/{rest...}": true,
	"GET /_assets/{path...}": true, "GET /uploads/main/{file}": true, "GET /view/uploads/main/{file}": true, "GET /api/version": true,
	"GET /help": true, "GET /help/{name...}": true, "GET /help/screenshots/{file}": true,
}

// visitorEdits: what a visitor reaches besides, where the wiki is public to
// edit (ZONE_PUBLIC=edit): the editor, with its saves and its preview, a new
// page, a checkbox ticked on a page. Not uploads, renames, deletes or
// restores (spam, and what is lost), and nothing of tasks or notes.
var visitorEdits = map[string]bool{
	"GET /edit/{slug...}": true, "POST /api/save/{slug...}": true, "POST /api/page-hash/{slug...}": true,
	"GET /new": true, "POST /new": true, "POST /api/preview": true,
	"POST /api/toggle-checkbox/{slug...}": true,
}

// home: where / leads: the wiki's home page (main/index), and who isn't in the main
// space (its list narrowed, or off for all but its owners) to their
// personal space's home, the one space they are always in; a viewer, who
// has no private home, while nobody is in the main space to Spaces, which
// opens for them; anyone else
// (someone with no personal space) to the wiki's
// home page all the same, which answers them as a page that isn't there.
func (sv *Server) home(w http.ResponseWriter, r *http.Request) {
	user := userOf(r)
	if sv.wk.LeadsToSpaces(user) {
		http.Redirect(w, r, "/spaces", http.StatusFound)
		return
	}
	if !sv.wk.Access.Sees(place.Everyone(), user) && sv.wk.Access.PrivateFolder(user) != "" {
		http.Redirect(w, r, "/private", http.StatusFound)
		return
	}
	http.Redirect(w, r, "/page/"+place.Everyone().Home(), http.StatusFound)
}

// visitorGate lets a visitor through to the routes that are a visitor's
// (visitorRoutes, and visitorEdits where visitors edit), while the main
// space takes them in (its everyone); any other route, and every route
// while it doesn't, sends them to sign in, before the route runs.
func (sv *Server) visitorGate(mux *http.ServeMux, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user := userOf(r); user.Name == store.Visitor {
			_, pattern := mux.Handler(r)
			if !visitorRoutes[pattern] && !(sv.wk.Access.PublicMode() == store.PublicEdit && visitorEdits[pattern]) ||
				!sv.wk.Access.Sees(place.Everyone(), user) {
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
	http.Redirect(w, r, loginHref(r), http.StatusFound)
}

// loginHref: the login's address that comes back to what r asked: its
// path, and its query where a GET repeats it (the list, the words
// searched, what an MCP client asks at /oauth/authorize). Both as an
// address has them, so a "?" in a page's name begins no query; a
// backslash, which a browser sends as it is in a query and isLocalPath
// refuses, is encoded.
func loginHref(r *http.Request) string {
	next := r.URL.EscapedPath()
	if r.URL.RawQuery != "" && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
		next += "?" + strings.ReplaceAll(r.URL.RawQuery, `\`, "%5C")
	}
	return "/login?next=" + url.QueryEscape(next)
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
	"POST /appearance": true,                           // light or dark, a cookie of their browser
	"POST /watch":      true, "POST /watch/read": true, // what they watch and have seen of it: theirs, nothing of the wiki
	"POST /api/pin-space":       true, // the spaces pinned to their sidebar: kept with their watches
	"POST /api/pin-space-order": true, // and their order
	"POST /notifications":       true, // which mail they want: kept with their watches
	"POST /updates/read":        true, // the mentions of them read: kept with their watches
	"POST /updates/unread":      true, // and unread again
	"POST /tell/{slug...}":      true, // telling others of a page they read: kept in those users' watch files, nothing of the wiki
	"POST /api/report":          true, // a problem mailed to whoever runs Zonewiki: nothing of the wiki
	"POST /spaces/{space}/ask":  true, // telling a listed space's owners who asks to join: kept in their watch files, nothing of the wiki
	// a connection of their own, whose writing tools are refused; the other three carry no session
	"POST /oauth/authorize": true, "POST /oauth/token": true, "POST /oauth/register": true, "POST /oauth/revoke": true,
	"POST /assistant/connections/{id}/revoke": true, "POST /assistant/connections/{id}/change": true,
}

// viewerGate refuses a viewer's write (POST, PUT, PATCH, DELETE) to a
// route not in viewerWrites: 403, before the route runs.
func (sv *Server) viewerGate(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case "POST", "PUT", "PATCH", "DELETE":
			if sv.wk.Access.IsViewer(sv.wk.Store.Settings(), userOf(r).Name) {
				if _, pattern := mux.Handler(r); pattern != "" && !viewerWrites[pattern] {
					http.Error(w, wiki.MsgReadOnly.With().String(), http.StatusForbidden)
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
// itself only to someone signed in, everyone else (and anyone at all
// before the wiki has users) is pointed to the log.
func (sv *Server) apiHealth(w http.ResponseWriter, r *http.Request) {
	if msg := sv.wk.Store.SettingsError(); msg != "" {
		if _, ok, _, _ := sv.signedIn(sv.wk.Store.Settings(), r); !ok { // can't say: not signed in
			msg = settingsErrorSaid()
		}
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": msg})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// settingsErrorSaid: what is said of a settings error to whoever may not
// read it (it may name users): where to find it.
func settingsErrorSaid() string {
	return people.ConfigName() + " has an error, or a change Zonewiki doesn't take while it runs: see Zonewiki's log " +
		"(./run.sh logs), or run zonewiki config check"
}

// refusedAsSent: why the request is refused (403) for how the browser says
// it was sent, whatever it asks for: a write from another site, a link's
// ping, a part of a page asked of a route that gives none. "" when it
// isn't.
func refusedAsSent(mux *http.ServeMux, r *http.Request) string {
	if crossSite(r) && !oauthOpen(r.URL.Path) {
		return "Cross-site request refused"
	}
	if isPing(r) {
		return "A link's ping changes nothing"
	}
	if partOfPage(r) {
		if _, pattern := mux.Handler(r); !partRoutes[pattern] {
			return partRefused
		}
	}
	return ""
}

// checks runs the request checks before every route (Host, Origin, the
// login gate) and gives every response the page policy; mux has the routes,
// for the check that asks which it is (refusedAsSent).
//
//zone:complex 19
func (sv *Server) checks(mux *http.ServeMux, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w = &policyWriter{ResponseWriter: w, sv: sv}
		sv.wk.Spaces.ReloadSettings()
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
		if why := refusedAsSent(mux, r); why != "" {
			http.Error(w, why, http.StatusForbidden)
			return
		}
		limit := int64(bodyMax)
		importPost := r.URL.Path == "/import" && r.Method == "POST"
		switch {
		case r.URL.Path == "/api/upload":
			limit = sv.wk.Store.Settings().UploadLimit()
		case importPost:
			// A zip of notes, and the form's few fields (imports.go).
			limit = sv.wk.Store.Settings().UploadLimit() + wiki.ImportFormMax
		}
		switch {
		case r.ContentLength > limit && importPost:
			// The form again with why (importUpload), once the user is
			// known; the body is never read.
			r = r.WithContext(context.WithValue(r.Context(), importTooBigKey{}, true))
			r.Body = http.NoBody
		case r.ContentLength > limit:
			tooLargeError(w, limit)
			return
		default:
			r.Body = http.MaxBytesReader(w, r.Body, limit)
		}
		s := sv.wk.Store.Settings()
		if needsSetup(s) && !setupExempt(r) {
			// No users yet: nothing is shown or changed, and no token
			// works, before the first is set (setup.go). Before
			// tokenForFiles and the session check.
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
		} else if !sv.authExempt(r) {
			var ok bool
			if r, ok = sv.sessionRequest(w, r); !ok {
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// sessionRequest: r with who asks in its session, or a public wiki's
// visitor; false where it is answered already: a write from a page opened for
// another user (otherUsersPage), no one is signed in (toLogin), or no one
// can say whether its session was signed out (sessionUntold), on a public
// wiki too: the visitor's view would read as signed out.
func (sv *Server) sessionRequest(w http.ResponseWriter, r *http.Request) (*http.Request, bool) {
	// Before who asks is: a form's first field may take its time to come, and
	// the session may end meanwhile. No lock is held.
	named, names, err := pageNamed(r)
	if err != nil {
		unnamedRefused(w, err)
		return r, false
	}
	// The checks' look at the settings file was before the wait too.
	sv.wk.Spaces.ReloadSettings()
	s := sv.wk.Store.Settings() // the one set the request is let in under (letIn)
	user, ok, renew, err := sv.signedIn(s, r)
	if err != nil {
		sessionUntold(w)
		return r, false
	}
	if !ok {
		// A session ended without this browser signing out (elsewhere,
		// run out, its user removed), or its cookie ran out in the
		// browser, a public wiki's too (a visitor has no Spaces menu
		// or Tasks to order): the next person on it may not be that
		// user. The dead cookie stays: clearing it could race with a
		// sign-in's new one.
		forgetRemembered(w, r)
	}
	visitor := !ok && sv.wk.Access.PublicModeIn(s) != ""
	if visitor {
		// A public wiki: a visitor, for the routes visitorGate lets
		// them reach.
		user = store.Visitor
	}
	// Before the session is renewed and its user counted as active: a
	// refused write does neither.
	if names {
		if why, status := otherUsersPage(r, named, user, ok || visitor); why != "" {
			http.Error(w, why, status)
			return r, false
		}
	}
	switch {
	case ok:
		if renew {
			sv.renewSession(w, r)
		}
		sv.wk.Store.UsageActive(user)
	case !visitor:
		toLogin(w, r)
		return r, false
	}
	return withAsker(r, letIn(s, access.AsUser(user)), ""), true
}

// A request's body is at most bodyMax (a page, a task, an MCP call), an
// upload's upload-max (100 MB unless set; Settings.UploadLimit), an import's zip
// upload-max and its form (ImportFormMax): a bigger one
// gets 413 before it is read, or, sent without a length, a read error at
// the limit (tooLarge).
const bodyMax = pagefiles.TextMax

// tooLarge: err is a body read past its limit.
func tooLarge(err error) bool {
	var e *http.MaxBytesError
	return errors.As(err, &e)
}

// tooLargeError answers a body over limit with 413.
func tooLargeError(w http.ResponseWriter, limit int64) {
	http.Error(w, "Too large: at most "+store.FormatSize(limit), http.StatusRequestEntityTooLarge)
}

// bodyAgain: what was read of a request's body, and then its rest, as its
// body once more. Always an http.MaxBytesReader: of a form in any other body
// Go reads 10 MB at most, and fails past them as if it were too large. It sets
// no limit of its own, rest keeps the one it has (checks).
func bodyAgain(read []byte, rest io.ReadCloser) io.ReadCloser {
	return http.MaxBytesReader(nil, struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(read), rest), rest}, math.MaxInt64)
}

// formRead: r's form read, urlencoded or multipart, or answered why not: over
// the body's limit 413, any other that can't be read whole 400. For a route
// where a field left out means something (none, off, the default, everyone):
// PostFormValue alone drops the error, and a field not read reads as left out,
// even beside others that were. writesPages asks it for its routes. always: the
// fields the browser sends even when empty, where empty takes away what was
// set: a form without one isn't the browser's (400), and none is read as empty.
// A field sent as a file is in no form that comes here, and reads as left out
// too (400). Of a GET it reads the query, whose garbled filter r.URL.Query
// drops, for a route that would answer with more then.
func formRead(w http.ResponseWriter, r *http.Request, always ...string) bool {
	err := r.ParseForm()
	if err == nil {
		if err = r.ParseMultipartForm(32 << 20); errors.Is(err, http.ErrNotMultipart) {
			err = nil
		}
	}
	switch {
	case tooLarge(err):
		tooLargeError(w, bodyMax)
	case err != nil && (r.Method == http.MethodGet || r.Method == http.MethodHead): // a link followed, or an address typed
		http.Error(w, "This address can't be read: what follows its ? is garbled. Write a % there as %25 and a ; as %3B, or leave that part out.", http.StatusBadRequest)
	case err != nil, r.MultipartForm != nil && len(r.MultipartForm.File) > 0,
		slices.ContainsFunc(always, func(field string) bool { return !r.PostForm.Has(field) }):
		badRequestPage(w)
	default:
		return true
	}
	return false
}

// intArg: a query or form value as an int; ok false when missing or not an int.
func intArg(v string, present bool) (int, bool) {
	if !present {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	return n, err == nil
}

// formInt: a posted field as an int (intArg), urlencoded or multipart.
func formInt(r *http.Request, name string) (int, bool) {
	_ = r.ParseMultipartForm(32 << 20)
	_, present := r.PostForm[name]
	return intArg(r.PostForm.Get(name), present)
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
// /oauth/authorize, where its user allows it. /git/ takes a token alone
// (gitAsker), never a session; a clone is judged as its request begins,
// a pack's again once its body is read (Access.Clone). A share link's address
// is its own token, for as long as links are switched on (shareExempt).
func (sv *Server) authExempt(r *http.Request) bool {
	switch p := r.URL.Path; {
	case p == "/login", p == "/logout", p == "/mcp", p == "/api/health", p == "/setup", p == "/signup", p == "/password/forgot":
		return true
	case strings.HasPrefix(p, "/git/"):
		return true
	case strings.HasPrefix(p, "/welcome/"):
		return true // an invite or reset link: the person has no password yet (spaces' links.go)
	case oauthOpen(p):
		return true
	case strings.HasPrefix(p, "/public/"):
		return r.Method == "GET" || r.Method == "HEAD"
	}
	return sv.shareExempt(r)
}

// policyWriter gives a response the page policy's headers as it starts.
// It is an http.ResponseWriter: WriteHeader and Write set the headers
// first, and Unwrap gives the writer it wraps (http.ResponseController).
type policyWriter struct {
	http.ResponseWriter
	started bool
	sv      *Server // the server answering, whose policy it is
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

// gzipOK: a response writeJSON may gzip (takesGzip). Unwrap gives the
// writer it marks, for takesGzip and http.ResponseController.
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
func limitListener(l net.Listener, n int) *limited {
	return &limited{Listener: l, sem: make(chan struct{}, n)}
}

// limited: a net.Listener whose Accept waits while n connections are
// open (limitListener).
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

// shutDown: srv ends, for a minute at most. No connection is accepted any
// more, and those that were have 5 seconds to ask before srv.Shutdown, which
// closes one whose first request it hasn't read yet unanswered.
func (l *limited) shutDown(srv *http.Server) {
	l.Close()
	srv.SetKeepAlivesEnabled(false)
	for end := time.Now().Add(5 * time.Second); len(l.sem) > 0 && time.Now().Before(end); {
		time.Sleep(5 * time.Millisecond)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	srv.Shutdown(ctx)
}

// limitedConn: a connection limited accepted, whose Close frees its
// place, once.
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
