package web

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
)

// gitLimitsWant: the pack's request of key's whole branch as git sends
// it (its tip wanted, nothing had), and the tip.
func gitLimitsWant(t *testing.T, d *gitDoorSide, key string) (body, tip string) {
	t.Helper()
	out, err := exec.Command("git", "-C", filepath.Join(d.wk.Store.Cfg.Data, key), "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	tip = strings.TrimSpace(string(out))
	first := "want " + tip + " ofs-delta\n"
	return gitLimitsPkt(first) + "0000" + gitLimitsPkt("done\n"), tip
}

// gitLimitsPkt: s as one pkt-line.
func gitLimitsPkt(s string) string {
	const hex = "0123456789abcdef"
	n := len(s) + 4
	return string([]byte{hex[n>>12&15], hex[n>>8&15], hex[n>>4&15], hex[n&15]}) + s
}

// gitLimitsHeld: a pack's request of key's branch with token through d's
// handler, its body held open: it returns once the door reads the body
// (its slot is taken then, and the judge said yes), and release sends
// the rest and gives the answer. An answer before the body is read
// fails the test.
func gitLimitsHeld(t *testing.T, d *gitDoorSide, key, token string) (release func() *httptest.ResponseRecorder) {
	t.Helper()
	body, _ := gitLimitsWant(t, d, key)
	pr, pw := io.Pipe()
	r := httptest.NewRequest("POST", "/git/"+key+"/git-upload-pack", pr)
	r.Host, r.Header = "localhost", gitDoorPackType.Clone()
	r.SetBasicAuth("git", token)
	w, done := httptest.NewRecorder(), make(chan struct{})
	go func() {
		defer close(done)
		d.h.ServeHTTP(w, r)
	}()
	read := make(chan error, 1)
	go func() {
		_, err := pw.Write([]byte(body[:4])) // returns once the door reads it
		read <- err
	}()
	select {
	case err := <-read:
		if err != nil {
			t.Fatal(err)
		}
	case <-done:
		pw.Close()
		t.Fatalf("answered without reading the pack's request: %d %q", w.Code, w.Body)
	}
	return func() *httptest.ResponseRecorder {
		_, _ = pw.Write([]byte(body[4:]))
		pw.Close()
		<-done
		return w
	}
}

// gitLimitsPacked: w is a pack's answer, not a refusal.
func gitLimitsPacked(t *testing.T, what string, w *httptest.ResponseRecorder) {
	t.Helper()
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != gitPackType || !strings.HasPrefix(w.Body.String(), "0008NAK\n") {
		t.Errorf("%s: %d %v %.60q", what, w.Code, w.Header(), w.Body)
	}
}

// Two packs at once in the whole wiki, one per user: a second of
// alice's (with her read token too) waits with 429 and Retry-After, an
// advertisement takes no slot, vera's pack takes the second, and while
// both are taken bob gets the 429 too, whatever he asks for (byte for
// byte the same for a space that isn't there). A pack
// that ended gives its slot back.
func TestGitDoorSlots(t *testing.T) {
	t.Parallel()
	d := gitDoorWiki(t)
	body, _ := gitLimitsWant(t, d, "dev")
	waits := func(what string, w *httptest.ResponseRecorder) {
		t.Helper()
		if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" {
			t.Errorf("%s: %d %v %q, want 429 with Retry-After", what, w.Code, w.Header(), w.Body)
		}
	}
	alice := gitLimitsHeld(t, d, "dev", "alice-token")
	waits("alice's second pack", d.do("POST", "/git/dev/git-upload-pack", "alice-token", gitDoorPackType, body))
	waits("alice's read token's pack", d.do("POST", "/git/dev/git-upload-pack", "alice-read", gitDoorPackType, body))
	if w := d.do("GET", gitDoorRefs("dev"), "alice-token", nil, ""); w.Code != http.StatusOK {
		t.Errorf("alice's advertisement beside her pack: %d %q", w.Code, w.Body)
	}
	vera := gitLimitsHeld(t, d, "dev", "vera-token")
	bobs := d.do("POST", "/git/dev/git-upload-pack", "bob-token", gitDoorPackType, body)
	waits("bob's pack with both slots taken", bobs)
	gitDoorSame(t, "bob's 429 for a space that isn't there", d.do("POST", "/git/nope/git-upload-pack", "bob-token", gitDoorPackType, body), bobs)
	gitLimitsPacked(t, "alice's held pack", alice())
	gitLimitsPacked(t, "alice's pack after hers ended", d.do("POST", "/git/dev/git-upload-pack", "alice-token", gitDoorPackType, body))
	if w := d.do("POST", "/git/dev/git-upload-pack", "bob-token", gitDoorPackType, body); w.Code != http.StatusNotFound {
		t.Errorf("bob's pack with a slot free: %d %q", w.Code, w.Body)
	}
	gitLimitsPacked(t, "vera's held pack", vera())
}

