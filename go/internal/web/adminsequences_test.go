package web

import (
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/wiki/wikitest"
)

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

// A record that can't be read shows on both admin tabs by its id alone, here a
// move Zonewiki 0.10 left that no start set aside: no file of it is named. None
// open: no notice. .zone/sequences unlistable: a notice that it can't be read,
// never none.
func TestAdminNoticeOfARecordThatCantBeRead(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"main/index": "# Home\n", "~/bob/journal/secretplan": "# Plan\n"})
	wikitest.OnStores(t, wk, "main", "~/bob/journal")
	wikitest.WithUsers(t, wk, "bob", "dana")
	wk.Store.Settings().Users["dana"].Role = people.RoleAdmin
	sv := web(wk)
	if body := adminSequencesBody(t, sv, "/admin/users"); strings.Contains(body, "admin-sequences") {
		t.Error("a notice with no record open")
	}
	top := wk.Store.StatePath("sequences")
	for id, text := range map[string]string{
		"0123456789abcdef": `{"format": 1, "id": "0123456789abcdef", "kind": "move", "user": "bob", "at": "2026-12-20T10:00:00Z", "pairs": [["~/bob/journal/secretplan.md", "main/plan.md"]],
			"parts": [{"store": "main", "before": "", "state": "landed", "version": ""}, {"store": "~/bob/journal", "before": "", "state": "left", "version": ""}]}`,
		"ffffffffffffffff": "{",
	} {
		dir := filepath.Join(top, id)
		if err := errors.Join(os.MkdirAll(dir, 0o700), os.WriteFile(filepath.Join(dir, "intent.json"), []byte(text), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{"/admin/users", "/admin/wiki"} {
		body := adminSequencesBody(t, sv, path)
		const unread = "</code>: its record can't be read, as it is damaged or an older version of Zonewiki began it. No start finishes it: an admin must look at it (the server log says why)"
		for _, want := range []string{"2 records of spaces being deleted for good are open.", "<code>0123456789abcdef" + unread, "<code>ffffffffffffffff" + unread} {
			if !strings.Contains(body, want) {
				t.Errorf("%s lacks %q", path, want)
			}
		}
		if strings.Contains(body, "secretplan") || strings.Contains(body, "tries again at the next start") {
			t.Errorf("%s names bob's private page, or promises a retry", path)
		}
	}
	if err := os.Rename(top, top+".aside"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(top, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/admin/users", "/admin/wiki"} {
		if body := adminSequencesBody(t, sv, path); !strings.Contains(body, "can't read its records of spaces being deleted for good") {
			t.Errorf("%s: no notice that the records can't be read", path)
		}
	}
}

// A space being deleted for good shows by its key and time alone, no
// list's or archive's name; one held up by a folder at its place again
// says what to do.
func TestAdminNoticeOfASpaceDeletedForGood(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"main/index": "# Home\n", "dev/p": "# P\n"})
	wikitest.OnStores(t, wk, "main", "dev")
	wikitest.WithUsers(t, wk, "dana")
	wk.Store.Settings().Users["dana"].Role = people.RoleAdmin
	const id = "0123456789abcdef"
	dir := wk.Store.StatePath("sequences", id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for stage, held := range map[string]bool{"": false, "gone": true} {
		if err := os.WriteFile(filepath.Join(dir, "intent.json"), []byte(`{"format": 2, "id": "`+id+`", "kind": "space", "user": "dana", "at": "2026-12-20T10:00:00Z",
			"key": "dev", "direction": "erase", "erase": {"owner": "", "lists": ["hushlist"]}, "stage": "`+stage+`"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		body := adminSequencesBody(t, web(wk), "/admin/wiki")
		if !strings.Contains(body, "<code>dev</code> being deleted for good since 2026-12-20T10:00:00Z") || strings.Contains(body, "hushlist") {
			t.Errorf("%q: the notice %s", stage, body)
		}
		if !strings.Contains(body, "1 deletion isn't finished yet: Zonewiki tries again at the next start") {
			t.Errorf("%q: not said to be tried again", stage)
		}
		if strings.Contains(body, "is at its place again") != held {
			t.Errorf("%q: says a folder is in its way %v, want %v", stage, !held, held)
		}
	}
	if err := errors.Join(os.Remove(filepath.Join(dir, "intent.json")), os.Mkdir(filepath.Join(dir, "space"), 0o700)); err != nil {
		t.Fatal(err)
	}
	if body := adminSequencesBody(t, web(wk), "/admin/wiki"); !strings.Contains(body, "deletion for good is lost") || !strings.Contains(body, "<code>.zone/sequences/"+id+"</code>") {
		t.Errorf("its record lost: %s", body)
	}
}
