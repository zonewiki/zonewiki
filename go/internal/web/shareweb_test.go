package web

import (
	"context"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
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

// A link shows its page's words, and says nothing of what is around it:
// neither folder nor space, no tag, writer or other page.
func TestAShareLinkShowsItsPageAlone(t *testing.T) {
	t.Parallel()
	wk, sv := shareWebWiki(t)
	wk.Store.Settings().External = []string{"https://pictures.example"} // no policy of a share's names it
	page, _ := wikitest.ShareLink(t, wk, "dev/clients/plan", false)
	w := shareWebGet(t, sv, page)
	body := w.Body.String()
	if w.Code != http.StatusOK {
		t.Errorf("%d: %s", w.Code, body)
	}
	for _, s := range []string{"<h1>The plan</h1>", "In short, (another page)", "Hello (another page)", `<a href="#one" class="wikilink">`, `class="math math-inline"`, ">Contents<", `<a href="#sources">`, "A (another page) book"} {
		if !strings.Contains(body, s) {
			t.Errorf("%q isn't there: %s", s, body)
		}
	}
	plaintest.ExpectNot(t, strings.ToLower(body), "wombat", "clients", "acme", "quokka", "dev/", "alice", "/page/", "noshare", "shared pages", page[:8])
}

// shareFolderWiki: shareWebWiki with a folder to share, dev/clients/zeta: an
// index, pages in it and below it, and one of each kind that isn't shown.
func shareFolderWiki(t *testing.T) (*wiki.Wiki, *Server) {
	t.Helper()
	wk, sv := shareWebWiki(t)
	for rel, text := range map[string]string{
		"dev/clients/zeta/index": "# Start\n\n[[clients/zeta/next]] [[clients/zeta/sub/two words|Deeper]] [md](next) [abs](/page/dev/clients/zeta/next#part) " +
			"[[clients/zeta/tagged|Wombat]] [[clients/zeta/never|Wombat]] [[clients/zeta/agents|Wombat]] [[clients/plan|Wombat]] [own](/page/dev/clients/zeta/tagged)\n",
		"dev/clients/zeta/next":          "# next steps\n\nBack to [[clients/zeta/index|the start]], [[clients/zeta/sub/two words]] or [[clients/zeta/tagged|Wombat]]\n",
		"dev/clients/zeta/sub/two words": "# A & <b>B</b>\n",
		"dev/clients/zeta/sub/index":     "# next steps\n",
		"dev/clients/zeta/tagged":        "---\ntags: noshare\n---\n# Wombat\n",
		"dev/clients/zeta/agents":        "# Wombat\n",
	} {
		wikitest.ByHand(t, wk, rel+".md", &text)
	}
	return wk, sv
}

// shareLinksIn: the links of body's own, as "address words", the link's
// address left out of them.
func shareLinksIn(body, token string) (links []string) {
	for _, m := range regexp.MustCompile(`<a href="(/[^"]*)"[^>]*>([^<]*)</a>`).FindAllStringSubmatch(body, -1) {
		links = append(links, strings.TrimPrefix(m[1], "/share/"+token)+" "+m[2])
	}
	return links
}

// A folder's link starts with its index and the list of its other pages by
// title, or with the list alone; its pages open below its address, name each
// other by that, and lead back. No name above the folder is anywhere, and no
// page out of its reach.
func TestAFoldersShareLinkShowsItsPages(t *testing.T) {
	t.Parallel()
	wk, sv := shareFolderWiki(t)
	folder, _ := wikitest.ShareLink(t, wk, "dev/clients/zeta", true)
	bare, _ := wikitest.ShareLink(t, wk, "dev/clients/bare", true)
	sub, _ := wikitest.ShareLink(t, wk, "dev/clients/zeta/sub", true)
	alone, _ := wikitest.ShareLink(t, wk, "dev/clients/acme", true)
	wikitest.ByHand(t, wk, "dev/clients/acme/next.md", nil)
	const x = "(another page)"
	list := []string{"/page/sub/two%20words A &amp; B", "/page/next next steps", "/page/sub/index next steps"}
	for _, c := range []struct {
		at    string
		title string
		links []string
		says  []string
		none  []string
	}{
		{folder, "Start", append([]string{"/page/next next", "/page/sub/two%20words Deeper", "/page/next md", "/page/next abs"}, list...),
			[]string{"<h2>Pages</h2>", strings.Repeat(x+" ", 4) + "<a>own</a>", `>sub/</span>`}, []string{"zeta"}},
		{folder + "/page/next", "next steps", []string{" All shared pages", " the start", "/page/sub/two%20words two words"}, []string{x}, []string{"zeta", "<h2>"}},
		{folder + "/page/index", "Start", []string{" All shared pages", "/page/next next", "/page/sub/two%20words Deeper", "/page/next md", "/page/next abs"}, nil, []string{"zeta", "<h2>"}},
		{folder + "/page/sub/two%20words", "A &amp; B", []string{" All shared pages"}, nil, []string{"zeta", "sub/"}},
		{bare, "Shared folder", []string{"/page/wombat Wombat"}, nil, []string{"bare", "<h2>", "<article"}},
		{sub, "next steps", []string{"/page/two%20words A &amp; B"}, nil, []string{"zeta", "sub"}},
		{alone, "Start", nil, []string{x}, []string{"acme", "<h2>", "share-pages"}}, // its index is all it has: no list
	} {
		w := shareWebGet(t, sv, c.at)
		body := w.Body.String()
		token, _, _ := strings.Cut(c.at, "/")
		if got := shareLinksIn(body, token); w.Code != http.StatusOK || !strings.Contains(body, "<h1>"+c.title+"</h1>") || !slices.Equal(got, c.links) {
			t.Errorf("%s: %d, links %q, want %q under %s: %s", c.at, w.Code, got, c.links, c.title, body)
		}
		for _, s := range c.says {
			if !strings.Contains(body, s) {
				t.Errorf("%s: %q isn't there: %s", c.at, s, body)
			}
		}
		if c.at != bare {
			c.none = append(c.none, "wombat")
		}
		for name, values := range w.Header() {
			body += "\n" + name + ": " + strings.Join(values, " ")
		}
		plaintest.ExpectNot(t, strings.ToLower(body), append(c.none, "clients", "dev/", "alice", "noshare", "tagged", "never", "agents")...)
	}
}

// What a folder's link shows is asked anew at each request: a page added or
// moved in is there at once, one tagged or moved out isn't, and an index
// hidden leaves the list alone.
func TestAFoldersShareLinkFollowsItsPages(t *testing.T) {
	t.Parallel()
	wk, sv := shareFolderWiki(t)
	token, _ := wikitest.ShareLink(t, wk, "dev/clients/zeta", true)
	added, tagged, now := "# Added\n", "---\ntags: noshare\n---\n# Wombat\n", "# Now shared\n"
	for _, c := range []struct {
		what, rel string
		text      *string
		rest      string
		status    int
		start     string // what the start says of it; "" with a 404: nothing
	}{
		{"added", "added", &added, "added", http.StatusOK, ">Added</a>"},
		{"tagged", "added", &tagged, "added", http.StatusNotFound, ""},
		{"its tag taken off", "tagged", &now, "tagged", http.StatusOK, ">Now shared</a>"},
		{"moved out", "tagged", nil, "tagged", http.StatusNotFound, ""},
		{"its index tagged", "index", &tagged, "index", http.StatusNotFound, "<h1>Shared folder</h1>"},
		{"its index gone", "index", nil, "index", http.StatusNotFound, "<h1>Shared folder</h1>"},
	} {
		wikitest.ByHand(t, wk, "dev/clients/zeta/"+c.rel+".md", c.text)
		start, page := shareWebGet(t, sv, token), shareWebGet(t, sv, token+"/page/"+c.rest)
		if start.Code != http.StatusOK || page.Code != c.status || !strings.Contains(start.Body.String(), c.start) {
			t.Errorf("%s: the start %d, the page %d, want %d and %q: %s", c.what, start.Code, page.Code, c.status, c.start, start.Body)
		}
		if c.status != http.StatusOK {
			plaintest.ExpectNot(t, start.Body.String(), "/page/"+c.rest+`"`, "Wombat")
		}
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
	folder, _ := wikitest.ShareLink(t, wk, "dev/clients", true)
	allHidden, _ := wikitest.ShareLink(t, wk, "dev/hidden", true)
	wikitest.EndShare(t, wk, id)
	moving, _ := wikitest.ShareLink(t, wk, "dev/moving", false)
	wikitest.LiftShare(t, wk, "dev/moving")
	tagged := "---\ntags: noshare\n---\n# Wombat\n"
	wikitest.ByHand(t, wk, "dev/clients/other.md", &tagged)
	wikitest.ByHand(t, wk, "dev/hidden/a.md", &tagged)
	if w := shareWebGet(t, sv, folder+"/page/plan"); w.Code != http.StatusOK {
		t.Fatalf("a page of the folder: %d", w.Code)
	}
	wikitest.ByHand(t, wk, "dev/clients/acme/next.md", nil)
	wikitest.ByHand(t, wk, "dev/clients/bare/wombat.md", nil)
	said := ""
	logged := plaintest.StderrOf(t, func() {
		for what, token := range map[string]string{
			"wrong": strings.Repeat("0", 64), "short": "x", "long": strings.Repeat("a", 5000), "ended": revoked,
			"hidden": hidden, "gone": gone, "empty": empty, "moving": moving, "a right one in capitals": strings.ToUpper(good),
			"all of it hidden": allHidden, "a page hidden": folder + "/page/tagged", "a page never there": folder + "/page/never", "a page gone": folder + "/page/acme/next",
			"a page outside": folder + "/page/moving", "a page by its whole name": folder + "/page/dev/clients/plan", "a folder": folder + "/page/acme", "a folder, its slash": folder + "/page/acme/",
			"no page": folder + "/page/", "in capitals": folder + "/page/PLAN", "its file": folder + "/page/plan.md",
			"a page of a page's link": good + "/page/plan", "its own name": good + "/page/index", "no page of a page's link": good + "/page/", "a page of a wrong link": "x/page/plan",
			"a page of a link too long": strings.Repeat("a", 5000) + "/page/plan",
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
	if strings.Count(logged, "share link") != 1 || strings.Contains(logged, good) || strings.Contains(logged, "/share/") {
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
	// Its caller gone too: whether it holds, a look at the pages, isn't asked any more.
	token, id = wikitest.ShareLink(t, wk, "dev/clients/plan", false)
	f = &shareWebClosed{}
	ctx, leave := context.WithCancel(context.Background())
	r := httptest.NewRequest("GET", "/share/x", nil).WithContext(ctx)
	r.SetPathValue("token", token)
	w = httptest.NewRecorder()
	sv.byShare(func(*pages.OpenedShare, shareAsked) (shareAnswer, error) {
		wikitest.EndShare(t, wk, id)
		leave()
		return shareAnswer{file: f}, nil
	})(w, r)
	if w.Code != http.StatusServiceUnavailable || !f.closed {
		t.Errorf("its caller gone: %d, closed: %v", w.Code, f.closed)
	}
}

// Only so many wait for a page or a file, of one link and in all: one more is
// told at once to come again, as each holds a connection of the wiki's.
func TestSharesWaitInABoundedLine(t *testing.T) {
	t.Parallel()
	_, sv := shareWebWiki(t)
	for _, c := range []struct {
		file      string
		each, all int
		waits     time.Duration
	}{{"", 10, 15, 5 * time.Second}, {"a.png", 50, 60, 30 * time.Second}} {
		synctest.Test(t, func(t *testing.T) {
			sv.shareSlots, sv.shareFileSlots = shareTurns()
			for _, turns := range []*slots.Slots{sv.shareSlots, sv.shareFileSlots} {
				for _, user := range []string{"a", "a", "b", "b"} {
					turns.Take(user)
				}
			}
			ask := func(token string) (*httptest.ResponseRecorder, time.Duration) {
				r, w, began := httptest.NewRequest("GET", "/share/x", nil), httptest.NewRecorder(), time.Now()
				r.SetPathValue("token", token)
				r.SetPathValue("name", c.file)
				sv.byShare(sv.sharePage)(w, r)
				return w, time.Since(began)
			}
			refused := func(token string, after time.Duration) {
				t.Helper()
				if w, took := ask(token); w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") == "" || took != after {
					t.Errorf("file %q, link %s: %d, Retry-After %q, after %v, want 503 after %v", c.file, token, w.Code, w.Header().Get("Retry-After"), took, after)
				}
			}
			var answered atomic.Int32
			line := func(token string, n int) { // n more of token's wait, none refused
				t.Helper()
				for range n {
					go func() { ask(token); answered.Add(1) }()
				}
				synctest.Wait()
				if early := answered.Load(); early != 0 {
					t.Errorf("file %q: %d of the %d of link %s, or before them, didn't wait", c.file, early, n, token)
				}
			}
			line("one", c.each)
			refused("one", 0)
			line("two", c.all-c.each)
			refused("three", 0)
			time.Sleep(c.waits) // all of them gave up
			synctest.Wait()
			refused("one", c.waits)
		})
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
		sv.shareSlots, sv.shareFileSlots = shareTurns() // the bubble's own, to wait on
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
		sv.shareSlots, sv.shareFileSlots = shareTurns()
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
