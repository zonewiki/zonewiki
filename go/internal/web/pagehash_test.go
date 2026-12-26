package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// pageHashAsk: user's POST /api/page-hash/slug with the query q, its status
// and its answer.
func pageHashAsk(t *testing.T, wk *wiki.Wiki, user, slug string, q url.Values) (int, map[string]any) {
	t.Helper()
	r := httptest.NewRequest("POST", "/api/page-hash/"+slug+"?"+q.Encode(), nil)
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
	wikitest.WithUsers(t, wk, "alice", "bob")
	storetest.GitOn(t, wk.Store, "~/bob/home") // bob's store has no folder before its first write
	p, private := "# P\n\none\n\n## S\n\ntwo\n", "# Mine\n"
	wikitest.LandTexts(t, wk, "", "Add p", map[string]*string{"main/p.md": &p})
	wikitest.LandTexts(t, wk, "", "Add mine", map[string]*string{layouttest.Own("bob", "mine.md"): &private})
	held := mdtext.ContentHash(p)
	if code, a := pageHashAsk(t, wk, "alice", "main/p", url.Values{"hash": {held}}); code != 200 || a["file_hash"] != held || a["content"] != nil {
		t.Fatalf("unchanged: %d %v", code, a)
	}
	bobs := "# P\n\none\n\n## S\n\ntwo, bob's\n"
	if w := postForm(underPagesLock(web(wk), web(wk).apiSave), "bob", "/api/save/main/p", "main/p", url.Values{"content": {bobs}, "file_hash": {held}}); w.Code != 200 {
		t.Fatalf("bob's auto-save: %d %s", w.Code, w.Body)
	}
	head := wikitest.HeadSHA(t, wk, "main")
	code, a := pageHashAsk(t, wk, "alice", "main/p", url.Values{"hash": {held}})
	if code != 200 || a["file_hash"] != mdtext.ContentHash(bobs) || a["content"] != bobs || a["by"] != "bob" {
		t.Errorf("changed: %d %v", code, a)
	}
	if wikitest.HeadSHA(t, wk, "main") != head {
		t.Error("asking made a version")
	}
	if writer, err := wk.Shared.PathWriter(filepath.Join(wk.Store.Cfg.Data, "main/p.md")); err != nil || writer != "bob" {
		t.Errorf("the draft is %q's (%v), want still bob's", writer, err)
	}
	_, a = pageHashAsk(t, wk, "alice", "main/p", url.Values{"hash": {held}, "h": {"## S"}})
	if a["content"] != "## S\n\ntwo, bob's" || a["start_char"] != float64(len("# P\n\none\n\n")) || a["end_char"] != float64(len(bobs)) {
		t.Errorf("a section: %v", a)
	}
	if code, _ := pageHashAsk(t, wk, "alice", layouttest.Own("bob", "mine"), url.Values{"hash": {"x"}}); code != 404 {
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
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/page-hash/p?hash=x", nil))
	if idle.asked.Load() || idle.last.Load() != at.Add(-time.Minute).UnixNano() {
		t.Error("the editor's question counted as a request")
	}
}

// An editor's question keeps the text it hands out as a base only where
// no list has it yet (a hand edit, not a save, which kept its own): an
// idle editor asking after each of bob's saves of a long page pushes out
// no other editor's base, so carol's save from her /edit still merges.
func TestAnEditorsQuestionKeepsNoBaseTwice(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice", "bob", "carol")
	p := "# P\n\nbob\n\ncarol\n\n" + strings.Repeat("long ", 1<<18) + "\n" // 1.25 MB: 20 MB of bases in 16 versions
	wikitest.LandTexts(t, wk, "", "Add p", map[string]*string{"main/p.md": &p})
	carols := wk.Pages.KeepGivenBase(p) // carol's /edit
	alices, held := carols, carols
	for i := range 20 {
		bobs := strings.Replace(p, "bob\n", fmt.Sprintf("bob %d\n", i), 1)
		if w := postForm(underPagesLock(web(wk), web(wk).apiSave), "bob", "/api/save/main/p", "main/p", url.Values{"content": {bobs}, "file_hash": {held}, "merge": {"1"}}); w.Code != 200 {
			t.Fatalf("bob's save %d: %d %s", i, w.Code, w.Body)
		}
		held = mdtext.ContentHash(bobs)
		_, a := pageHashAsk(t, wk, "alice", "main/p", url.Values{"hash": {alices}})
		alices = a["file_hash"].(string)
	}
	mine := strings.Replace(p, "carol\n", "carol's\n", 1)
	if w := postForm(underPagesLock(web(wk), web(wk).apiSave), "carol", "/api/save/main/p", "main/p", url.Values{"content": {mine}, "file_hash": {carols}, "merge": {"1"}}); w.Code != 200 {
		t.Errorf("carol's save from her /edit, lines not clashing: %d %s", w.Code, w.Body)
	}
	// A hand edit no save kept: kept, for the editor's next save to merge from.
	hand := "# P\n\nby hand\n"
	wikitest.ByHand(t, wk, "main/p.md", &hand)
	if _, a := pageHashAsk(t, wk, "alice", "main/p", url.Values{"hash": {alices}}); a["content"] != hand {
		t.Fatalf("a hand edit: %v", a)
	}
	if text, kept := wk.Pages.BaseText(mdtext.ContentHash(hand)); !kept || text != hand {
		t.Error("a hand edit handed out isn't kept as a base")
	}
}
