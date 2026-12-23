package web

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/mcp"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// oldSlugWeb: oldSlugDo on oldSlugWiki with the redirect table text.
func oldSlugWeb(t *testing.T, table string) func(user, method, target string, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	return oldSlugDo(t, oldSlugWiki(t), table)
}

// oldSlugWiki: a wiki with alice in dev and ops, bob in the main space
// alone.
func oldSlugWiki(t *testing.T) *wiki.Wiki {
	t.Helper()
	wk := wikitest.New(t, map[string]string{"main/index": "# M\n", "main/garden/beds": "# Beds\n", "main/dev/plan": "# Main's\n",
		"main/dev/only": "# Only\n", "main/dev/sub/x": "# Main's\n", "main/spare": "# Spare\n", "dev/plan": "# Roadmap\n", "dev/shy": "---\ntags: [noshare]\n---\n# Shy\n",
		"dev/hid/a": "---\ntags: [noshare]\n---\n# Hid\n", "ops/run": "# Run\n", "dev/sub/y": "# Y\n",
		"~/alice/home/a": "# A\n"})
	wikitest.WithGroups(t, wk, nil, "alice:dev,ops", "bob")
	return wk
}

// oldSlugDo: wk's folder taken again with the redirect table text in it; a
// request of user's ("" signed out, "alice, sharing" hers in sharing mode).
func oldSlugDo(t *testing.T, wk *wiki.Wiki, table string) func(user, method, target string, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	wikitest.WithRedirects(t, wk, table)
	cookies := map[string]string{"alice": gateSession(t, wk, "alice").String(), "bob": gateSession(t, wk, "bob").String()}
	cookies["alice, sharing"] = cookies["alice"] + "; zone-sharing=1"
	h := web(wk).NewHandler()
	return func(user, method, target string, form url.Values) *httptest.ResponseRecorder {
		t.Helper()
		header := http.Header{}
		if c := cookies[user]; c != "" {
			header.Set("Cookie", c)
		}
		return gatesDo(t, h, method, "localhost:5000", target, header, form)
	}
}

const oldSlugWebTable = "\tmain\nspaces/dev\tdev\nspaces/ops\tops\nspaces/~/alice\t~/alice/home\nspaces\t\n"

// oldSlugGoes: where a response redirects ("" no redirect).
func oldSlugGoes(w *httptest.ResponseRecorder) string {
	if w.Code != http.StatusFound {
		return ""
	}
	return w.Header().Get("Location")
}

// The page, its editor, its history and the folder view lead an old
// address on, HEAD as GET, the query kept; a page now at the address wins;
// a new page's name in a space the asker sees opens its editor, though an
// old page had it; and a signed-out request signs in first, with the old
// address to come back to.
func TestAnOldAddressLeadsToThePageNow(t *testing.T) {
	do := oldSlugWeb(t, oldSlugWebTable)
	for target, want := range map[string]string{
		"/page/garden/beds":               "/page/main/garden/beds",
		"/page/garden/beds.md":            "/page/main/garden/beds",
		"/page/spaces/dev/plan?a=1&b=%2F": "/page/dev/plan?a=1&b=%2F",
		"/page/spaces/~/alice/a":          "/page/~/alice/home/a",
		"/edit/spaces/dev/plan?section=1": "/edit/dev/plan?section=1",
		"/edit/spaces/~/alice/a":          "/edit/~/alice/home/a",
		"/history/garden/beds":            "/history/main/garden/beds",
		"/history/spaces/~/alice/a":       "/history/~/alice/home/a",
		"/folder/spaces/dev?sort=edited":  "/folder/dev?sort=edited",
		"/folder/garden":                  "/folder/main/garden",
		"/folder/":                        "/folder/main",
		"/folder/spaces/~/alice":          "/folder/~/alice/home",
		"/page/dev/only":                  "/page/main/dev/only", // dev is a space now: nothing at the address, and "create this page" gives way
		"/page/dev/plan":                  "",
		"/edit/dev/only":                  "",
		"/folder/dev":                     "",
		"/page/spaces/dev/none":           "",
		"/folder/spaces/none":             "",
	} {
		for _, method := range []string{"GET", "HEAD"} {
			if w := do("alice", method, target, nil); oldSlugGoes(w) != want {
				t.Errorf("%s %s: %d to %q, not %q", method, target, w.Code, w.Header().Get("Location"), want)
			}
		}
	}
	if w := do("alice", "GET", "/page/dev/none", nil); oldSlugGoes(w) != "/edit/dev/none" {
		t.Errorf("a page that isn't there: %d to %q", w.Code, w.Header().Get("Location"))
	}
	if to := oldSlugGoes(do("", "GET", "/page/spaces/dev/plan", nil)); !strings.HasPrefix(to, "/login?") || !strings.Contains(to, "spaces") {
		t.Errorf("signed out: to %q", to)
	}
}

