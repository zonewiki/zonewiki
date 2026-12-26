// A sign-out made while .zone/signed-out can't be read is written once it
// can be (docs/spec/security.md, Signing out).

package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// restarted: d on a new server over the same data folder.
func (d *unreadSignOuts) restarted() *unreadSignOuts {
	sv := web(d.sv.wk)
	return &unreadSignOuts{t: d.t, sv: sv, h: sv.NewHandler(), path: d.path, ended: d.ended, active: d.active}
}

// goesOn: w is the page, shown to a session.
func (d *unreadSignOuts) goesOn(what string, cookie *http.Cookie) {
	d.t.Helper()
	if w := d.do("GET", "/page/main/index", cookie, nil); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "zebrafinch") {
		d.t.Errorf("%s: %d to %q", what, w.Code, w.Header().Get("Location"))
	}
}

// The first request after the mend writes the sign-out held meanwhile, so
// a restart doesn't let its session in again, nor the one the file held.
func TestASignOutHeldMeanwhileOutlivesARestartOnceTheFileIsMended(t *testing.T) {
	d := newUnreadSignOuts(t)
	out := gateSession(t, d.sv.wk, "alice")
	was := d.damage("not json")
	serverStateStderr(t, func() { d.toLogin("signing out", d.do("POST", "/logout", out, nil)) })
	d.write(was)
	if logged := serverStateStderr(t, func() { d.goesOn("another session, the file mended", d.active) }); strings.Contains(logged, "signed-out") {
		t.Errorf("a write that went well is logged: %s", logged)
	}

	d = d.restarted()
	d.toLogin("the session signed out meanwhile, after a restart", d.do("GET", "/page/main/index", out, nil))
	d.toLogin("the one the mended file held, after a restart", d.do("GET", "/page/main/index", d.ended, nil))
	d.goesOn("another session, after a restart", d.active)
}

// When that write fails, the session stays signed out here, others go on,
// the file is as it was, the log says so once, and the next sign-out
// writes both. The write fails for root too by the limit of a file's size,
// which is the whole process's: in a process of its own, and only while
// the first session is judged (a store in SQLite writes to open a page).
func TestASignOutHeldMeanwhileThatCantBeWrittenYet(t *testing.T) {
	if os.Getenv("HELD_SIGN_OUT_UNWRITTEN") == "" {
		cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$", "-test.count=1", "-test.v")
		cmd.Env = append(os.Environ(), "HELD_SIGN_OUT_UNWRITTEN=1")
		if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "--- PASS: "+t.Name()+" ") {
			t.Errorf("in its own process: %v\n%s", err, out)
		}
		return
	}
	d := newUnreadSignOuts(t)
	out, next := gateSession(t, d.sv.wk, "alice"), gateSession(t, d.sv.wk, "alice")
	was := d.damage("not json")
	serverStateStderr(t, func() { d.toLogin("signing out", d.do("POST", "/logout", out, nil)) })
	d.write(was)

	signal.Ignore(syscall.SIGXFSZ)
	defer signal.Reset(syscall.SIGXFSZ)
	var limit syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &limit); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/page/main/index", nil)
	r.AddCookie(d.active)
	settings := d.sv.wk.Store.Settings()
	logged := serverStateStderr(t, func() {
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: 10, Max: limit.Max}); err != nil {
			t.Fatal(err)
		}
		_, ok, _, err := d.sv.signedIn(settings, r)
		if back := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &limit); back != nil {
			t.Fatal(back)
		}
		if !ok || err != nil {
			t.Errorf("another session, the write failing: %v %v", ok, err)
		}
		d.toLogin("the session signed out meanwhile", d.do("GET", "/page/main/index", out, nil))
		d.goesOn("another session again", d.active)
	})
	if n := strings.Count(logged, "not written"); n != 1 {
		t.Errorf("logged %d times that it isn't written, want once: %s", n, logged)
	}
	if b, err := os.ReadFile(d.path); err != nil || string(b) != string(was) {
		t.Errorf("the file after a write that failed: %q %v, want %q", b, err, was)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(d.path), ".config-*")); len(left) != 0 {
		t.Errorf("left: %v", left)
	}

	d.toLogin("the next sign-out", d.do("POST", "/logout", next, nil))
	d = d.restarted()
	for what, cookie := range map[string]*http.Cookie{"held meanwhile": out, "signed out next": next, "in the file before": d.ended} {
		d.toLogin("the session "+what+", after a restart", d.do("GET", "/page/main/index", cookie, nil))
	}
	d.goesOn("another session, after a restart", d.active)
}

// A time that Go reads but can't write (an offset of 24 hours, by hand)
// fails the write: the file stays, rather than an empty one in its place,
// and the sign-out isn't taken as written.
func TestASignOutBesideATimeThatCantBeWrittenLeavesTheFile(t *testing.T) {
	t.Parallel()
	d := newUnreadSignOuts(t)
	odd := `{"an-id": "2999-01-02T03:04:05+24:00"}`
	d.damage(odd)
	d.goesOn("a session", d.active)
	if err := d.sv.signOut("another"); err == nil {
		t.Error("a sign-out that wasn't written says nothing")
	}
	if b, err := os.ReadFile(d.path); err != nil || string(b) != odd {
		t.Errorf("the file: %q %v, want %q", b, err, odd)
	}
}
