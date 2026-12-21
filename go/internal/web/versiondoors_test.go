package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// versionDoorsWiki: a wiki with main/p's two versions landed in the main
// space's store, main; the first and the head. Skipped without git, or on another store.
// (Two roots reach the doors' gates through Shared.Version and
// PageVersion, tested there; a wiki on two roots behind the doors comes
// with wikitest's, the router design's R6.)
func versionDoorsWiki(t *testing.T) (wk *wiki.Wiki, first, head string) {
	t.Helper()
	wikitest.OnDiskOnly(t, "git commit ids")
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk = wikitest.New(t, nil)
	storetest.GitOn(t, wk.Store)
	p := filepath.Join(wk.Store.Cfg.Data, "main", "p.md")
	wikitest.WritePage(t, wk, "main/p.md")
	if err := wikitest.LandFiles(wk, "alice", "Add p", p); err != nil {
		t.Fatal(err)
	}
	first = wikitest.HeadSHA(t, wk, "main")
	if err := os.WriteFile(p, []byte("# P\n\nmore\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := wikitest.LandFiles(wk, "alice", "Edit p", p); err != nil {
		t.Fatal(err)
	}
	return wk, first, wikitest.HeadSHA(t, wk, "main")
}

// versionDoorsGet: h's answer to GET path.
func versionDoorsGet(h http.Handler, path string) (int, string) {
	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", path, nil)
	req.Host = "localhost:5000"
	h.ServeHTTP(w, req)
	return w.Code, w.Body.String()
}

// Each page door takes a version of the page's store, bare or with the
// store's key; a token of a store that isn't the page's answers exactly as
// a version the page hasn't (status and body), even where its hash is one
// of the page's.
func TestVersionDoorsOfAPageTakeItsStoresTokens(t *testing.T) {
	wk, _, devHead := versionDoorsWiki(t)
	h := gateSignedIn(t, wk)
	for _, door := range []string{"/revision/main/p/", "/diff/main/p/"} {
		for _, v := range []string{devHead, devHead[:7], devHead + "@main"} {
			if code, body := versionDoorsGet(h, door+v); code != 200 {
				t.Errorf("%s%s: %d %.200s", door, v, code, body)
			}
		}
		unknown := strings.Repeat("0", 7) + devHead[7:]
		wantCode, want := versionDoorsGet(h, door+unknown)
		if wantCode != 404 {
			t.Fatalf("%s of an unknown version: %d", door, wantCode)
		}
		// (A key with "/" is no path segment: such a URL names another
		// page, as version form D has it.)
		for _, v := range []string{devHead + "@ops", devHead[:7] + "@dev", unknown + "@main"} {
			code, body := versionDoorsGet(h, door+v)
			if code != wantCode || strings.ReplaceAll(body, devHead[:7], "0000000") != want {
				t.Errorf("%s%s: %d %.300s; want as an unknown version's %d %.300s", door, v, code, body, wantCode, want)
			}
		}
	}
	// ?since= of a token of another store is a version the page hasn't
	// before this one: the one save, as for an unknown version.
	_, unknownSince := versionDoorsGet(h, "/diff/main/p/"+devHead+"?since="+strings.Repeat("0", 40))
	for _, v := range []string{devHead + "@ops", devHead + "@dev"} {
		if _, body := versionDoorsGet(h, "/diff/main/p/"+devHead+"?since="+url.QueryEscape(v)); body != unknownSince {
			t.Errorf("?since=%s: answered otherwise than an unknown version", v)
		}
	}
}

// A restore of the page takes a version of its store and refuses a
// token of a store that isn't the page's exactly as a version the page
// hasn't.
func TestVersionDoorsRestoreTakesItsStoresTokens(t *testing.T) {
	wk, first, devHead := versionDoorsWiki(t)
	gateSignedIn(t, wk) // alice an admin, who may restore
	sv := web(wk)
	post := func(v string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/restore/main/p/"+v, nil)
		r.SetPathValue("rest", "main/p/"+v)
		w := httptest.NewRecorder()
		underPagesLock(sv, sv.restoreRevision)(w, withAsker(r, access.AsUser("alice"), ""))
		return w
	}
	unknown := post(strings.Repeat("0", 7) + devHead[7:])
	for _, v := range []string{devHead + "@ops", devHead + "@dev"} {
		w := post(v)
		if w.Code != unknown.Code || strings.ReplaceAll(w.Body.String(), devHead[:7], "0000000") != unknown.Body.String() {
			t.Errorf("restore of %s: %d %.200s; want as an unknown version's %d %.200s", v, w.Code, w.Body.String(), unknown.Code, unknown.Body.String())
		}
	}
	if w := post(first[:7]); w.Code != http.StatusFound {
		t.Errorf("restore of p's first version: %d %.200s", w.Code, w.Body.String())
	}
}

// The Undo on Changes takes a token of the change's store, and answers a
// token of a store that isn't the wiki's, or a bare id (the store "" of a
// wiki kept whole, which this one isn't), exactly as an unknown change.
func TestVersionDoorsUndoReadsTheTokensStore(t *testing.T) {
	wk, _, head := versionDoorsWiki(t)
	sv := web(wk)
	undo := func(v string) *httptest.ResponseRecorder {
		return saveChangedPost(wk, "alice", "/changes/undo", url.Values{"sha": {v}}, underPagesLock(sv, sv.undoChangesRoute))
	}
	unknown := undo(strings.Repeat("0", 40))
	if unknown.Code != 404 {
		t.Fatalf("undo of an unknown change: %d %.200s", unknown.Code, unknown.Body.String())
	}
	for _, v := range []string{head, head[:7], head + "@ops", head + "@~/alice/home", head[:7] + "@dev"} {
		if w := undo(v); w.Code != unknown.Code || strings.ReplaceAll(w.Body.String(), v, "X") != strings.ReplaceAll(unknown.Body.String(), strings.Repeat("0", 40), "X") {
			t.Errorf("undo of %s: %d %.300s; want as an unknown change's %.300s", v, w.Code, w.Body.String(), unknown.Body.String())
		}
	}
	if w := undo(head[:7] + "@main"); w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "undone=") {
		t.Errorf("undo of the newest change: %d %q %.200s", w.Code, w.Header().Get("Location"), w.Body.String())
	}
}
