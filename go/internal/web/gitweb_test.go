package web

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// gitDoorSide: a wiki on the stores main, dev and garden (each its own
// repository with a commit) behind its doors, with clone on: alice owns
// dev and garden, which is ended; bob is in neither; carol, in dev, is
// disabled; vera, a viewer, reads dev. Tokens: alice's MCP token
// "alice-token" and read token "alice-read", bob's "bob-token", carol's
// "carol-token", vera's "vera-token". Skipped without git, or where
// the wiki is kept in another store.
type gitDoorSide struct {
	t  *testing.T
	wk *wiki.Wiki
	sv *Server
	h  http.Handler
}

func gitDoorWiki(t *testing.T) *gitDoorSide {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := wikitest.New(t, map[string]string{"main/a": "# A\n", "dev/b": "# B\n", "garden/c": "# C\n"})
	wikitest.OnSpaceStores(t, wk, "main", "dev", "garden")
	storetest.GitOn(t, wk.Store)
	wikitest.WithUsers(t, wk, "alice", "bob", "carol", "vera")
	s := wk.Store.Settings()
	s.Clone = true
	s.Users["alice"].MCPToken, s.Users["alice"].MCPReadToken = people.HashToken("alice-token"), people.HashToken("alice-read")
	s.Users["bob"].MCPToken = people.HashToken("bob-token")
	s.Users["carol"].MCPToken, s.Users["carol"].Disabled = people.HashToken("carol-token"), true
	s.Users["vera"].MCPToken, s.Users["vera"].Role = people.HashToken("vera-token"), people.RoleViewer
	gitDoorSpaceFile(t, wk, "dev", "members = alice:owns, carol:writes, vera:reads\n")
	gitDoorSpaceFile(t, wk, "garden", "members = alice:owns\nended = yes\n")
	// New's start looked at the settings just now: the first request
	// looks again at once, so it takes up the spaces' files above.
	wikitest.Set(t, &people.ReloadEvery, 0)
	sv := web(wk)
	return &gitDoorSide{t: t, wk: wk, sv: sv, h: sv.NewHandler()}
}