// A link Zonewiki makes now, a red link's (?on=) or one with where it leads
// from (?from=), is no old bookmark: the editor of the new page opens, and
// a name of no space they see answers as without the table.
func TestARedLinkOpensItsEditorOverAnOldAddress(t *testing.T) {
	do := oldSlugWeb(t, oldSlugWebTable)
	for target, want := range map[string]string{
		"/page/dev/only?on=dev/plan":     "/edit/dev/only?on=dev%2Fplan",
		"/page/dev/only?from=group:dev":  "/edit/dev/only?from=group:dev",
		"/page/spaces/dev/plan?on=dev/x": "",
	} {
		if w := do("alice", "GET", target, nil); oldSlugGoes(w) != want {
			t.Errorf("%s: %d to %q, not %q", target, w.Code, w.Header().Get("Location"), want)
		}
	}
}

// A folder that can't be read in a space they see is no matter to an old
// address of another place, nor told to who isn't led on: who sees the
// space gets the error they got without the table, bob the 404. A page
// that may be at the address now, but can't be read, is never answered by
// where an old one of the name went.
func TestAnUnreadableFolderStopsNoOtherOldAddress(t *testing.T) {
	wikitest.OnDiskOnly(t, "a folder no one can read")
	wk := oldSlugWiki(t)
	do := oldSlugDo(t, wk, oldSlugWebTable)
	dir := filepath.Join(wk.Store.Cfg.Data, "dev", "sub")
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	for _, c := range []struct {
		user, target string
		code         int
		to           string
	}{
		{"alice", "/folder/garden", http.StatusFound, "/folder/main/garden"},
		{"alice", "/folder/spaces/ops", http.StatusFound, "/folder/ops"},
		{"alice", "/folder/", http.StatusFound, "/folder/main"},
		{"alice", "/folder/spaces/~/bob", http.StatusInternalServerError, ""},
		{"alice", "/folder/spaces/~/nobody", http.StatusInternalServerError, ""},
		{"alice", "/folder/dev/sub", http.StatusInternalServerError, ""},
		{"alice", "/page/dev/sub/x", http.StatusInternalServerError, ""},
		{"bob", "/folder/spaces/ops", http.StatusNotFound, ""},
		{"bob", "/folder/garden", http.StatusFound, "/folder/main/garden"},
	} {
		if w := do(c.user, "GET", c.target, nil); w.Code != c.code || w.Header().Get("Location") != c.to {
			t.Errorf("%s: %s: %d to %q, not %d to %q", c.user, c.target, w.Code, w.Header().Get("Location"), c.code, c.to)
		}
	}
}

// A page deleted at the address offers to come back, though an old page
// had the address; never made there, the redirect wins over making it.
func TestADeletedPageWinsOverAnOldAddress(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"main/dev/gone": "# Main's\n", "dev/plan": "# Roadmap\n"})
	wikitest.WithGroups(t, wk, nil, "alice:dev")
	storetest.GitOn(t, wk.Store, "dev")
	do := oldSlugDo(t, wk, oldSlugWebTable)
	if to := oldSlugGoes(do("alice", "GET", "/page/dev/gone", nil)); to != "/page/main/dev/gone" {
		t.Errorf("before a page is there: to %q", to)
	}
	text := "# Dev's\n"
	wikitest.LandTexts(t, wk, "alice", "Create", map[string]*string{"dev/gone.md": &text})
	wikitest.LandTexts(t, wk, "alice", "Delete", map[string]*string{"dev/gone.md": nil})
	if w := do("alice", "GET", "/page/dev/gone", nil); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "/restore-deleted/dev/gone/") {
		t.Errorf("deleted: %d to %q", w.Code, w.Header().Get("Location"))
	}
}

