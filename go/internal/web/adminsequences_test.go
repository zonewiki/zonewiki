package web

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/wiki/wikitest"
)

// adminSequencesWrite: an intent in the wiki's .zone/sequences as a stop
// left it: bob's private plan moved to main, main's gain landed, bob's
// loss left.
func adminSequencesWrite(t *testing.T, top string) {
	t.Helper()
	dir := filepath.Join(top, "0123456789abcdef")
	files := map[string]string{
		"intent.json": `{"format": 1, "id": "0123456789abcdef", "kind": "move", "user": "bob", "at": "2026-12-20T10:00:00Z", "pairs": [["~/bob/journal/secretplan.md", "main/plan.md"]],
			"parts": [{"store": "main", "before": "", "state": "landed", "version": ""}, {"store": "~/bob/journal", "before": "", "state": "left", "version": ""}]}`,
		"part-1.json": `{"store": "main", "user": "bob", "email": "", "message": "Move", "quiet": false, "writes": [{"rel": "main/plan.md", "text": "# Plan\n", "durable": false, "mayFail": false}], "expect": [{"rel": "main/plan.md", "sha256": ""}], "also": null}`,
		"part-2.json": `{"store": "~/bob/journal", "user": "bob", "email": "", "message": "Move", "quiet": false, "writes": [{"rel": "~/bob/journal/secretplan.md", "text": null, "durable": false, "mayFail": false}], "expect": [], "also": null}`,
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// adminSequencesBody: the admin dana's tab at path, as sv shows it.
func adminSequencesBody(t *testing.T, sv *Server, path string) string {
	t.Helper()
	w := httptest.NewRecorder()
	r := withUser(httptest.NewRequest("GET", path, nil), "dana")
	if path == "/admin/users" {
		sv.usersPage(w, r)
	} else {
		sv.adminWikiPage(w, r)
	}
	if w.Code != 200 {
		t.Fatalf("%s: %d", path, w.Code)
	}
	return w.Body.String()
}

// An intent with a part left shows on both admin tabs: its id, kind and
// each part's store and state; main's file named (dana reads main),
// bob's private journal by its key and a count alone, never its page's
// name. None open: no notice. An intent that can't be read shown by its
// id, a state not known as such. .zone/sequences unlistable: a notice that
// it can't be read, never none.
func TestAdminNoticeOfLeftSequenceNamesOnlyReadStores(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"main/index": "# Home\n", "~/bob/journal/secretplan": "# Plan\n"})
	wikitest.OnSpaceStores(t, wk, "main", "~/bob/journal")
	wikitest.WithUsers(t, wk, "bob", "dana")
	wk.Store.Settings().Users["dana"].Role = people.RoleAdmin
	sv := web(wk)
	if body := adminSequencesBody(t, sv, "/admin/users"); strings.Contains(body, "admin-sequences") {
		t.Error("a notice with no sequence open")
	}
	top := wk.Store.StatePath("sequences")
	adminSequencesWrite(t, top)
	for _, path := range []string{"/admin/users", "/admin/wiki"} {
		body := adminSequencesBody(t, sv, path)
		_, notice, _ := strings.Cut(body, "admin-sequences")
		notice, _, _ = strings.Cut(notice, "</div>")
		for _, want := range []string{"1 change across spaces is left half done, 1 with a part", "0123456789abcdef", "a move of 2026-12-20T10:00:00Z",
			"in <code>main</code>: landed: <code>main/plan.md</code>", "in <code>~/bob/journal</code>: left", ": 1 file you don't read"} {
			if !strings.Contains(notice, want) {
				t.Errorf("%s: notice %q lacks %q", path, notice, want)
			}
		}
		if strings.Contains(body, "secretplan") {
			t.Errorf("%s names bob's private page", path)
		}
	}
	bad := filepath.Join(top, "ffffffffffffffff")
	if err := os.Mkdir(bad, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bad, "intent.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	intent := filepath.Join(top, "0123456789abcdef", "intent.json")
	b, err := os.ReadFile(intent)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(intent, []byte(strings.Replace(string(b), `"landed"`, `"weird"`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	body := adminSequencesBody(t, sv, "/admin/users")
	for _, want := range []string{"2 changes across spaces are left half done, 1 with a part", "in <code>main</code>: not known (weird)", "<code>ffffffffffffffff</code>: its record can't be read"} {
		if !strings.Contains(body, want) {
			t.Errorf("lacks %q", want)
		}
	}
	if err := os.Rename(top, top+".aside"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(top, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/admin/users", "/admin/wiki"} {
		if body := adminSequencesBody(t, sv, path); !strings.Contains(body, "can't read its record of changes across spaces") {
			t.Errorf("%s: no notice that the intents can't be read", path)
		}
	}
}