// gitDoorSpaceFile: the made space name's file with text (taken up at
// the next request: the checks reload what changed).
func gitDoorSpaceFile(t *testing.T, wk *wiki.Wiki, name, text string) {
	t.Helper()
	p := wk.Store.StatePath(people.SpaceFilesDir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// do: one request through the whole handler, with token as Basic auth's
// password ("" none), header added, body sent.
func (d *gitDoorSide) do(method, target, token string, header http.Header, body string) *httptest.ResponseRecorder {
	d.t.Helper()
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	r.Host = "localhost"
	for k, v := range header {
		r.Header[k] = v
	}
	if token != "" {
		r.SetBasicAuth("git", token)
	}
	w := httptest.NewRecorder()
	d.h.ServeHTTP(w, r)
	return w
}

// gitDoorRefs, gitDoorPackType: the advertisement's address of key, and
// the header a pack's request carries.
func gitDoorRefs(key string) string { return "/git/" + key + "/info/refs?service=git-upload-pack" }

var gitDoorPackType = http.Header{"Content-Type": {gitPackRequest}}

// gitDoorSame: got is want, status, headers and body byte for byte.
func gitDoorSame(t *testing.T, what string, got, want *httptest.ResponseRecorder) {
	t.Helper()
	if got.Code != want.Code || !maps.EqualFunc(got.Header(), want.Header(), func(a, b []string) bool { return strings.Join(a, "\n") == strings.Join(b, "\n") }) ||
		!bytes.Equal(got.Body.Bytes(), want.Body.Bytes()) {
		t.Errorf("%s: %d %v %q, want %d %v %q", what, got.Code, got.Header(), got.Body, want.Code, want.Header(), want.Body)
	}
}

// gitDoorRefused: the advertisement refusing a clone with why.
func gitDoorRefused(t *testing.T, why string) string {
	t.Helper()
	var b bytes.Buffer
	if err := store.CloneRefused(&b, why); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// gitDoorRefusedAs: the refusal with why as the answer of kind gives
// it: the advertisement's (gitRefsType), or a pack's ERR pkt alone.
func gitDoorRefusedAs(t *testing.T, kind, why string) string {
	t.Helper()
	if kind == gitRefsType {
		return gitDoorRefused(t, why)
	}
	var b bytes.Buffer
	if err := store.ClonePackRefused(&b, why); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// No token, the same 401 on every path under /git/, before anything is
// looked up: a real space, a made-up one, a path that is neither route.
func TestGitDoorNoAuth401(t *testing.T) {
	d := gitDoorWiki(t)
	want := d.do("GET", gitDoorRefs("dev"), "", nil, "")
	if want.Code != http.StatusUnauthorized || want.Header().Get("WWW-Authenticate") != `Basic realm="Zonewiki"` ||
		want.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("no token: %d %v", want.Code, want.Header())
	}
	gitDoorSame(t, "a made-up space", d.do("GET", gitDoorRefs("nosuch"), "", nil, ""), want)
	gitDoorSame(t, "neither route", d.do("GET", "/git/dev/objects/info/packs", "", nil, ""), want)
	gitDoorSame(t, "a pack", d.do("POST", "/git/dev/git-upload-pack", "", gitDoorPackType, "0000"), want)
	gitDoorSame(t, "receive-pack", d.do("POST", "/git/nosuch/git-receive-pack", "", nil, ""), want)
}

// A wrong token gets the same 401 as none, counted against the client as
// at /mcp: once it has guessed too often, 429 with Retry-After, the right
// token too, while it waits. A header that is no token at all counts.
func TestGitDoorWrongToken401Then429(t *testing.T) {
	d := gitDoorWiki(t)
	none := d.do("GET", gitDoorRefs("dev"), "", nil, "")
	gitDoorSame(t, "a wrong token", d.do("GET", gitDoorRefs("dev"), "wrong", nil, ""), none)
	gitDoorSame(t, "no Basic or Bearer", d.do("GET", gitDoorRefs("dev"), "", http.Header{"Authorization": {"Token x"}}, ""), none)
	var w *httptest.ResponseRecorder
	for range 50 {
		if w = d.do("GET", gitDoorRefs("dev"), "wrong", nil, ""); w.Code != http.StatusUnauthorized {
			break
		}
	}
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" {
		t.Fatalf("after many wrong tokens: %d %v", w.Code, w.Header())
	}
	if w := d.do("GET", gitDoorRefs("dev"), "alice-token", nil, ""); w.Code != http.StatusTooManyRequests {
		t.Errorf("the right token while the client waits: %d", w.Code)
	}
}

// With a right token, whatever isn't a clone of a space the asker clones
// is one answer, byte for byte: a made-up space, one they aren't in, clone
// switched off, a path that is neither route, the dumb protocol's
// info/refs, receive-pack, another content type, HEAD, a key escaped or
// spelled otherwise, and a browser in sharing mode.
func TestGitDoorNotThereTwins(t *testing.T) {
	d := gitDoorWiki(t)
	if w := d.do("GET", gitDoorRefs("dev"), "alice-token", nil, ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "refs/heads/") {
		t.Fatalf("alice's clone of dev: %d %q", w.Code, w.Body)
	}
	want := d.do("GET", gitDoorRefs("nosuch"), "alice-token", nil, "")
	if want.Code != http.StatusNotFound || want.Body.String() != "Not Found\n" || want.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("a made-up space: %d %v %q", want.Code, want.Header(), want.Body)
	}
	sharing := http.Header{"Cookie": {sharingCookie + "=1"}}
	for _, c := range []struct {
		what, method, target, token string
		header                      http.Header
	}{
		{"a space bob isn't in", "GET", gitDoorRefs("dev"), "bob-token", nil},
		{"its pack", "POST", "/git/dev/git-upload-pack", "bob-token", gitDoorPackType},
		{"a made-up space's pack", "POST", "/git/nosuch/git-upload-pack", "alice-token", gitDoorPackType},
		{"a file of the repository", "GET", "/git/dev/HEAD", "alice-token", nil},
		{"objects", "GET", "/git/dev/objects/info/packs", "alice-token", nil},
		{"the dumb protocol", "GET", "/git/dev/info/refs", "alice-token", nil},
		{"another service", "GET", "/git/dev/info/refs?service=git-receive-pack", "alice-token", nil},
		{"a service and more", "GET", "/git/dev/info/refs?service=git-upload-pack&x=1", "alice-token", nil},
		{"receive-pack", "POST", "/git/dev/git-receive-pack", "alice-token", http.Header{"Content-Type": {"application/x-git-receive-pack-request"}}},
		{"another content type", "POST", "/git/dev/git-upload-pack", "alice-token", http.Header{"Content-Type": {"text/plain"}}},
		{"HEAD", "HEAD", gitDoorRefs("dev"), "alice-token", nil},
		{"another case", "GET", gitDoorRefs("Dev"), "alice-token", nil},
		{"a trailing .git", "GET", gitDoorRefs("dev.git"), "alice-token", nil},
		{"escaped", "GET", gitDoorRefs("%64ev"), "alice-token", nil},
		{"no key", "GET", "/git/info/refs?service=git-upload-pack", "alice-token", nil},
		{"the sharing cookie", "GET", gitDoorRefs("dev"), "alice-token", sharing},
		{"the sharing cookie, a pack", "POST", "/git/dev/git-upload-pack", "alice-token", http.Header{"Cookie": sharing["Cookie"], "Content-Type": gitDoorPackType["Content-Type"]}},
	} {
		w := d.do(c.method, c.target, c.token, c.header, "0000")
		if c.method == "HEAD" {
			if w.Code != want.Code {
				t.Errorf("%s: %d", c.what, w.Code)
			}
			continue
		}
		gitDoorSame(t, c.what, w, want)
	}
	d.wk.Store.Settings().Clone = false
	gitDoorSame(t, "clone off", d.do("GET", gitDoorRefs("dev"), "alice-token", nil, ""), want)
}

// A space its member clones no more (ended) answers the refusal in
// git's words, on either request each in its own form: the
// advertisement's, and the ERR pkt alone of a pack's answer.
func TestGitDoorClosedErr(t *testing.T) {
	d := gitDoorWiki(t)
	why := "this space is ended: its history can't be cloned"
	for kind, w := range map[string]*httptest.ResponseRecorder{gitRefsType: d.do("GET", gitDoorRefs("garden"), "alice-token", nil, ""),
		gitPackType: d.do("POST", "/git/garden/git-upload-pack", "alice-token", gitDoorPackType, "0000")} {
		if w.Code != http.StatusOK || w.Header().Get("Content-Type") != kind || w.Body.String() != gitDoorRefusedAs(t, kind, why) ||
			w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("ended: %d %v %q", w.Code, w.Header(), w.Body)
		}
	}
	if w := d.do("GET", gitDoorRefs("garden"), "bob-token", nil, ""); w.Code != http.StatusNotFound {
		t.Errorf("ended, to one not in it: %d %q", w.Code, w.Body)
	}
}

