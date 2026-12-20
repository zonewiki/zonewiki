package web

import (
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/place"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// spacedDoorsProbe: what a door is asked of a place aimed at, its path and
// form (nil for none) built from the place as one layout keeps it (a),
// with the commit head of the store that keeps the place.
type spacedDoorsProbe func(a wikitest.DoorsAim, head string) (path string, form url.Values)

// spacedDoorsFree: an id no task has, for the task files' door.
const spacedDoorsFree = "f4ee0000-0000-4000-8000-000000000001"

// spacedDoorsRows: a probe of every door that takes a page, a folder, an
// upload, a history version or a space's name in its path, by its route.
var spacedDoorsRows = map[string]spacedDoorsProbe{
	"GET /_assets/{path...}": func(a wikitest.DoorsAim, _ string) (string, url.Values) {
		return "/_assets/" + a.Folder + "/_assets/x.png", nil
	},
	"GET /_tasks/files/{task}/_assets/{file}": func(wikitest.DoorsAim, string) (string, url.Values) {
		return "/_tasks/files/" + spacedDoorsFree + "/_assets/x.png", nil
	},
	"GET /api/page-preview/{slug...}":    spacedDoorsAt("/api/page-preview/", nil),
	"GET /diff-uncommitted/{slug...}":    spacedDoorsAt("/diff-uncommitted/", nil),
	"GET /diff/{rest...}":                spacedDoorsVersion("/diff/"),
	"GET /edit/{slug...}":                spacedDoorsAt("/edit/", nil),
	"GET /folder/{path...}":              func(a wikitest.DoorsAim, _ string) (string, url.Values) { return "/folder/" + a.Folder, nil },
	"GET /history/{slug...}":             spacedDoorsAt("/history/", nil),
	"GET /page/{slug...}":                spacedDoorsAt("/page/", nil),
	"GET /private/{space}":               spacedDoorsSpace("/private/", "", nil),
	"GET /revision/{rest...}":            spacedDoorsVersion("/revision/"),
	"GET /spaces/{space}/_assets/{file}": spacedDoorsSpace("/spaces/", "/_assets/x.png", nil),
	"GET /spaces/{space}/{sub}/_assets/{file}": func(a wikitest.DoorsAim, _ string) (string, url.Values) {
		user, sub, ok := strings.Cut(a.Addr, "/")
		if !ok {
			sub = "trips"
		}
		return "/spaces/" + user + "/" + sub + "/_assets/x.png", nil
	},
	"GET /uploads/main/{file}":            func(wikitest.DoorsAim, string) (string, url.Values) { return "/uploads/main/x.png", nil },
	"GET /uploads/{path...}":              func(a wikitest.DoorsAim, _ string) (string, url.Values) { return "/uploads/" + a.Addr + "/x.png", nil },
	"POST /api/page-hash/{slug...}":       spacedDoorsAt("/api/page-hash/", url.Values{"hash": {"0"}}),
	"POST /api/save/{slug...}":            spacedDoorsAt("/api/save/", url.Values{"content": {"# Sneaked\n"}}),
	"POST /api/toggle-checkbox/{slug...}": spacedDoorsAt("/api/toggle-checkbox/", url.Values{"idx": {"0"}}),
	"POST /append/{slug...}":              spacedDoorsAt("/append/", url.Values{"content": {"sneaked"}}),
	"POST /delete/{slug...}":              spacedDoorsAt("/delete/", url.Values{}),
	"POST /edit/{slug...}":                spacedDoorsAt("/edit/", url.Values{"content": {"# Sneaked\n"}}),
	"POST /move-folder/{path...}": func(a wikitest.DoorsAim, _ string) (string, url.Values) {
		return "/move-folder/" + a.Folder, url.Values{"path": {a.Folder + "-moved"}, "confirmed": {"1"}}
	},
	"POST /promote/{slug...}": spacedDoorsAt("/promote/", url.Values{"name": {"promoted"}, "confirmed": {"1"}}),
	"POST /rename/{slug...}": func(a wikitest.DoorsAim, _ string) (string, url.Values) {
		return "/rename/" + a.Rel, url.Values{"new_name": {a.Rel + "-renamed"}, "confirmed": {"1"}}
	},
	"POST /restore-deleted/{rest...}":     spacedDoorsVersion("/restore-deleted/"),
	"POST /restore/{rest...}":             spacedDoorsVersion("/restore/"),
	"POST /spaces/private/{space}/remove": spacedDoorsSpace("/spaces/private/", "/remove", url.Values{}),
	"POST /spaces/private/{space}/share":  spacedDoorsSpace("/spaces/private/", "/share", url.Values{"members": {"bob:owns"}}),
	"POST /spaces/private/{space}/title":  spacedDoorsSpace("/spaces/private/", "/title", url.Values{"title": {"Sneaked"}}),
	"POST /spaces/{space}/archive":        spacedDoorsSpace("/spaces/", "/archive", url.Values{}),
	"POST /spaces/{space}/ask":            spacedDoorsSpace("/spaces/", "/ask", url.Values{}),
	"POST /spaces/{space}/end":            spacedDoorsSpace("/spaces/", "/end", url.Values{"pages": {"delete"}}),
	"POST /spaces/{space}/leave":          spacedDoorsSpace("/spaces/", "/leave", url.Values{}),
	"POST /spaces/{space}/listed":         spacedDoorsSpace("/spaces/", "/listed", url.Values{"listed": {"1"}}),
	"POST /spaces/{space}/make-private":   spacedDoorsSpace("/spaces/", "/make-private", url.Values{}),
	"POST /spaces/{space}/members":        spacedDoorsSpace("/spaces/", "/members", url.Values{"members": {"bob:owns"}, "confirmed": {"bob:owns"}}),
	"POST /spaces/{space}/restore":        spacedDoorsSpace("/spaces/", "/restore", url.Values{}),
	"POST /spaces/{space}/title":          spacedDoorsSpace("/spaces/", "/title", url.Values{"title": {"Sneaked"}}),
	"POST /tell/{slug...}":                spacedDoorsAt("/tell/", url.Values{"note": {"look"}}),
}

// spacedDoorsExempt: the routes with such a name in their path that take
// nothing of the wiki's places, and why.
var spacedDoorsExempt = map[string]string{
	"GET /public/{path...}": "the program's own files",
}

// spacedDoorsAt: the door at prefix, aimed at the place's page.
func spacedDoorsAt(prefix string, form url.Values) spacedDoorsProbe {
	return func(a wikitest.DoorsAim, _ string) (string, url.Values) { return prefix + a.Rel, form }
}

// spacedDoorsVersion: the door at prefix, aimed at the place's page at
// its store's head.
func spacedDoorsVersion(prefix string) spacedDoorsProbe {
	return func(a wikitest.DoorsAim, head string) (string, url.Values) {
		return prefix + a.Rel + "/" + head, url.Values{}
	}
}

// spacedDoorsSpace: the door at prefix+<space>+suffix, the space the one
// its address names: a private space by its own name (journal).
func spacedDoorsSpace(prefix, suffix string, form url.Values) spacedDoorsProbe {
	return func(a wikitest.DoorsAim, _ string) (string, url.Values) {
		name := a.Addr
		if _, own, ok := strings.Cut(a.Addr, "/"); ok && strings.HasPrefix(a.Addr, "~") {
			name = own
		}
		return prefix + name + suffix, form
	}
}

// spacedDoorsRoutes: every route the package registers whose path takes
// a name (slug, path, rest, space, file, task), read from its source as
// tests/test_places.py reads it.
func spacedDoorsRoutes(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	route := regexp.MustCompile(`HandleFunc\("([^"]+)"`)
	named := regexp.MustCompile(`\{(slug|path|rest|space|file|task)(\.\.\.)?\}`)
	var out []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range route.FindAllStringSubmatch(string(b), -1) {
			if named.MatchString(m[1]) && !slices.Contains(out, m[1]) {
				out = append(out, m[1])
			}
		}
	}
	slices.Sort(out)
	return out
}

