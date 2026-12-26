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
	adminSequencesFiles(t, dir, files)
}

// adminSequencesFiles: the files (by name) written in the intent's
// folder dir.
func adminSequencesFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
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
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"main/index": "# Home\n", "~/bob/journal/secretplan": "# Plan\n"})
	wikitest.OnStores(t, wk, "main", "~/bob/journal")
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
		for _, want := range []string{"1 change across spaces is left half done.", "1 has a part Zonewiki won't try again: the rest of the change may be made, that part wasn't. Check both stores", "0123456789abcdef", "a move of 2026-12-20T10:00:00Z",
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
	for _, want := range []string{"2 changes across spaces are left half done.", "in <code>main</code>: not known (weird)", "<code>ffffffffffffffff</code>: its record can't be read, as it is damaged or an older version of Zonewiki began it. No start finishes it: an admin must look at it (the server log says why)"} {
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

// adminSequencesUpload: the intent a move of main's upload to dev leaves
// where dev's write failed (store.landParts): dev's part landed with
// that noted, main's loss left as the only copy; and one of the wiki's
// root store, its part pending.
var adminSequencesUpload = map[string]map[string]string{
	"0123456789abcdef": {
		"intent.json": `{"format": 1, "id": "0123456789abcdef", "kind": "move", "user": "bob", "at": "2026-12-20T10:00:00Z", "pairs": null,
			"parts": [{"store": "dev", "before": "", "state": "landed", "version": "", "why": "a write of it failed: some of its files aren't there"},
			{"store": "main", "before": "", "state": "left", "version": "", "why": "a part before it didn't land whole: its files may be the only copy, keep them"}]}`,
		"part-1.json": `{"store": "dev", "user": "bob", "email": "", "message": "Move", "quiet": false, "writes": [{"rel": "dev/_uploads/p.png", "text": null, "upload": "` + strings.Repeat("a", 64) + `", "durable": false, "mayFail": true}], "expect": [], "also": null}`,
		"part-2.json": `{"store": "main", "user": "bob", "email": "", "message": "Move", "quiet": false, "writes": [{"rel": "main/_uploads/p.png", "text": null, "durable": false, "mayFail": false}], "expect": [], "also": null}`,
	},
	"1111111111111111": {
		"intent.json": `{"format": 1, "id": "1111111111111111", "kind": "tag", "user": "bob", "at": "2026-12-20T11:00:00Z", "pairs": null,
			"parts": [{"store": "", "before": "", "state": "pending", "version": ""}]}`,
		"part-1.json": `{"store": "", "user": "bob", "email": "", "message": "Tag", "quiet": false, "writes": [{"rel": "x.md", "text": "x\n", "durable": false, "mayFail": false}], "expect": [], "also": null}`,
	},
}

// A move of an upload whose write in dev failed: the notice says dev's
// part landed with a write failed and main's left as the only copy, to
// keep, never "changed meanwhile"; an admin is told to check both stores.
// A pending intent has its own line: tried again at the next start, or,
// without history, not finished by Zonewiki at all. The root store ""
// is named in words.
func TestAdminNoticeOfFailedUploadKeepsTheOnlyCopy(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"main/index": "# Home\n", "dev/index": "# Dev\n"})
	wikitest.OnStores(t, wk, "main", "dev")
	wikitest.WithUsers(t, wk, "bob", "dana")
	wk.Store.Settings().Users["dana"].Role = people.RoleAdmin
	sv := web(wk)
	top := wk.Store.StatePath("sequences")
	for id, files := range adminSequencesUpload {
		adminSequencesFiles(t, filepath.Join(top, id), files)
	}
	wk.Store.Cfg.Caps.History = true
	body := adminSequencesBody(t, sv, "/admin/users")
	for _, want := range []string{"Check both stores before you take anything away by hand",
		"in <code>dev</code>: landed, but a write of it failed: some of its files aren&#39;t there",
		"in <code>main</code>: left, never tried again: a part before it didn&#39;t land whole: its files may be the only copy, keep them",
		"1 isn't finished yet: Zonewiki tries again at the next start. Where one is still here after it, the server log says what it waits for", "in the wiki&#39;s root: not landed yet: tried again at the next start"} {
		if !strings.Contains(body, want) {
			t.Errorf("lacks %q", want)
		}
	}
	if strings.Contains(body, "changed meanwhile") {
		t.Error("main's copy said to have changed meanwhile")
	}
	wk.Store.Cfg.Caps.History = false
	body = adminSequencesBody(t, sv, "/admin/users")
	if !strings.Contains(body, "without history Zonewiki can&#39;t tell what landed, so it won&#39;t finish it by itself") || strings.Contains(body, "next start") {
		t.Error("without history, a retry promised")
	}
}

// A part pending behind a gain left, or behind a part of a state not
// known, is never said to be tried again: the start stops before it, so
// it is kept for an admin, and its sequence counted with those left.
func TestAdminNoticeOfPartBehindAStopKeptForAnAdmin(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"main/index": "# Home\n", "dev/index": "# Dev\n"})
	wikitest.OnStores(t, wk, "main", "dev")
	wikitest.WithUsers(t, wk, "dana")
	wk.Store.Settings().Users["dana"].Role = people.RoleAdmin
	wk.Store.Cfg.Caps.History = true
	sv := web(wk)
	top := wk.Store.StatePath("sequences")
	for id, first := range map[string]string{"aaaaaaaaaaaaaaaa": "left", "bbbbbbbbbbbbbbbb": "weird"} {
		adminSequencesFiles(t, filepath.Join(top, id), map[string]string{
			"intent.json": `{"format": 1, "id": "` + id + `", "kind": "tag", "user": "bob", "at": "2026-12-20T10:00:00Z", "pairs": null,
				"parts": [{"store": "dev", "before": "", "state": "` + first + `", "version": ""}, {"store": "main", "before": "", "state": "pending", "version": ""}]}`,
			"part-1.json": `{"store": "dev", "user": "bob", "email": "", "message": "Tag", "quiet": false, "writes": [{"rel": "dev/a.md", "text": "a\n", "durable": false, "mayFail": false}], "expect": [], "also": null}`,
			"part-2.json": `{"store": "main", "user": "bob", "email": "", "message": "Tag", "quiet": false, "writes": [{"rel": "main/b.md", "text": "b\n", "durable": false, "mayFail": false}], "expect": [], "also": null}`,
		})
	}
	body := adminSequencesBody(t, sv, "/admin/users")
	for _, want := range []string{"2 have a part Zonewiki won't try again", "in <code>dev</code>: not known (weird): never tried, kept for an admin",
		"in <code>main</code>: not landed yet: a part before it stops the start, so it is kept for an admin"} {
		if !strings.Contains(body, want) {
			t.Errorf("lacks %q", want)
		}
	}
	if strings.Contains(body, "next start") || strings.Contains(body, "finished yet") {
		t.Error("a retry promised for a part the start never reaches")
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
			"key": "dev", "direction": "erase", "erase": {"owner": "", "lists": ["hushlist"], "archives": ["dev-1790000000"]}, "stage": "`+stage+`"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		body := adminSequencesBody(t, web(wk), "/admin/wiki")
		if !strings.Contains(body, "<code>dev</code> being deleted for good since 2026-12-20T10:00:00Z") || strings.Contains(body, "hushlist") || strings.Contains(body, "dev-1790000000") {
			t.Errorf("%q: the notice %s", stage, body)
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