// A repository the store won't serve (its HEAD on no branch) answers the
// refusal "can't be cloned now", on either request; the cause stays in
// the log.
func TestGitDoorStoreRefusalErr(t *testing.T) {
	d := gitDoorWiki(t)
	dir := filepath.Join(d.wk.Store.Cfg.Data, "dev")
	out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", dir, "update-ref", "--no-deref", "HEAD", strings.TrimSpace(string(out))).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	why := "this space's history can't be cloned now"
	for kind, w := range map[string]*httptest.ResponseRecorder{gitRefsType: d.do("GET", gitDoorRefs("dev"), "alice-token", nil, ""),
		gitPackType: d.do("POST", "/git/dev/git-upload-pack", "alice-token", gitDoorPackType, "0000")} {
		if w.Code != http.StatusOK || w.Header().Get("Content-Type") != kind || w.Body.String() != gitDoorRefusedAs(t, kind, why) {
			t.Errorf("HEAD detached: %d %v %q", w.Code, w.Header(), w.Body)
		}
	}
}

// Once part of an answer has gone out, a failure ends it there: no
// refusal is written after it, whatever the error; before it, the store's
// refusal is told, and a repository that isn't there is the 404 twin.
func TestGitDoorFailedMidwayEndsThere(t *testing.T) {
	for _, err := range []error{errors.New("git upload-pack failed"), store.ErrCloneRefused, store.ErrCloneNotServed, store.ErrCloneNotThere} {
		w := httptest.NewRecorder()
		out := newGitFlusher(w, true)
		n, _ := out.Write([]byte("0008NAK\n"))
		gitEnded(w, out, int64(n), err)
		if w.Body.String() != "0008NAK\n" || w.Code != http.StatusOK {
			t.Errorf("%v after a write: %d %q", err, w.Code, w.Body)
		}
	}
	w := httptest.NewRecorder()
	gitEnded(w, newGitFlusher(w, true), 0, errors.New("git upload-pack answered nothing"))
	if w.Body.String() != gitDoorRefusedAs(t, gitPackType, "this space's history can't be cloned now") {
		t.Errorf("a failure before a write: %q", w.Body)
	}
	w = httptest.NewRecorder()
	gitEnded(w, newGitFlusher(w, true), 0, store.ErrCloneNotThere)
	if w.Code != http.StatusNotFound || w.Body.String() != "Not Found\n" {
		t.Errorf("not there before a write: %d %q", w.Code, w.Body)
	}
}

