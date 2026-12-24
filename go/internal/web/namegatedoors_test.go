package web

import (
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/place"
	"zonewiki/internal/probetest"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

const (
	probeDoorsNote  = "~/bob/home/2026-12-21_10-00-00_idea" // bob's own note
	probeDoorsFresh = place.MainSpaceName + "/zzfresh"      // a main page no one made
)

// probeDoorsInto: the doors that take a page or folder as a target, asked
// from a page of the asker's own (the main space's) with the unseen place
// as the target (design 6e-probe, Part B 5); /new, /import, /watch,
// /relink and /changes have such rows of their own in spacedDoorsRows.
var probeDoorsInto = map[string]spacedDoorsProbe{
	"POST /rename/{slug...}#into": func(a spacedDoorsAim) spacedDoorsReq {
		return spacedDoorsReq{path: "/rename/" + a.Main, form: url.Values{"new_name": {a.Rel + "-renamed"}, "confirmed": {"1"}}}
	},
	"POST /move-folder/{path...}#into": func(a spacedDoorsAim) spacedDoorsReq {
		return spacedDoorsReq{path: "/move-folder/" + strings.TrimSuffix(a.Main, "/"+probetest.Page), form: url.Values{"path": {a.Folder + "/moved"}, "confirmed": {"1"}}}
	},
	"POST /promote/{slug...}#into": func(a spacedDoorsAim) spacedDoorsReq {
		return spacedDoorsReq{path: "/promote/" + a.Main, form: url.Values{"folder": {a.Folder}, "name": {"promoted"}, "confirmed": {"1"}}}
	},
	"POST /link-new#into": spacedDoorsForm("/link-new", func(a spacedDoorsAim) url.Values {
		return url.Values{"slug": {a.Rel + "-new"}, "on": {a.Main}}
	}),
	// The page view's and the editor's dialogs, opened with a typed name
	// in the query (a note's append and promote are asked of bob's own
	// note, the one page whose menu takes them; the editor's on and link
	// of a page that isn't there, the one an editor offers from).
	"GET /page/{slug...}#rename_name": spacedDoorsGet(func(a spacedDoorsAim) string {
		return "/page/" + a.Main + "?rename_name=" + url.QueryEscape(a.Rel+"-renamed")
	}),
	"GET /page/{slug...}#append_page": spacedDoorsGet(func(a spacedDoorsAim) string {
		return "/page/" + probeDoorsNote + "?append_page=" + url.QueryEscape(a.Rel)
	}),
	"GET /page/{slug...}#promote_to": spacedDoorsGet(func(a spacedDoorsAim) string {
		return "/page/" + probeDoorsNote + "?promote_to=" + url.QueryEscape(a.Folder+"/promoted") + "&promote_link=" + url.QueryEscape(a.Rel)
	}),
	"GET /page/{slug...}#old_at": spacedDoorsGet(func(a spacedDoorsAim) string {
		return "/page/" + a.Main + "?old_copy=kept&old_at=" + url.QueryEscape(a.Rel)
	}),
	"GET /edit/{slug...}#on": spacedDoorsGet(func(a spacedDoorsAim) string {
		return "/edit/" + probeDoorsFresh + "?on=" + url.QueryEscape(a.Rel)
	}),
	"GET /edit/{slug...}#link": spacedDoorsGet(func(a spacedDoorsAim) string {
		return "/edit/" + probeDoorsFresh + "?link=" + url.QueryEscape(a.Rel) + "&on=" + url.QueryEscape(a.Rel)
	}),
}

// probeDoorsScans: the rows whose door reads every store's files of a
// kind, whatever place it is asked of (a task by its id, the pages'
// list, a search, Changes), and why: they read the same files at the
// three states, so the probe's look isn't set; their answers are held to
// each other still.
var probeDoorsScans = map[string]string{
	"GET /_tasks/files/{task}/_assets/{file}": "finds the task by its id in every list",
	"POST /api/upload#task":                   "finds the task by its id in every list",
	"POST /api/tasks/restore":                 "finds the tasks by their ids in every list",
	"POST /tasks/rename":                      "renames a tag in every list and page the asker writes, reading all",
	"GET /api/pages-list":                     "lists every page, then what the asker sees",
	"GET /api/search":                         "searches every page, then shows what the asker sees",
	"GET /changes#all":                        "reads every store's log, then shows what the asker sees",
}

// probeDoorsAims: the probe's triple tr as the doors' rows aim at it,
// each state with the made place's commit head (a thing only a made place
// has is asked with the made place's value at all three).
func probeDoorsAims(t *testing.T, data string, tr probetest.Triple) []spacedDoorsAim {
	t.Helper()
	out, err := exec.Command("git", "-C", filepath.Join(data, filepath.FromSlash(tr.Made)), "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	head := strings.TrimSpace(string(out))
	var aims []spacedDoorsAim
	for _, f := range tr.States() {
		addr := f
		if rest, ok := strings.CutPrefix(f, "~/"); ok {
			user, name, _ := strings.Cut(rest, "/")
			addr = "~" + user + "/" + name
			if name == "home" {
				addr = "~" + user
			}
		}
		aims = append(aims, spacedDoorsAim{
			DoorsAim: wikitest.DoorsAim{Rel: f + "/" + probetest.Page, Folder: f, Addr: addr, Word: probetest.Page},
			Head:     head, At: head + "@" + tr.Made, Main: place.MainSpaceName + "/" + probetest.Page,
		})
	}
	return aims
}

// probeDoorsSwap: s with the place a names in it, raw, escaped and escaped
// twice (a query kept in the login's next), as one token, so answers at the three states are held to each other by words.
func probeDoorsSwap(s string, a spacedDoorsAim) string {
	s = probetest.Swap(s)
	if !strings.HasSuffix(a.Folder, "/home") { // a space's bare name, as a form's for or a space's door takes it
		s = strings.ReplaceAll(s, path.Base(a.Folder), "PLACE")
	}
	for _, w := range []string{a.Folder, a.Addr} {
		for _, f := range []string{url.QueryEscape(url.QueryEscape(w)), url.PathEscape(w), url.QueryEscape(w), strings.ReplaceAll(w, "~", "%7E"), w} {
			s = strings.ReplaceAll(s, f, "PLACE")
		}
	}
	return s
}

// probeDoorsAnswer: a door's whole answer, its status, every header and
// its body, the place's name swapped out.
func probeDoorsAnswer(w *httptest.ResponseRecorder, a spacedDoorsAim) string {
	var b strings.Builder
	b.WriteString(http.StatusText(w.Code) + "\n")
	for _, k := range slices.Sorted(maps.Keys(w.Header())) {
		b.WriteString(k + ": " + strings.Join(w.Header()[k], ", ") + "\n")
	}
	b.WriteString("\n" + w.Body.String())
	return probeDoorsSwap(b.String(), a)
}

// probeDoorsNear: s near where the answers first differ.
func probeDoorsNear(s string, answers []string) string {
	at := 0
	for at < len(answers[0]) && at < len(answers[1]) && at < len(answers[2]) &&
		answers[0][at] == answers[1][at] && answers[0][at] == answers[2][at] {
		at++
	}
	return fmt.Sprintf("%q", s[max(0, at-80):min(len(s), at+200)])
}

// probeDoorsThere: which of the probe's places have a folder in data.
func probeDoorsThere(data string) map[string]bool {
	out := map[string]bool{}
	for _, f := range probetest.Places() {
		_, err := os.Stat(filepath.Join(data, filepath.FromSlash(f)))
		out[f] = err == nil
	}
	return out
}

// No web door tells a made space from a listed one not made, or from
// none, to who sees none of them (bob; alice signed in as her connection
// given the main space alone would be, probetest.Narrowed, which no
// session is but the doors are asked as; and that connection's bearer,
// which only the file doors take, the rest answering it a login): every row of the doors' probe, and the rows aimed
// into a place, answer alike at the three states of each of the probe's
// triples, in status, every header and the whole body after the place's
// name is swapped out; no store is asked of the place, no file changes
// and no folder appears. A form's for names a private space of its
// asker's alone (private:<name>), so the rows that take one name alice's
// private places as narrowed alice asks them, and bob's own, none made,
// as bob does.
func TestNoDoorTellsAMadeSpaceFromNone(t *testing.T) {
	wk, pr := wikitest.ProbeWiki(t)
	// An answer that says the time (/api/tasks/export's exported_at) says
	// the same one at the three states: the clock moves between the rows only.
	at := wikitest.Clock(t, wk, time.Now())
	probeDoorsBobsNote(t, wk)
	side := spacedDoorsSideOf(t, wk)
	only := []string{place.MainSpaceName}
	tokens, _, err := wk.Access.NewGrant("alice", "Claude", "", "claude.ai", access.Less{NoPrivate: true, Spaces: &only}, func(string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	side.bearer = tokens.Access
	sv := web(wk)
	mux := sv.routes()
	narrowed := sv.requestChecks(mux, probeDoorsNarrowed(sv.signedInGates(mux)))
	data := wk.Store.Cfg.Data
	rows := maps.Clone(spacedDoorsRows)
	maps.Copy(rows, probeDoorsInto)
	files, there := wikitest.DoorsFiles(t, wk), probeDoorsThere(data)
	reached, rowsAsked := 0, 0 // rows the narrowed asker got past the login gate with
	for _, tr := range probetest.Triples {
		aims := probeDoorsAims(t, data, tr)
		for _, key := range slices.Sorted(maps.Keys(rows)) {
			for _, who := range []string{"bob", "narrowed", "conn"} {
				*at = at.Add(time.Second)
				var answers, asked []string
				ask := func() {
					for _, a := range aims {
						w, req := probeDoorsAsk(t, side, narrowed, rows[key], key, who, a)
						answers, asked = append(answers, probeDoorsAnswer(w, a)), append(asked, req)
					}
				}
				if probeDoorsScans[key] != "" {
					ask()
				} else {
					pr.Unseen(ask)
				}
				if who == "narrowed" {
					rowsAsked++
					if !strings.Contains(answers[0], "Location: /login") && !strings.HasPrefix(answers[0], "Unauthorized") {
						reached++
					}
				}
				if asked[0] == asked[1] && asked[0] == asked[2] {
					continue // a row that names no place here (a task by an id no task has): its answers follow the asker's own writes
				}
				if answers[0] != answers[1] || answers[0] != answers[2] {
					t.Errorf("%s by %s at %v:\nmade:   %s\nunmade: %s\nabsent: %s", key, who, tr.States(),
						probeDoorsNear(answers[0], answers), probeDoorsNear(answers[1], answers), probeDoorsNear(answers[2], answers))
				}
			}
		}
	}
	if reached < rowsAsked*9/10 {
		t.Errorf("the narrowed asker got past the login gate at %d of %d rows", reached, rowsAsked)
	}
	if now := wikitest.DoorsFiles(t, wk); !maps.Equal(files, now) {
		paths, _ := spacedDoorsChanged(data, files, now, nil)
		for _, p := range paths {
			if slices.ContainsFunc(probetest.Places(), func(f string) bool { return strings.HasPrefix(filepath.ToSlash(p), f+"/") }) {
				t.Errorf("the asks changed %s, in a place they don't see", p)
			}
		}
	}
	if now := probeDoorsThere(data); !maps.Equal(there, now) {
		t.Errorf("the places' folders were %v, are %v", there, now)
	}
}

// probeDoorsBobsNote: bob's home store, with probeDoorsNote in it, so the
// rows asked of the note reach the note's menu (the probe's own users
// each have a place the probe aims at, bob none).
func probeDoorsBobsNote(t *testing.T, wk *wiki.Wiki) {
	t.Helper()
	p := filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(probeDoorsNote)+".md")
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("# Idea\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	wikitest.OnStores(t, wk, append(probetest.Stores(), "~/bob/home")...)
	storetest.GitOn(t, wk.Store)
}

// probeDoorsNarrowed: next asked by alice as probetest.Narrowed, her
// connection given the main space alone, past the login gate.
func probeDoorsNarrowed(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if userOf(r).Name == probetest.Narrowed.Name {
			r = withAsker(r, probetest.Narrowed, "")
		}
		next.ServeHTTP(w, r)
	})
}

// probeDoorsAsk: the probe row asked at a as who ("conn" the bearer's,
// "narrowed" alice's session through narrowed): its answer, and what was
// asked (path and body).
func probeDoorsAsk(t *testing.T, s *spacedDoorsSide, narrowed http.Handler, row spacedDoorsProbe, key, who string, a spacedDoorsAim) (*httptest.ResponseRecorder, string) {
	t.Helper()
	req := row(a)
	if a.Addr == "~alice" { // spacedDoorsList names her home's list as she does, private/general: bob's own
		req.path = strings.ReplaceAll(req.path, "private%2Fgeneral", "~alice%2Fgeneral")
		req.json = strings.ReplaceAll(req.json, `"private/general"`, `"~alice/general"`)
		for k, vs := range req.form {
			for i, v := range vs {
				if v == "private/general" {
					req.form[k][i] = "~alice/general"
				}
			}
		}
	}
	route, _, _ := strings.Cut(key, "#")
	method, _, _ := strings.Cut(route, " ")
	body, ctype := req.body(t)
	r := httptest.NewRequest(method, req.path, strings.NewReader(body))
	r.Host = "localhost"
	if ctype != "" {
		r.Header.Set("Content-Type", ctype)
	}
	h := s.h
	switch who {
	case "conn":
		r.Header.Set("Authorization", "Bearer "+s.bearer)
	case "narrowed":
		r.Header.Set("Cookie", gateSession(t, s.wk, probetest.Narrowed.Name).String())
		h = narrowed
	default:
		r.Header.Set("Cookie", gateSession(t, s.wk, who).String())
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w, fmt.Sprint(req.path, req.form, req.upload, req.json, req.raw) // fmt sorts a map's keys
}

// A view of a place its asker doesn't see is in no module of the place's
// (notes, private, spaces): bob's view of a page at each state of the
// probe's triples, and of a note in each home, is the wiki's; alice's
// connection given the main space alone's too.
func TestAnUnseenPlacesViewIsTheWikis(t *testing.T) {
	wk, _ := wikitest.ProbeWiki(t)
	sv := web(wk)
	for _, tr := range probetest.Triples {
		for _, f := range tr.States() {
			at := []string{f + "/" + probetest.Page}
			if strings.HasSuffix(f, "/home") {
				at = append(at, f+"/2026-12-21_10-00-00_"+probetest.Page)
			}
			for _, slug := range at {
				for _, view := range []string{"/page/", "/history/"} {
					for who, as := range map[string]asker.Asker{"bob": probetest.Bob, "narrowed alice": probetest.Narrowed} {
						rq := sv.newReq(withAsker(httptest.NewRequest("GET", view+slug, nil), as, ""))
						if got := sv.currentModule(rq); got != "wiki" {
							t.Errorf("%s's %s%s is in the module %q, not the wiki's", who, view, slug, got)
						}
					}
				}
			}
		}
	}
}
