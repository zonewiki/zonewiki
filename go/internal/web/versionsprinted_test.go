package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/wiki"
)

// On a space's store every version a page door prints is bare, the
// space in the page's address beside it: page links bare and whole, no
// "@" on the history, a diff or a revision. A list door names the store:
// Changes' Undo field the whole id with "@main", the address an undo
// comes back to with the whole id (undone) or the first 12 of what was
// asked (undo_refused), each with the store.
func TestVersionsPrintedOnASpacesStore(t *testing.T) {
	t.Parallel()
	wk, first, head := versionDoorsWiki(t)
	h := gateSignedIn(t, wk)
	_, hist := versionDoorsGet(h, "/history/main/p")
	for _, want := range []string{`href="/revision/main/p/` + first + `"`, `href="/diff/main/p/` + head + `"`, `href="/diff/main/p/` + first + `"`} {
		if !strings.Contains(hist, want) {
			t.Errorf("the history lacks %s", want)
		}
	}
	_, diff := versionDoorsGet(h, "/diff/main/p/"+head)
	_, rev := versionDoorsGet(h, "/revision/main/p/"+first[:7])
	_, changes := versionDoorsGet(h, "/changes")
	if !strings.Contains(diff, `href="/diff/main/p/`+first+`" class="btn">← Older</a>`) {
		t.Errorf("the diff's Older link isn't %s's: %.2000s", first, diff)
	}
	if !strings.Contains(changes, `<input type="hidden" name="sha" value="`+head+`@main">`) {
		t.Errorf("Changes' Undo field isn't the whole id %s", head)
	}
	if _, d := versionDoorsGet(h, "/diff/main/p/"+first); !strings.Contains(d, `href="/diff/main/p/`+head+`" class="btn">Newer →</a>`) {
		t.Errorf("the first diff's Newer link isn't %s's: %.2000s", head, d)
	}
	for name, body := range map[string]string{"history": hist, "diff": diff, "revision": rev} {
		if strings.Contains(body, head+"@") || strings.Contains(body, first+"@") || strings.Contains(body, first[:7]+"@") || strings.Contains(body, head[:7]+"@") {
			t.Errorf("the %s page prints a version with a store", name)
		}
	}
	sv := web(wk)
	undo := func(v ...string) *http.Response {
		return postForm(underPagesLock(sv, sv.undoChangesRoute), "alice", "/changes/undo", "main/p", url.Values{"sha": v}).Result()
	}
	refused := undo(first + "@main") // p changed again since: not undone
	if loc := refused.Header.Get("Location"); refused.StatusCode != http.StatusSeeOther || loc != "/changes?undo_refused="+first[:12]+"%40main" {
		t.Errorf("a refused undo comes back to %d %q; want undo_refused=%s@main", refused.StatusCode, loc, first[:12])
	}
	done := undo(head + "@main")
	if loc := done.Header.Get("Location"); done.StatusCode != http.StatusSeeOther || !strings.HasPrefix(loc, "/changes?undone=") ||
		len(strings.TrimPrefix(loc, "/changes?undone=")) != len(head+"%40main") || !strings.HasSuffix(loc, "%40main") {
		t.Errorf("an undo comes back to %d %q; want undone= a whole id @main", done.StatusCode, loc)
	}
}

// A row of Changes offers its Undo, and a session's, by the list door's
// token: <hash>@<space> where the change is kept in a space's store, the
// bare hash on the one store "".
func TestVersionsPrintedChangesUndoFieldsCarryTheStore(t *testing.T) {
	t.Parallel()
	id := storage.Version(strings.Repeat("3f2a9c1", 5) + "abcde")
	for _, c := range []struct {
		key  storage.StoreKey
		want string
	}{{"", string(id)}, {"dev", string(id) + "@dev"}, {"~/alice/home", string(id) + "@~/alice/home"}} {
		v := wiki.VersionAt{Store: c.key, ID: id}
		view := changesPageView{Back: "/changes", Days: []changeDay{{Label: "Today", Rows: []changeRow{
			{Time: "10:00", What: "Edit b", UndoOffer: wiki.UndoOffer{Undo: v, Session: []wiki.VersionAt{v, v}, SessionSays: "two"}}}}}}
		var b strings.Builder
		if err := templates.ExecuteTemplate(&b, "history/changes.html/body", view); err != nil {
			t.Fatal(err)
		}
		field := `<input type="hidden" name="sha" value="` + c.want + `">`
		if n := strings.Count(b.String(), field); n != 3 {
			t.Errorf("store %q: %d fields %s, want 3 (the Undo, the session's two): %.1500s", c.key, n, field, b.String())
		}
	}
}
