package web

// Settings changes take effect at once (A change takes effect at once in
// docs/spec/security.md), through the whole handler, while a request of
// alice's is held in its handler by a body that doesn't end.

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// atOnceWiki: alice owns the space dev and bob writes there, dana is an
// admin; dev has the page dev/p and an open task.
type atOnceWiki struct {
	t       *testing.T
	wk      *wiki.Wiki
	path    string // the settings file
	h       http.Handler
	cookies map[string]string // made before any change
	task    string
}

func newAtOnceWiki(t *testing.T) *atOnceWiki {
	t.Helper()
	hash := people.HashPassword("a-password")
	cfg := "[user dana]\npassword = " + hash + "\nrole = admin\n[user alice]\npassword = " + hash + "\n[user bob]\npassword = " + hash + "\n"
	wk, path := wikitest.ConfigWikiSpaces(t, cfg, map[string]string{"dev": "title = Dev\nmembers = alice:owns, bob:writes\n"})
	if !suiteOnSQLite {
		storetest.GitOn(t, wk.Store, "main", "dev")
	}
	page := "# P\n\nthe zebrafinch\n"
	wikitest.LandTexts(t, wk, "alice", "Create", map[string]*string{"dev/p.md": &page})
	d := &atOnceWiki{t: t, wk: wk, path: path, h: web(wk).NewHandler(), cookies: map[string]string{}}
	for _, name := range []string{"alice", "bob", "dana"} {
		d.cookies[name] = gateSession(t, wk, name).String()
	}
	d.task = d.taskIn("alice", "dev")
	return d
}

// taskIn: a list user makes in the space, and a task on it: its id.
func (d *atOnceWiki) taskIn(user, space string) string {
	d.t.Helper()
	var made struct{ Ref, ID string }
	for _, c := range [][2]string{{"/api/tasks/lists", `{"name": "shop", "for": "group:` + space + `"}`}, {"/api/tasks", `{"title": "a wall", "list": "%"}`}} {
		w := httptest.NewRecorder()
		d.h.ServeHTTP(w, d.call(user, "POST", c[0], strings.NewReader(strings.Replace(c[1], "%", made.Ref, 1))))
		if err := json.Unmarshal(w.Body.Bytes(), &made); err != nil || w.Code >= 300 {
			d.t.Fatalf("%s as %s: %d %s", c[0], user, w.Code, w.Body)
		}
	}
	return made.ID
}

// call: a request of user's with a JSON body.
func (d *atOnceWiki) call(user, method, target string, body io.Reader) *http.Request {
	r := httptest.NewRequest(method, target, body)
	r.Host = "localhost:5000"
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Cookie", d.cookies[user])
	return r
}

// do: a browser's request of user's through the whole handler, a form
// posted or a page asked for (nil).
func (d *atOnceWiki) do(user, target string, form url.Values) *httptest.ResponseRecorder {
	d.t.Helper()
	method := "POST"
	if form == nil {
		method = "GET"
	}
	return gatesDo(d.t, d.h, method, "localhost:5000", target, http.Header{"Cookie": {d.cookies[user]}}, form)
}

var atOnceYes = regexp.MustCompile(`name="confirmed" value="([^"]+)"`)

// change: a form of user's posted, and what it asks answered with yes.
func (d *atOnceWiki) change(user, target string, form url.Values) *httptest.ResponseRecorder {
	d.t.Helper()
	w := d.do(user, target, form)
	if m := atOnceYes.FindStringSubmatch(w.Body.String()); m != nil {
		form.Set("confirmed", m[1])
		w = d.do(user, target, form)
	}
	if w.Code != http.StatusSeeOther && w.Code != http.StatusFound {
		d.t.Fatalf("%s: %d %.600s", target, w.Code, w.Body)
	}
	return w
}

// atOnceBody: a body that says when it is first read and ends only once
// text is there.
type atOnceBody struct {
	reading chan struct{}
	once    sync.Once
	text    chan string
	left    io.Reader
}

func (b *atOnceBody) Read(p []byte) (int, error) {
	b.once.Do(func() { close(b.reading) })
	if b.left == nil {
		b.left = strings.NewReader(<-b.text)
	}
	return b.left.Read(p)
}

// held: alice's PUT of the task, in its handler as this returns; end sends
// the rest of its body and gives its status.
func (d *atOnceWiki) held() (end func() int) {
	d.t.Helper()
	body := &atOnceBody{reading: make(chan struct{}), text: make(chan string, 1)}
	done := make(chan int, 1)
	go func() {
		w := httptest.NewRecorder()
		d.h.ServeHTTP(w, d.call("alice", "PUT", "/api/tasks/"+d.task, body))
		done <- w.Code
	}()
	select {
	case <-body.reading:
	case code := <-done:
		d.t.Fatalf("the held request ended before its body was read: %d", code)
	case <-time.After(10 * time.Second):
		d.t.Fatal("the held request never read its body")
	}
	var once sync.Once
	code := 0
	end = func() int {
		once.Do(func() { body.text <- `{"title": "a wall, painted"}`; code = <-done })
		return code
	}
	d.t.Cleanup(func() { end() })
	return end
}

