package web

import (
	"context"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
	"zonewiki/internal/pages"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/slots"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// shareWebWiki: partWiki with share links on, a folder of pages in the space
// dev that name each other, and what no link shows.
func shareWebWiki(t *testing.T) (*wiki.Wiki, *Server) {
	t.Helper()
	wk, _ := partWiki(t)
	wk.Store.Cfg.ShareLinks = true
	for rel, text := range map[string]string{
		"dev/clients/plan":        "---\ntags: [quokka]\ntldr: In *short*, [[clients/other]]\nsources:\n  - A [[clients/other]] book\n---\n# The plan\n\nHello [[clients/other|Wombat]], [[#One]] and $x$.\n\n## One\n\n## Two\n\n## Three\n",
		"dev/clients/other":       "# Wombat\n",
		"dev/clients/tagged":      "---\ntags: noshare\n---\n# Wombat\n",
		"dev/clients/acme/index":  "# Start\n\n[[clients/acme/next]] [[acme/next|Wombat]]\n",
		"dev/clients/acme/next":   "# Wombat\n",
		"dev/clients/bare/wombat": "# Wombat\n",
		"dev/moving":              "# Wombat\n",
	} {
		wikitest.ByHand(t, wk, rel+".md", &text)
	}
	return wk, web(wk)
}

func shareWebGet(t *testing.T, sv *Server, token string) *httptest.ResponseRecorder {
	t.Helper()
	w := gatesDo(t, sv.NewHandler(), "GET", "localhost:5080", "/share/"+token, nil, nil)
	for name, want := range map[string]string{
		"Content-Type": "text/html; charset=utf-8", "Referrer-Policy": "no-referrer", "Cache-Control": "no-store",
		"X-Robots-Tag": "noindex, nofollow, noarchive", "X-Frame-Options": "DENY", "Set-Cookie": "", "Last-Modified": "", "Location": "",
		// What a diagram's source names elsewhere, in an img, an @import or a style,
		// is loaded as the page draws it: this alone stops it.
		"Content-Security-Policy": "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; " +
			"media-src 'self' data:; frame-src 'self'; font-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'none'; " +
			"form-action 'none'; frame-ancestors 'none'",
	} {
		if got := w.Header().Get(name); got != want {
			t.Errorf("%d: %s is %q, want %q", w.Code, name, got, want)
		}
	}
	return w
}

// A link shows its page's words, or its folder's start, and says nothing of
// what is around it: neither folder nor space, no tag, writer or other page.
func TestAShareLinkShowsItsPageAlone(t *testing.T) {
	t.Parallel()
	wk, sv := shareWebWiki(t)
	wk.Store.Settings().External = []string{"https://pictures.example"} // no policy of a share's names it
	page, _ := wikitest.ShareLink(t, wk, "dev/clients/plan", false)
	folder, _ := wikitest.ShareLink(t, wk, "dev/clients/acme", true)
	bare, _ := wikitest.ShareLink(t, wk, "dev/clients/bare", true)
	for _, c := range []struct {
		token string
		says  []string
	}{
		{page, []string{"<h1>The plan</h1>", "In short, (another page)", "Hello (another page)", `<a href="#one" class="wikilink">`, `class="math math-inline"`, ">Contents<", `<a href="#sources">`, "A (another page) book"}},
		{folder, []string{"<h1>Start</h1>", `<span class="another-page">(another page)</span> (another page)`}},
		{bare, []string{"<h1>Shared folder</h1>"}},
	} {
		w := shareWebGet(t, sv, c.token)
		body := w.Body.String()
		if w.Code != http.StatusOK {
			t.Errorf("%d: %s", w.Code, body)
		}
		for _, s := range c.says {
			if !strings.Contains(body, s) {
				t.Errorf("%q isn't there: %s", s, body)
			}
		}
		plaintest.ExpectNot(t, strings.ToLower(body), "wombat", "clients", "acme", "quokka", "dev/", "alice", "/page/", "noshare", c.token[:8])
	}
}

// Who is signed in gets a stranger's answer, header for header, at a live
// link and at a dead one: its maker, and an admin.
func TestAShareLinkKnowsNoSession(t *testing.T) {
	t.Parallel()
	wk, sv := shareWebWiki(t)
	wk.Store.Settings().Users["bob"].Role = people.RoleAdmin
	live, _ := wikitest.ShareLink(t, wk, "dev/clients/plan", false)
	dead, id := wikitest.ShareLink(t, wk, "dev/clients/plan", false)
	wikitest.EndShare(t, wk, id)
	h := sv.NewHandler()
	for _, user := range []string{"alice", "bob"} {
		session := http.Header{"Cookie": {gateSession(t, wk, user).String()}}
		if w := gatesDo(t, h, "GET", "localhost:5080", "/page/dev/clients/plan", session, nil); w.Code != http.StatusOK {
			t.Fatalf("%s isn't signed in: %d", user, w.Code)
		}
		for token, status := range map[string]int{live: http.StatusOK, dead: http.StatusNotFound} {
			stranger, w := shareWebGet(t, sv, token), gatesDo(t, h, "GET", "localhost:5080", "/share/"+token, session, nil)
			if w.Code != status || stranger.Code != status || w.Body.String() != stranger.Body.String() || !maps.EqualFunc(w.Header(), stranger.Header(), slices.Equal) {
				t.Errorf("%s: %d %v %s\na stranger: %d %v %s", user, w.Code, w.Header(), w.Body, stranger.Code, stranger.Header(), stranger.Body)
			}
		}
	}
}

// Every "no" is one answer, whatever the reason; what can't be told is
// another, the same for a right token and a wrong one. The log names the
// link by its id alone.
func TestEveryShareThatShowsNothingAnswersAlike(t *testing.T) {
	plaintest.Alone(t)
	wk, sv := shareWebWiki(t)
	good, _ := wikitest.ShareLink(t, wk, "dev/clients/plan", false)
	revoked, id := wikitest.ShareLink(t, wk, "dev/clients/plan", false)
	hidden, _ := wikitest.ShareLink(t, wk, "dev/clients/other", false)
	gone, _ := wikitest.ShareLink(t, wk, "dev/clients/acme/next", false)
	empty, _ := wikitest.ShareLink(t, wk, "dev/clients/bare", true)
	wikitest.EndShare(t, wk, id)
	moving, _ := wikitest.ShareLink(t, wk, "dev/moving", false)
	wikitest.LiftShare(t, wk, "dev/moving")
	tagged := "---\ntags: noshare\n---\n# Wombat\n"
	wikitest.ByHand(t, wk, "dev/clients/other.md", &tagged)
	wikitest.ByHand(t, wk, "dev/clients/acme/next.md", nil)
	wikitest.ByHand(t, wk, "dev/clients/bare/wombat.md", nil)
	said := ""
	logged := plaintest.StderrOf(t, func() {
		for what, token := range map[string]string{
			"wrong": strings.Repeat("0", 64), "short": "x", "long": strings.Repeat("a", 5000), "ended": revoked,
			"hidden": hidden, "gone": gone, "empty": empty, "moving": moving, "a right one in capitals": strings.ToUpper(good),
		} {
			w := shareWebGet(t, sv, token)
			if said == "" {
				said = w.Body.String()
			}
			if w.Code != http.StatusNotFound || w.Body.String() != said || w.Header().Get("Retry-After") != "" || !strings.Contains(said, "This link doesn") {
				t.Errorf("%s: %d %v %s", what, w.Code, w.Header(), w.Body)
			}
		}
		maker := wk.Store.Settings().Users["alice"]
		maker.Role = people.RoleViewer
		if w := shareWebGet(t, sv, good); w.Code != http.StatusNotFound || w.Body.String() != said {
			t.Errorf("its maker a viewer now: %d %s", w.Code, w.Body)
		}
		maker.Role = people.RoleEditor
	})
	if logged != "" {
		t.Errorf("logged for links that show nothing: %s", logged)
	}
	if err := os.WriteFile(wk.Store.StatePath("share-links"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	logged = plaintest.StderrOf(t, func() {
		a, b := shareWebGet(t, sv, good), shareWebGet(t, sv, "x")
		if a.Code != http.StatusServiceUnavailable || a.Header().Get("Retry-After") == "" || a.Body.String() != b.Body.String() || b.Code != a.Code {
			t.Errorf("the links unreadable: %d %v %s and %d %s", a.Code, a.Header(), a.Body, b.Code, b.Body)
		}
	})
	if !strings.Contains(logged, "share link") || strings.Contains(logged, good) || strings.Contains(logged, "/share/") {
		t.Errorf("logged: %q", logged)
	}
}

// shareWebClosed: an open file that knows whether it was closed.
type shareWebClosed struct {
	fs.File
	closed bool
}

func (f *shareWebClosed) Close() error { f.closed = true; return nil }

// A link that ends while its page is made shows nothing of it, and an answer
// that can't be made says so without the reason.
func TestAShareEndedDuringItsRenderShowsNothing(t *testing.T) {
	plaintest.Alone(t)
	wk, sv := shareWebWiki(t)
	token, id := wikitest.ShareLink(t, wk, "dev/clients/plan", false)
	ask := func(draw shareDraw) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/share/"+token, nil)
		r.SetPathValue("token", token)
		w := httptest.NewRecorder()
		sv.byShare(draw)(w, r)
		return w
	}
	logged := plaintest.StderrOf(t, func() {
		if w := ask(func(*pages.OpenedShare, shareAsked) (shareAnswer, error) {
			return shareAnswer{body: []byte("Wombat")}, os.ErrPermission
		}); w.Code != http.StatusServiceUnavailable || strings.Contains(w.Body.String(), "Wombat") {
			t.Errorf("not made: %d %s", w.Code, w.Body)
		}
	})
	if !strings.Contains(logged, "share link "+id+" ") || strings.Contains(logged, token) {
		t.Errorf("logged: %q", logged)
	}
	w := ask(func(o *pages.OpenedShare, asked shareAsked) (shareAnswer, error) {
		if asked.Base != "/share/"+token || asked.File != "" {
			t.Errorf("asked %+v", asked)
		}
		wikitest.EndShare(t, wk, id)
		return shareAnswer{body: []byte("Wombat")}, nil
	})
	dead := shareWebGet(t, sv, "x")
	if w.Code != http.StatusNotFound || w.Body.String() != dead.Body.String() {
		t.Errorf("ended meanwhile: %d %s", w.Code, w.Body)
	}
	token, id = wikitest.ShareLink(t, wk, "dev/clients/plan", false)
	f := &shareWebClosed{}
	w = ask(func(*pages.OpenedShare, shareAsked) (shareAnswer, error) {
		wikitest.EndShare(t, wk, id)
		return shareAnswer{file: f}, nil
	})
	if w.Code != http.StatusNotFound || w.Body.String() != dead.Body.String() || !f.closed {
		t.Errorf("ended while a file was opened: %d %s, closed: %v", w.Code, w.Body, f.closed)
	}
}

// Only so many pages are worked out at once, one link's at most half of them;
// one more waits, and stops waiting once its caller has gone or its time is
// up. A token too long to be one waits for nothing.
func TestSharePagesTakeTurns(t *testing.T) {
	t.Parallel()
	wk, sv := shareWebWiki(t)
	busy, _ := wikitest.ShareLink(t, wk, "dev/clients/plan", false)
	other, _ := wikitest.ShareLink(t, wk, "dev/clients/plan", false)
	made := time.Now()
	synctest.Test(t, func(t *testing.T) { // a link's files at work, all it has turns for and one that waits
		time.Sleep(time.Until(made)) // the bubble's clock starts before the link was made
		pagesTurns, filesTurns := sv.shareSlots, sv.shareFileSlots
		defer func() { sv.shareSlots, sv.shareFileSlots = pagesTurns, filesTurns }()
		sv.shareSlots, sv.shareFileSlots = slots.New(shareSlotsAll), slots.New(shareSlotsAll) // the bubble's own, to wait on
		ask, sent := make(chan struct{}), make(chan int)
		file := sv.byShare(func(*pages.OpenedShare, shareAsked) (shareAnswer, error) {
			<-ask
			return shareAnswer{body: []byte("x")}, nil
		})
		for range shareSlotsAll/2 + 1 {
			go func() {
				r, w := httptest.NewRequest("GET", "/share/x/file/a.png", nil), httptest.NewRecorder()
				r.SetPathValue("token", busy)
				r.SetPathValue("name", "a.png")
				file(w, r)
				sent <- w.Code
			}()
		}
		synctest.Wait()
		began := time.Now()
		if w := shareWebGet(t, sv, busy); w.Code != http.StatusOK || time.Since(began) != 0 {
			t.Errorf("a page beside its own files: %d after %v", w.Code, time.Since(began))
		}
		close(ask)
		for range shareSlotsAll/2 + 1 {
			if code := <-sent; code != http.StatusOK {
				t.Errorf("a file: %d", code)
			}
		}
	})
	var frees []func()
	for range shareSlotsAll / 2 {
		free, ok := sv.shareSlots.Take(busy)
		if !ok {
			t.Fatal("no slot")
		}
		frees = append(frees, free)
	}
	ctx, leave := context.WithCancel(context.Background())
	leave()
	r := httptest.NewRequest("GET", "/share/"+busy, nil).WithContext(ctx)
	r.Host = "localhost:5080"
	w := httptest.NewRecorder()
	sv.NewHandler().ServeHTTP(w, r)
	if w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") == "" {
		t.Errorf("one more than its turns: %d %v", w.Code, w.Header())
	}
	if w := shareWebGet(t, sv, other); w.Code != http.StatusOK {
		t.Errorf("another link beside a busy one: %d", w.Code)
	}
	got := make(chan int, 1)
	go func() {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/share/"+busy, nil)
		r.Host = "localhost:5080"
		sv.NewHandler().ServeHTTP(w, r)
		got <- w.Code
	}()
	frees[0]()
	if code := plaintest.WaitFor(t, got, "the page that waited"); code != http.StatusOK {
		t.Errorf("once a slot is free: %d", code)
	}
	for range 2 * shareSlotsAll { // each gave its slot back
		if w := shareWebGet(t, sv, busy); w.Code != http.StatusOK {
			t.Fatalf("after them: %d", w.Code)
		}
	}
	synctest.Test(t, func(t *testing.T) { // every slot taken, and none given back
		sv.shareSlots, sv.shareFileSlots = slots.New(shareSlotsAll), slots.New(shareSlotsAll)
		for _, turns := range []*slots.Slots{sv.shareSlots, sv.shareFileSlots} {
			for _, user := range []string{"a", "a", "b", "b"} {
				if _, ok := turns.Take(user); !ok {
					t.Fatal("no slot")
				}
			}
		}
		for _, c := range []struct {
			token, file string
			status      int
			after       time.Duration
		}{
			{other, "", http.StatusServiceUnavailable, 5 * time.Second},
			{other, "a.png", http.StatusServiceUnavailable, 30 * time.Second}, // one of many a page shows
			{"x", "", http.StatusServiceUnavailable, 5 * time.Second},         // a wrong one is told by nothing
			{"x", "a.png", http.StatusServiceUnavailable, 30 * time.Second},
			{strings.Repeat("a", shareTokenMax+1), "", http.StatusNotFound, 0},
		} {
			r, w, began := httptest.NewRequest("GET", "/share/x", nil), httptest.NewRecorder(), time.Now()
			r.SetPathValue("token", c.token)
			r.SetPathValue("name", c.file)
			sv.byShare(sv.sharePage)(w, r)
			if took := time.Since(began); w.Code != c.status || took != c.after {
				t.Errorf("no slot free, %.10s %s: %d after %v, want %d after %v", c.token, c.file, w.Code, took, c.status, c.after)
			}
		}
	})
}