// Every route whose path takes a page, a folder, an upload, a version or
// a space's name has a row in the doors' probe, or is exempt; no row is
// of a route there isn't.
func TestSpacedDoorsCoverEveryRoute(t *testing.T) {
	routes := spacedDoorsRoutes(t)
	for _, r := range routes {
		if _, ok := spacedDoorsRows[r]; !ok && spacedDoorsExempt[r] == "" {
			t.Errorf("route %s: no row in spacedDoorsRows, nor exempt", r)
		}
	}
	for r := range spacedDoorsRows {
		if !slices.Contains(routes, r) {
			t.Errorf("row of %s: no such route", r)
		}
	}
	for r := range spacedDoorsExempt {
		if !slices.Contains(routes, r) {
			t.Errorf("exempt %s: no such route", r)
		}
	}
}

// spacedDoorsSide: one of the probe's wikis, its layout, its handler, and
// the bearer of alice's connection given dev alone.
type spacedDoorsSide struct {
	wk     *wiki.Wiki
	l      place.StoreLayout
	h      http.Handler
	bearer string
}

func spacedDoorsSideOf(t *testing.T, wk *wiki.Wiki, l place.StoreLayout) *spacedDoorsSide {
	t.Helper()
	only := []string{"dev"}
	tokens, _, err := wk.Access.NewGrant("alice", "Claude", "", "claude.ai", access.Less{NoPrivate: true, Spaces: &only}, func(string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	return &spacedDoorsSide{wk: wk, l: l, h: web(wk).NewHandler(), bearer: tokens.Access}
}

// head: the commit head of the store that keeps the place a (main's for
// a place no store keeps).
func (s *spacedDoorsSide) head(t *testing.T, a wikitest.DoorsAim) string {
	t.Helper()
	dir := s.wk.Store.Cfg.Data
	if s.l == place.SpaceStores {
		key, _, ok := place.StoreOf(place.SpaceStores, a.Rel)
		if !ok {
			key = "main"
		}
		dir = filepath.Join(dir, filepath.FromSlash(string(key)))
	}
	out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatalf("git rev-parse in %s: %v", dir, err)
	}
	return strings.TrimSpace(string(out))
}

// ask: the probe of route aimed at a, as who: a user's session, "" a
// visitor, "conn" alice's connection given dev alone.
func (s *spacedDoorsSide) ask(t *testing.T, route, who string, a wikitest.DoorsAim) *httptest.ResponseRecorder {
	t.Helper()
	target, form := spacedDoorsRows[route](a, s.head(t, a))
	method, _, _ := strings.Cut(route, " ")
	header := http.Header{}
	switch who {
	case "":
	case "conn":
		header.Set("Authorization", "Bearer "+s.bearer)
	default:
		header.Set("Cookie", gateSession(t, s.wk, who).String())
	}
	return gatesDo(t, s.h, method, "localhost", target, header, form)
}

// spacedDoorsAnswer: what of a door's answer may tell a place: its status,
// whether it sends elsewhere and names the page there or in its text (as
// the asker's layout spells it), and the words it holds of the places
// the asker doesn't see.
type spacedDoorsAnswer struct {
	Code                     int
	Sends, SendsThere, Names bool
	Words                    []string
}

func spacedDoorsAnswerOf(w *httptest.ResponseRecorder, a wikitest.DoorsAim, unseen []string) spacedDoorsAnswer {
	body, loc := w.Body.String(), w.Header().Get("Location")
	names := func(s string) bool {
		return strings.Contains(s, a.Rel) || strings.Contains(s, url.PathEscape(a.Rel)) || strings.Contains(s, strings.ReplaceAll(a.Rel, "~", "%7E"))
	}
	locPath, _, _ := strings.Cut(loc, "?")
	ans := spacedDoorsAnswer{Code: w.Code, Sends: loc != "", SendsThere: names(locPath), Names: names(body)}
	for _, word := range unseen {
		if strings.Contains(body, word) || strings.Contains(loc, word) {
			ans.Words = append(ans.Words, word)
		}
	}
	return ans
}

// spacedDoorsAsks: whom the probe asks, each at the places they may not
// see (DoorsAims's names): bob, outside dev and alice's places; a
// visitor; alice's connection given dev alone, at the main space; alice
// at no one's places.
var spacedDoorsAsks = []struct {
	who    string
	places []string
	unseen []string // the places whose words they mustn't be told
}{
	{"bob", []string{"dev", "home", "journal"}, []string{"dev", "home", "journal", "Dev"}},
	{"", []string{"home", "journal", "dev", "main"}, []string{"main", "dev", "home", "journal", "Dev"}},
	{"conn", []string{"main", "home"}, []string{"main", "home", "journal", "Dev"}},
	{"alice", wikitest.DoorsNoOnes, []string{"Dev"}},
}

// spacedDoorsUnlike: the answers that differ from their OneStore twin's
// by the layout's own folders, alike whatever the place holds, and why.
var spacedDoorsUnlike = map[string]string{
	// A private space's folder is a store's (SpaceTopByName, by its names
	// alone): Move folder… refuses it as a space's own folder (400) for
	// any ~/<user>/<name>, there or not, where OneStore's
	// spaces/~/alice/journal is no space's top to who isn't alice (404).
	"POST /move-folder/{path...} bob journal": "a store's folder is a space's top",
}

// Under SpaceStores every door answers who may not see a place as its
// OneStore twin answers the same probe of the same place (a no one's
// place, which has none, as the same wiki without its files): its status,
// whether it sends elsewhere and names the page; neither tells a word of
// a place the asker doesn't see; a refused write leaves every wiki's
// files as they were.
func TestSpacedDoorsAnswerAsTheirOneStoreTwin(t *testing.T) {
	spacedWk, twinWk, bareWk := wikitest.DoorsTwins(t)
	spaced, twin := spacedDoorsSideOf(t, spacedWk, place.SpaceStores), spacedDoorsSideOf(t, twinWk, place.OneStore)
	bare := spacedDoorsSideOf(t, bareWk, place.SpaceStores)
	spacedAims, twinAims := wikitest.DoorsAims(place.SpaceStores), wikitest.DoorsAims(place.OneStore)
	before := map[*spacedDoorsSide]map[string]string{}
	for _, side := range []*spacedDoorsSide{spaced, twin, bare} {
		before[side] = wikitest.DoorsFiles(t, side.wk)
	}
	for _, route := range spacedDoorsRoutes(t) {
		if spacedDoorsRows[route] == nil {
			continue
		}
		for _, ask := range spacedDoorsAsks {
			var unseen []string
			for _, u := range ask.unseen {
				unseen = append(unseen, spacedAims[u].Word)
			}
			for _, at := range ask.places {
				other, otherAim := twin, twinAims[at]
				if slices.Contains(wikitest.DoorsNoOnes, at) {
					other, otherAim = bare, spacedAims[at]
				}
				got := spacedDoorsAnswerOf(spaced.ask(t, route, ask.who, spacedAims[at]), spacedAims[at], unseen)
				want := spacedDoorsAnswerOf(other.ask(t, route, ask.who, otherAim), otherAim, unseen)
				if len(got.Words) > 0 || len(want.Words) > 0 {
					t.Errorf("%s by %q at %s tells %v (its twin %v)", route, ask.who, at, got.Words, want.Words)
				}
				got.Words, want.Words = nil, nil
				if !reflect.DeepEqual(got, want) && spacedDoorsUnlike[route+" "+ask.who+" "+at] == "" {
					t.Errorf("%s by %q at %s: %+v, its twin %+v", route, ask.who, at, got, want)
				}
			}
		}
	}
	for side, files := range before {
		if now := wikitest.DoorsFiles(t, side.wk); !maps.Equal(now, files) {
			t.Errorf("a refused write changed the files under %v", side.l)
		}
	}
}

// The doors' probe asks something: on both wikis alice reads every
// place's page and has her private space journal, bob reads the main
// space's, and alice's connection reads dev's upload.
func TestSpacedDoorsAskSomething(t *testing.T) {
	spacedWk, twinWk, _ := wikitest.DoorsTwins(t)
	for _, side := range []*spacedDoorsSide{spacedDoorsSideOf(t, spacedWk, place.SpaceStores), spacedDoorsSideOf(t, twinWk, place.OneStore)} {
		aims := wikitest.DoorsAims(side.l)
		for _, c := range []struct{ route, who, at string }{
			{"GET /page/{slug...}", "alice", "main"}, {"GET /page/{slug...}", "alice", "dev"}, {"GET /page/{slug...}", "alice", "home"},
			{"GET /page/{slug...}", "alice", "journal"}, {"GET /private/{space}", "alice", "journal"}, {"GET /page/{slug...}", "bob", "main"},
			{"GET /uploads/{path...}", "conn", "dev"},
		} {
			w := side.ask(t, c.route, c.who, aims[c.at])
			if c.route == "GET /private/{space}" { // her space's home, made at the first visit
				if w.Code != http.StatusFound || w.Header().Get("Location") != "/page/"+aims[c.at].Folder+"/index" {
					t.Errorf("%v: her private space journal: %d %q", side.l, w.Code, w.Header().Get("Location"))
				}
			} else if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), aims[c.at].Word) {
				t.Errorf("%v: %s by %s at %s: %d %.300s", side.l, c.route, c.who, c.at, w.Code, w.Body.String())
			}
		}
	}
}

// A commit's message in a store bob sees that names a path in alice's
// private space (a move out of it, say) tells him nothing of it in the
// history: /changes hides the path as on OneStore. Step 4's (hiddenAs,
// privateNameRE: design-R7 section 5), not this probe's.
func TestSpacedChangesHideAPrivatePathInAMessage(t *testing.T) {
	t.Skip("step 4: a message naming another space's path is hidden by hiddenAs/privateNameRE, design-R7 section 5")
	spacedWk, _, _ := wikitest.DoorsTwins(t)
	spaced := spacedDoorsSideOf(t, spacedWk, place.SpaceStores)
	journal := wikitest.DoorsAims(place.SpaceStores)["journal"].Rel
	main := filepath.Join(spacedWk.Store.Cfg.Data, place.MainSpaceName)
	if out, err := exec.Command("git", "-C", main, "commit", "--allow-empty", "-m", "move "+journal).CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v: %s", err, out)
	}
	header := http.Header{"Cookie": {gateSession(t, spacedWk, "bob").String()}}
	if body := gatesDo(t, spaced.h, "GET", "localhost", "/changes", header, nil).Body.String(); strings.Contains(body, journal) {
		t.Errorf("/changes tells bob %s", journal)
	}
}