// Who doesn't see the page's place gets the very answer of an old address
// where nothing ever was, and so does sharing mode for a page not for
// sharing, whose view elsewhere says "Hidden page".
func TestAnOldAddressTellsNothingOfAPageNotSeen(t *testing.T) {
	do := oldSlugWeb(t, oldSlugWebTable)
	for _, c := range []struct{ user, there, never string }{
		{"bob", "/page/spaces/dev/plan", "/page/spaces/dev/none"},
		{"bob", "/page/spaces/dev/plan", "/page/spaces/none/plan"},
		{"bob", "/edit/spaces/dev/plan", "/edit/spaces/none/plan"},
		{"bob", "/history/spaces/dev/plan", "/history/spaces/none/plan"},
		{"bob", "/folder/spaces/dev", "/folder/spaces/none"},
		{"bob", "/page/spaces/~/alice/a", "/page/spaces/~/alice/z"},
		{"bob", "/page/spaces/~/alice/a", "/page/spaces/~/nobody/a"},
		{"bob", "/folder/spaces/~/alice", "/folder/spaces/~/nobody"},
		{"alice, sharing", "/page/spaces/dev/shy", "/page/spaces/dev/none"},
		{"alice, sharing", "/folder/spaces/dev/hid", "/folder/spaces/dev/none"},
	} {
		w, never := do(c.user, "GET", c.there, nil), do(c.user, "GET", c.never, nil)
		_, was, _ := strings.Cut(c.there[1:], "/")
		_, none, _ := strings.Cut(c.never[1:], "/")
		body := strings.ReplaceAll(never.Body.String(), none, was) // the answer may quote the name typed
		if w.Code != never.Code || w.Code < 400 || w.Body.String() != body || !reflect.DeepEqual(w.Header(), never.Header()) {
			t.Errorf("%s: %s answers %d %v %q, %s %d %v %q", c.user, c.there, w.Code, w.Header(), w.Body, c.never, never.Code, never.Header(), body)
		}
	}
	if to := oldSlugGoes(do("alice", "GET", "/page/spaces/dev/shy", nil)); to != "/page/dev/shy" {
		t.Errorf("not in sharing mode: to %q", to)
	}
}

// No write follows an old address: it answers as for no page, and the page
// stays.
func TestAWriteToAnOldAddressLeadsNowhere(t *testing.T) {
	do := oldSlugWeb(t, oldSlugWebTable)
	for _, target := range []string{"/edit/spaces/dev/plan", "/api/save/spaces/dev/plan", "/delete/spaces/dev/plan", "/append/spaces/dev/plan",
		"/rename/spaces/dev/plan"} {
		w := do("alice", "POST", target, url.Values{"content": {"# Lost\n"}, "text": {"x"}, "new_name": {"y"}})
		if w.Code < 400 || strings.Contains(w.Header().Get("Location"), "dev/plan") {
			t.Errorf("POST %s: %d to %q", target, w.Code, w.Header().Get("Location"))
		}
	}
	if w := do("alice", "GET", "/page/dev/plan", nil); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Roadmap") {
		t.Errorf("the page after them: %d", w.Code)
	}
}

// With a damaged table every old address answers as before there was one.
func TestADamagedRedirectTableLeadsNowhere(t *testing.T) {
	do := oldSlugWeb(t, oldSlugWebTable+"broken\n")
	for _, target := range []string{"/page/spaces/dev/plan", "/page/garden/beds", "/folder/spaces/dev"} {
		if w := do("alice", "GET", target, nil); w.Code != http.StatusNotFound {
			t.Errorf("%s: %d", target, w.Code)
		}
	}
	if w := do("alice", "GET", "/page/dev/plan", nil); w.Code != http.StatusOK {
		t.Errorf("a page now: %d", w.Code)
	}
}

// A connection that only reads is refused every tool that writes, with an
// old address too, for its being so: at the door, before a tool looks at
// the address.
func TestOldSlugMCPWriteOfAReadOnlyConnection(t *testing.T) {
	wk := oldSlugWiki(t)
	wikitest.WithRedirects(t, wk, oldSlugWebTable)
	r := withAsker(httptest.NewRequest("POST", "/mcp", nil), access.Less{ReadOnly: true}.Asker("alice"), "")
	before := wikitest.DoorsFiles(t, wk)
	for name, tool := range mcp.ToolTable {
		if tool.Writes == mcp.ToolWritesNothing {
			continue
		}
		args := jsonobj.Obj{"slug": json.RawMessage(`"garden/beds"`), "content": json.RawMessage(`"# New"`)}
		if _, err := web(wk).callMCPTool(r, name, args); err == nil || err.Error() != wiki.MsgReadOnlyConnection.With().String() {
			t.Errorf("%s: %v", name, err)
		}
	}
	if !maps.Equal(wikitest.DoorsFiles(t, wk), before) {
		t.Error("a refused write changed a file")
	}
}