// A disabled user's token is no way in, though carol is in dev: the 401
// of a wrong token, byte for byte.
func TestGitDoorDisabledUser401(t *testing.T) {
	d := gitDoorWiki(t)
	gitDoorSame(t, "a disabled user's token", d.do("GET", gitDoorRefs("dev"), "carol-token", nil, ""), d.do("GET", gitDoorRefs("dev"), "", nil, ""))
}

// A session is no way in: alice's session cookie alone gets the 401.
func TestGitDoorNoSessionWay(t *testing.T) {
	d := gitDoorWiki(t)
	cookie := http.Header{"Cookie": {gateSession(t, d.wk, "alice").String()}}
	if w := d.do("GET", gitDoorRefs("dev"), "", cookie, ""); w.Code != http.StatusUnauthorized {
		t.Errorf("a session alone: %d %q", w.Code, w.Body)
	}
	if w := d.do("GET", gitDoorRefs("dev"), "wrong", cookie, ""); w.Code != http.StatusUnauthorized {
		t.Errorf("a session and a wrong token: %d %q", w.Code, w.Body)
	}
}

// Every kind of token gives at /git/, as Basic auth's password or as a
// bearer token, the asker it gives at /mcp: an MCP token, a read token and
// a connection's access token; a disabled user's token and an upload
// ticket give none.
func TestTokenAskerSameAsMCP(t *testing.T) {
	d := gitDoorWiki(t)
	only := []string{"dev"}
	grant, _, err := d.wk.Access.NewGrant("alice", "Claude", "", "claude.ai", access.Less{Spaces: &only}, func(string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	ticket := d.wk.Shared.NewUploadTicket(shared.UploadTicket{User: access.AsUser("alice"), Handed: shared.Handed{Token: people.HashToken("alice-token")}, Name: "a.png"})
	n := 0
	for _, c := range []struct {
		token string
		ok    bool
	}{{"alice-token", true}, {"alice-read", true}, {grant.Access, true}, {"carol-token", false}, {ticket, false}, {"", false}} {
		n++
		mcp := httptest.NewRequest("POST", "/mcp", nil)
		mcp.Header.Set("Authorization", "Bearer "+c.token)
		user, via, _, ok := d.sv.mcpAuthorized(mcp)
		if ok != c.ok {
			t.Errorf("%.12q at /mcp: %v", c.token, ok)
		}
		basic := httptest.NewRequest("GET", gitDoorRefs("dev"), nil)
		basic.SetBasicAuth("anyone", c.token)
		bearer := httptest.NewRequest("GET", gitDoorRefs("dev"), nil)
		bearer.Header.Set("Authorization", "Bearer "+c.token)
		for i, r := range []*http.Request{basic, bearer} {
			r.RemoteAddr = fmt.Sprintf("192.0.2.%d:1234", 10*n+i) // each a client of its own: wrong ones aren't throttled
			w := httptest.NewRecorder()
			got, gok := d.sv.gitAsker(w, r)
			if gok != c.ok || gok && (!reflect.DeepEqual(userOf(got), user) || viaOf(got) != via) {
				t.Errorf("%.12q at /git/ (%s): %v %+v %q, want %v %+v %q", c.token, r.Header.Get("Authorization")[:5], gok, userOf(got), viaOf(got), c.ok, user, via)
			}
			if !gok && w.Code != http.StatusUnauthorized {
				t.Errorf("%.12q at /git/: %d", c.token, w.Code)
			}
		}
	}
	if user, _, _, ok := d.sv.tokenAsker("alice-read"); !ok || !user.ReadOnly || user.Name != "alice" {
		t.Errorf("the read token: %+v %v", user, ok)
	}
	if _, ok := d.sv.takeUploadTicket(func() *http.Request {
		r := httptest.NewRequest("POST", "/api/upload", nil)
		r.Header.Set("Authorization", "Bearer "+ticket)
		return r
	}()); !ok {
		t.Errorf("the ticket was spent at /git/")
	}
}

// Each write of a clone's answer is flushed: what git wrote first (a
// keepalive) reaches the client while the rest is still to come.
func TestGitDoorFlushes(t *testing.T) {
	release := make(chan struct{})
	sv := web(wikitest.New(t, nil)) // here: a t.Fatal in making it ends the test, not the handler's goroutine
	srv := httptest.NewServer(noStalls(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		out := newGitFlusher(&policyWriter{ResponseWriter: w, sv: sv}, true)
		_, _ = out.Write([]byte("0005\x02"))
		<-release
		_, _ = out.Write([]byte("0000"))
	})))
	defer srv.Close()
	defer close(release)
	first := make(chan string, 1)
	go func() {
		// Without a flush not even the status reaches the client before
		// the handler ends, so the request itself waits.
		resp, err := srv.Client().Get(srv.URL)
		if err != nil {
			first <- err.Error()
			return
		}
		defer resp.Body.Close()
		b := make([]byte, 5)
		_, _ = io.ReadFull(bufio.NewReader(resp.Body), b)
		first <- string(b)
	}()
	select {
	case got := <-first:
		if got != "0005\x02" {
			t.Errorf("first: %q", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the first write didn't reach the client before the answer ended")
	}
}

// Through a real git over HTTP: alice clones dev, and the clone holds its
// branch, and so do alice's read token and vera's, a viewer's (the gates
// let a read-only asker's POST of a pack through); an ended space's
// clone fails with git's "remote error" and the words, and so does a
// clone with --shallow-exclude, which the pack's refusal tells (git
// prints an ERR pkt there too); bob's clone of dev fails as a space that
// isn't there.
func TestGitDoorRealClone(t *testing.T) {
	d := gitDoorWiki(t)
	srv := httptest.NewServer(d.h)
	defer srv.Close()
	home := t.TempDir()
	clone := func(token, key string, flags ...string) (string, error) {
		dir := filepath.Join(t.TempDir(), "clone")
		url := strings.Replace(srv.URL, "http://", "http://git:"+token+"@", 1) + "/git/" + key
		cmd := exec.Command("git", append(append([]string{"clone"}, flags...), url, dir)...)
		cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0"}
		out, err := cmd.CombinedOutput()
		return dir + "\n" + string(out), err
	}
	out, err := clone("alice-token", "dev")
	if err != nil {
		t.Fatalf("alice's clone of dev: %v %s", err, out)
	}
	dir, _, _ := strings.Cut(out, "\n")
	if b, err := os.ReadFile(filepath.Join(dir, "b.md")); err != nil || string(b) != "# B\n" {
		t.Errorf("the clone's b.md: %q %v", b, err)
	}
	for _, token := range []string{"alice-read", "vera-token"} {
		if out, err := clone(token, "dev"); err != nil {
			t.Errorf("the clone of dev with %s: %v %s", token, err, out)
		}
	}
	if out, err := clone("alice-token", "garden"); err == nil || !strings.Contains(out, "remote error: this space is ended: its history can't be cloned") {
		t.Errorf("the ended space: %v %s", err, out)
	}
	if out, err := clone("alice-token", "dev", "--shallow-exclude=main"); err == nil || !strings.Contains(out, "remote error: "+store.MsgCloneNotServed.With().String()) {
		t.Errorf("a clone with --shallow-exclude: %v %s", err, out)
	}
	if out, err := clone("bob-token", "dev"); err == nil || !strings.Contains(out, "not found") {
		t.Errorf("bob's clone of dev: %v %s", err, out)
	}
}