// A change made in Zonewiki is in effect when its page answers, though a
// request of alice's runs: a space closed is under Closed and nobody's any
// more, a member taken off and a user disabled read nothing from their next
// request on, a user added to it reads it, and a space made has a home.
func TestAChangeIsInEffectWhileARequestIsHeld(t *testing.T) {
	for name, c := range map[string]struct {
		change func(d *atOnceWiki) *httptest.ResponseRecorder
		after  func(d *atOnceWiki, answer *httptest.ResponseRecorder)
		held   int // what alice's request answers in the end
	}{
		"closed": {
			func(d *atOnceWiki) *httptest.ResponseRecorder {
				return d.change("alice", "/spaces/dev/end", url.Values{})
			},
			func(d *atOnceWiki, _ *httptest.ResponseRecorder) {
				if w := d.do("alice", "/spaces", nil); !strings.Contains(w.Body.String(), `/spaces/dev/restore"`) {
					d.t.Error("the space isn't under Closed")
				}
				if w := d.do("bob", "/page/dev/p", nil); w.Code != http.StatusNotFound {
					d.t.Errorf("bob's GET: %d", w.Code)
				}
			}, http.StatusNotFound},
		"taken off": {
			func(d *atOnceWiki) *httptest.ResponseRecorder {
				return d.change("alice", "/spaces/dev/members", url.Values{"members": {"alice:owns"}, "was": {"alice:owns, bob:writes"}})
			},
			func(d *atOnceWiki, _ *httptest.ResponseRecorder) {
				if w := d.do("bob", "/page/dev/p", nil); w.Code != http.StatusNotFound {
					d.t.Errorf("bob's GET: %d", w.Code)
				}
			}, http.StatusOK},
		"disabled": {
			func(d *atOnceWiki) *httptest.ResponseRecorder {
				return d.change("dana", "/admin/users/bob/disable", url.Values{})
			},
			func(d *atOnceWiki, _ *httptest.ResponseRecorder) {
				w := d.do("bob", "/page/dev/p", nil)
				if to := w.Header().Get("Location"); w.Code != http.StatusFound && w.Code != http.StatusSeeOther || !strings.HasPrefix(to, "/login") {
					d.t.Errorf("bob's GET: %d to %q, not to the login", w.Code, to)
				}
			}, http.StatusOK},
		"made": {
			func(d *atOnceWiki) *httptest.ResponseRecorder {
				return d.change("alice", "/spaces", url.Values{"name": {"garden"}, "title": {"Garden"}, "members": {"bob:writes"}})
			},
			func(d *atOnceWiki, answer *httptest.ResponseRecorder) {
				to := answer.Header().Get("Location")
				w := d.do("alice", to, nil)
				if to = w.Header().Get("Location"); strings.HasPrefix(to, "/page/garden") {
					w = d.do("alice", to, nil)
				}
				if w.Code != http.StatusOK {
					d.t.Errorf("the new space's home, %s: %d to %q", to, w.Code, w.Header().Get("Location"))
				}
				// Its store is there too: a task of its own is written.
				d.taskIn("bob", "garden")
			}, http.StatusOK},
	} {
		t.Run(name, func(t *testing.T) {
			d := newAtOnceWiki(t)
			if w := d.do("bob", "/page/dev/p", nil); w.Code != http.StatusOK {
				t.Fatalf("bob's GET before the change: %d", w.Code)
			}
			end := d.held()
			c.after(d, c.change(d))
			if got := end(); got != c.held {
				t.Errorf("alice's held request: %d, want %d", got, c.held)
			}
		})
	}
}

// A user removed while a page is being written: the removal waits for the
// page lock, so a page's move into or out of their space ends first.
func TestARemovalWaitsForThePageLock(t *testing.T) {
	d := newAtOnceWiki(t)
	in, out := make(chan struct{}), make(chan struct{})
	go web(d.wk).writesPages(func(_ shared.PagesHeld, _ http.ResponseWriter, _ *http.Request) { close(in); <-out })(
		httptest.NewRecorder(), httptest.NewRequest("POST", "/x", nil))
	<-in
	done := make(chan struct{})
	go func() { d.do("dana", "/admin/users/bob/remove", url.Values{}); close(done) }()
	time.Sleep(200 * time.Millisecond)
	text, err := os.ReadFile(d.path)
	early := err != nil || !strings.Contains(string(text), "[user bob]")
	close(out)
	<-done
	if early {
		t.Error("bob was removed while another held the page lock")
	}
	if d.wk.Store.Settings().Users["bob"] != nil {
		t.Error("bob isn't removed once the lock is let go")
	}
}
