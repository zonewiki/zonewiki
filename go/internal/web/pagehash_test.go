package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// pageHashAsk: user's GET /api/page-hash/slug with the query q, its status
// and its answer.
func pageHashAsk(t *testing.T, wk *wiki.Wiki, user, slug string, q url.Values) (int, map[string]any) {
	t.Helper()
	r := httptest.NewRequest("GET", "/api/page-hash/"+slug+"?"+q.Encode(), nil)
	r.SetPathValue("slug", slug)
	w := httptest.NewRecorder()
	web(wk).apiPageHash(w, withAsker(r, access.AsUser(user), ""))
	var answer map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &answer)
	return w.Code, answer
}

// An open editor asks whether its page changed: the hash alone while it
// didn't; since bob's auto-save, his text and name, with nothing written
// (no version, bob's draft still his); a section editor gets its section
// and range. A page alice doesn't see is not there for her.
func TestAnEditorAsksWhetherItsPageChanged(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wk.Store.Cfg.Caps.History = true
	if err := wk.Store.GitSetup(); err != nil {
		t.Fatal(err)
	}
	wikitest.WithUsers(t, wk, "alice", "bob")
	p, private := "# P\n\none\n\n## S\n\ntwo\n", "# Mine\n"
	wikitest.LandTexts(t, wk, "", "Add p", map[string]*string{"p.md": &p, "spaces/~/bob/mine.md": &private})
	held := mdtext.ContentHash(p)
	if code, a := pageHashAsk(t, wk, "alice", "p", url.Values{"hash": {held}}); code != 200 || a["file_hash"] != held || a["content"] != nil {
		t.Fatalf("unchanged: %d %v", code, a)
	}
	bobs := "# P\n\none\n\n## S\n\ntwo, bob's\n"
	if w := saveChangedPost(wk, "bob", "/api/save/p", url.Values{"content": {bobs}, "file_hash": {held}}, underPagesLock(web(wk), web(wk).apiSave)); w.Code != 200 {
		t.Fatalf("bob's auto-save: %d %s", w.Code, w.Body)
	}
	head := wikitest.HeadSHA(t, wk)
	code, a := pageHashAsk(t, wk, "alice", "p", url.Values{"hash": {held}})
	if code != 200 || a["file_hash"] != mdtext.ContentHash(bobs) || a["content"] != bobs || a["by"] != "bob" {
		t.Errorf("changed: %d %v", code, a)
	}
	if wikitest.HeadSHA(t, wk) != head {
		t.Error("asking made a version")
	}
	if writer, err := wk.Shared.PathWriter(filepath.Join(wk.Store.Cfg.Data, "p.md")); err != nil || writer != "bob" {
		t.Errorf("the draft is %q's (%v), want still bob's", writer, err)
	}
	_, a = pageHashAsk(t, wk, "alice", "p", url.Values{"hash": {held}, "h": {"## S"}})
	if a["content"] != "## S\n\ntwo, bob's" || a["start_char"] != float64(len("# P\n\none\n\n")) || a["end_char"] != float64(len(bobs)) {
		t.Errorf("a section: %v", a)
	}
	if code, _ := pageHashAsk(t, wk, "alice", "spaces/~/bob/mine", url.Values{"hash": {"x"}}); code != 404 {
		t.Errorf("bob's private page, to alice: %d", code)
	}
}

// An editor's question whether its page changed isn't use: a tab left
// open asking doesn't keep a Zonewiki that exits when idle awake.
func TestAnEditorsQuestionIsNoUse(t *testing.T) {
	wk, _ := wikitest.ConfigWiki(t, "")
	at := wikitest.Clock(t, wk, time.Unix(5_000_000, 0))
	idle.asked.Store(false)
	idle.last.Store(at.UnixNano())
	t.Cleanup(func() { idle.asked.Store(false) })
	h := web(wk).countRequests(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	*at = at.Add(time.Minute)
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/page-hash/p?hash=x", nil))
	if idle.asked.Load() || idle.last.Load() != at.Add(-time.Minute).UnixNano() {
		t.Error("the editor's question counted as a request")
	}
}