// gitLimitsGzip: b gzipped.
func gitLimitsGzip(t *testing.T, b []byte) string {
	t.Helper()
	var buf bytes.Buffer
	z := gzip.NewWriter(&buf)
	if _, err := z.Write(b); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

// A gzipped request (git's for a long list of haves) is unpacked: its
// pack comes; unpacked past bodyMax, or as sent past it, 413. Another
// encoding is 415, and a body that isn't gzip at all 400, the same bytes
// for a space alice clones and one that isn't there.
func TestGitDoorGzipBody(t *testing.T) {
	t.Parallel()
	d := gitDoorWiki(t)
	body, _ := gitLimitsWant(t, d, "dev")
	gz := http.Header{"Content-Type": {gitPackRequest}, "Content-Encoding": {"gzip"}}
	gitLimitsPacked(t, "a gzipped request", d.do("POST", "/git/dev/git-upload-pack", "alice-token", gz, gitLimitsGzip(t, []byte(body))))
	tooLong := append([]byte(body), make([]byte, bodyMax)...)
	for what, w := range map[string]*httptest.ResponseRecorder{
		"unpacked past bodyMax": d.do("POST", "/git/dev/git-upload-pack", "alice-token", gz, gitLimitsGzip(t, tooLong)),
		"sent past bodyMax":     d.do("POST", "/git/dev/git-upload-pack", "alice-token", gitDoorPackType, string(tooLong)),
	} {
		if w.Code != http.StatusRequestEntityTooLarge {
			t.Errorf("%s: %d %.80q, want 413", what, w.Code, w.Body)
		}
	}
	for enc, code := range map[string]int{"br": http.StatusUnsupportedMediaType, "x-gzip": http.StatusUnsupportedMediaType, "gzip": http.StatusBadRequest} {
		h := http.Header{"Content-Type": {gitPackRequest}, "Content-Encoding": {enc}}
		dev := d.do("POST", "/git/dev/git-upload-pack", "alice-token", h, body)
		if dev.Code != code {
			t.Errorf("%s: %d %q, want %d", enc, dev.Code, dev.Body, code)
		}
		gitDoorSame(t, enc+" to a space that isn't there", d.do("POST", "/git/nope/git-upload-pack", "alice-token", h, body), dev)
	}
}

// A gzip stream broken past its header (cut short, a wrong checksum) is
// a bad request, as a broken header is, and writes no log line: nothing
// ran.
func TestGitDoorGzipBroken(t *testing.T) {
	d := gitDoorWiki(t)
	body, _ := gitLimitsWant(t, d, "dev")
	gz := gitLimitsGzip(t, []byte(body))
	badSum := []byte(gz)
	badSum[len(badSum)-8] ^= 0xff // the CRC-32 of the trailer
	h := http.Header{"Content-Type": {gitPackRequest}, "Content-Encoding": {"gzip"}}
	logged := serverStateStderr(t, func() {
		for what, b := range map[string]string{"cut short": gz[:len(gz)-12], "wrong checksum": string(badSum)} {
			if w := d.do("POST", "/git/dev/git-upload-pack", "alice-token", h, b); w.Code != http.StatusBadRequest {
				t.Errorf("%s: %d %q, want 400", what, w.Code, w.Body)
			}
		}
	})
	if lines := gitLimitsLines(logged); len(lines) != 0 {
		t.Errorf("broken gzip logged:\n%s", logged)
	}
}

// A refusal of a pack's request is the ERR pkt alone, as the answer's
// first line: a request asking what isn't served (deepen-not, git's
// --shallow-exclude) is told so.
func TestGitDoorPackRefusedErr(t *testing.T) {
	t.Parallel()
	d := gitDoorWiki(t)
	_, tip := gitLimitsWant(t, d, "dev")
	refused := func(why string) string {
		var b bytes.Buffer
		if err := store.ClonePackRefused(&b, why); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	notServed := gitLimitsPkt("want "+tip+" ofs-delta shallow deepen-not\n") + gitLimitsPkt("deepen-not refs/heads/main\n") + "0000"
	for what, c := range map[string]struct{ w, want string }{
		"deepen-not": {d.do("POST", "/git/dev/git-upload-pack", "alice-token", gitDoorPackType, notServed).Body.String(), store.MsgCloneNotServed.With().String()},
	} {
		if c.w != refused(c.want) {
			t.Errorf("%s: %q, want %q", what, c.w, refused(c.want))
		}
	}
	if w := d.do("POST", "/git/dev/git-upload-pack", "alice-token", gitDoorPackType, notServed); w.Header().Get("Content-Type") != gitPackType || w.Code != http.StatusOK {
		t.Errorf("deepen-not: %d %v", w.Code, w.Header())
	}
}

// One log line per pack (who, through which connection, which store,
// bytes, seconds, how it ended), one per failed run, none for a refusal
// (401, 404, an ended space) or an advertisement; never a token, the
// Authorization header or what the request's body said (a want's id, a
// deepen's argument, which git would echo).
func TestGitDoorLogLines(t *testing.T) {
	d := gitDoorWiki(t)
	body, tip := gitLimitsWant(t, d, "dev")
	only := []string{"dev"}
	grant, _, err := d.wk.Access.NewGrant("alice", "Claude", "", "claude.ai", access.Less{Spaces: &only}, func(string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	logged := serverStateStderr(t, func() {
		d.do("GET", gitDoorRefs("dev"), "", nil, "")
		d.do("POST", "/git/dev/git-upload-pack", "wrong-token", gitDoorPackType, body)
		d.do("POST", "/git/dev/git-upload-pack", "bob-token", gitDoorPackType, body)
		d.do("POST", "/git/garden/git-upload-pack", "alice-token", gitDoorPackType, body)
		d.do("GET", gitDoorRefs("dev"), "alice-token", nil, "")
	})
	if lines := gitLimitsLines(logged); len(lines) != 0 {
		t.Errorf("refusals and an advertisement logged:\n%s", logged)
	}
	logged = serverStateStderr(t, func() {
		d.do("POST", "/git/dev/git-upload-pack", grant.Access, gitDoorPackType, body)
		d.do("POST", "/git/dev/git-upload-pack", "alice-token", gitDoorPackType, gitLimitsPkt("want secret-word\n")+"0000")
		deepen := gitLimitsPkt("want "+tip+" ofs-delta shallow\n") + gitLimitsPkt("deepen 1 secret-word, done\n") + "0000"
		if w := d.do("POST", "/git/dev/git-upload-pack", "alice-token", gitDoorPackType, deepen); strings.Contains(w.Body.String(), "secret") {
			t.Errorf("a crafted deepen's answer: %q", w.Body)
		}
	})
	lines := gitLimitsLines(logged)
	if len(lines) != 3 || !strings.Contains(lines[2], `"deepen"`) || !strings.Contains(lines[0], `clone of "dev" by "alice" via "Claude": `) ||
		!strings.Contains(lines[0], " bytes in ") || !strings.HasSuffix(lines[0], ", done") ||
		!strings.Contains(lines[1], `clone of "dev" by "alice": `) || !strings.Contains(lines[1], "a want the branch doesn't reach") {
		t.Errorf("two packs logged:\n%s", logged)
	}
	for _, secret := range []string{grant.Access, "alice-token", "Basic", "Authorization", tip, "secret"} {
		if strings.Contains(logged, secret) {
			t.Errorf("the log holds %.12q:\n%s", secret, logged)
		}
	}
}

// gitLimitsLines: the door's lines of the log logged, those of a clone
// (the rest is the wiki's taking up its settings).
func gitLimitsLines(logged string) []string {
	var lines []string
	for _, l := range strings.Split(logged, "\n") {
		if strings.Contains(l, "clone") {
			lines = append(lines, l)
		}
	}
	return lines
}

// gitLimitsGone: a response whose client is gone: every write fails.
type gitLimitsGone struct{ *httptest.ResponseRecorder }

func (gitLimitsGone) Write([]byte) (int, error) { return 0, errors.New("the client is gone") }

// A client gone while its pack is sent stops the run (the write's error
// ends git): the request ends, its line says how, and its slot is free
// for the next pack.
func TestGitDoorClientGoneStopsGit(t *testing.T) {
	d := gitDoorWiki(t)
	body, _ := gitLimitsWant(t, d, "dev")
	logged := serverStateStderr(t, func() {
		r := httptest.NewRequest("POST", "/git/dev/git-upload-pack", strings.NewReader(body))
		r.Host, r.Header = "localhost", gitDoorPackType.Clone()
		r.SetBasicAuth("git", "alice-token")
		d.h.ServeHTTP(gitLimitsGone{httptest.NewRecorder()}, r)
	})
	if lines := gitLimitsLines(logged); len(lines) != 1 || !strings.Contains(lines[0], `clone of "dev" by "alice": `) || !strings.Contains(lines[0], "the client is gone") {
		t.Errorf("the gone client's pack logged:\n%s", logged)
	}
	gitLimitsPacked(t, "the next pack", d.do("POST", "/git/dev/git-upload-pack", "alice-token", gitDoorPackType, body))
}

// A pack's request whose body stops coming after its first bytes, over a
// real connection, holds its slot only gitBodyWait (here short), not as
// long as the connection lives: it is refused, its log line names no
// address, and alice's next pack gets the slot.
func TestGitDoorBodyWait(t *testing.T) {
	d := gitDoorWiki(t)
	old := gitBodyWait
	gitBodyWait = 200 * time.Millisecond
	t.Cleanup(func() { gitBodyWait = old })
	body, _ := gitLimitsWant(t, d, "dev")
	srv := httptest.NewServer(d.h)
	t.Cleanup(srv.Close)
	logged := serverStateStderr(t, func() { gitLimitsStalled(t, srv.Listener.Addr().String(), body) })
	if lines := gitLimitsLines(logged); len(lines) != 1 || !strings.Contains(lines[0], errGitBodyGone.Error()) || strings.Contains(logged, "127.0.0.1") {
		t.Errorf("the stalled body logged:\n%s", logged)
	}
	gitLimitsPacked(t, "alice's pack after the stalled one", d.do("POST", "/git/dev/git-upload-pack", "alice-token", gitDoorPackType, body))
}

// gitLimitsStalled: alice's pack's request of body to the server at
// addr, sent up to its first 4 bytes, then nothing; its answer must come
// within 20 gitBodyWait, and be no pack.
func gitLimitsStalled(t *testing.T, addr, body string) {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, _ = fmt.Fprintf(c, "POST /git/dev/git-upload-pack HTTP/1.1\r\nHost: localhost\r\nAuthorization: Basic %s\r\n"+
		"Content-Type: %s\r\nContent-Length: %d\r\n\r\n%s",
		base64.StdEncoding.EncodeToString([]byte("git:alice-token")), gitPackRequest, len(body), body[:4])
	_ = c.SetReadDeadline(time.Now().Add(20 * gitBodyWait))
	w, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		t.Fatalf("no answer to the stalled body within %v: %v", 20*gitBodyWait, err)
	}
	if got, _ := io.ReadAll(w.Body); strings.Contains(string(got), "NAK") {
		t.Errorf("the stalled body's answer: %d %q", w.StatusCode, got)
	}
}

// A pack whose token was replaced, or whose connection was revoked, while
// its request's body was awaited isn't sent: the answer is the not-there
// twin, as for a space closed meanwhile.
func TestGitDoorPackOfATokenNoMoreIsNotThere(t *testing.T) {
	t.Parallel()
	d := gitDoorWiki(t)
	body, _ := gitLimitsWant(t, d, "dev")
	twin := d.do("POST", "/git/nope/git-upload-pack", "alice-read", gitDoorPackType, body)
	tokens, id, err := d.wk.Access.NewGrant("alice", "Claude", "", "claude.ai", access.Less{}, func(string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	gitLimitsPacked(t, "a connection's held pack", gitLimitsHeld(t, d, "dev", tokens.Access)())
	revoked := gitLimitsHeld(t, d, "dev", tokens.Access)
	if n, err := d.wk.Access.RevokeGrants(func(g access.Grant) bool { return g.ID == id }); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	gitDoorSame(t, "a revoked connection's held pack", revoked(), twin)
	replaced := gitLimitsHeld(t, d, "dev", "alice-token")
	d.wk.Store.Settings().Users["alice"].MCPToken = people.HashToken("another")
	gitDoorSame(t, "a replaced token's held pack", replaced(), twin)
}
