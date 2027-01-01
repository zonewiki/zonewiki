package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// brokenPastWeb: alice in zeta, bob in dev and zeta, dana an admin in
// neither; a page deleted and one changed by bob in each space. do: a
// request of user's ("" a visitor; "bob, sharing": his in sharing mode).
func brokenPastWeb(t *testing.T) (wk *wiki.Wiki, do func(user, method, target string, form url.Values) *httptest.ResponseRecorder) {
	t.Helper()
	wk = wikitest.New(t, map[string]string{"main/index": "# M\n", "dev/index": "# D\n", "zeta/index": "# Z\n"})
	wikitest.WithGroups(t, wk, nil, "alice:zeta", "bob:dev,zeta", "dana")
	wk.Store.Settings().Users["dana"].Role = people.RoleAdmin
	storetest.GitOn(t, wk.Store, "dev", "zeta")
	for _, folder := range []string{"main", "dev", "zeta"} {
		one, two := "# P\n", "# P\n\ntwo\n"
		wikitest.LandTexts(t, wk, "bob", "Create", map[string]*string{folder + "/gone.md": &one, folder + "/p.md": &one, folder + "/f/x.md": &one})
		wikitest.LandTexts(t, wk, "bob", "Delete", map[string]*string{folder + "/gone.md": nil})
		wikitest.LandTexts(t, wk, "bob", "Edit", map[string]*string{folder + "/p.md": &two})
	}
	cookies := map[string]string{}
	for _, user := range []string{"alice", "bob", "dana"} {
		cookies[user] = gateSession(t, wk, user).String()
	}
	for _, user := range []string{"bob", "dana"} {
		cookies[user+", sharing"] = cookies[user] + "; zone-sharing=1"
	}
	h := web(wk).NewHandler()
	return wk, func(user, method, target string, form url.Values) *httptest.ResponseRecorder {
		t.Helper()
		header := http.Header{}
		if c := cookies[user]; c != "" {
			header.Set("Cookie", c)
		}
		return gatesDo(t, h, method, "localhost:5000", target, header, form)
	}
}

// brokenPastJSON: user's POST of the JSON body to target.
func brokenPastJSON(t *testing.T, wk *wiki.Wiki, user, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	return sessionDo(web(wk).NewHandler(), gateSession(t, wk, user), "POST", target, "application/json", strings.NewReader(body))
}

// brokenPastBreak: git's objects of dev gone.
func brokenPastBreak(t *testing.T, wk *wiki.Wiki) {
	t.Helper()
	objects := filepath.Join(wk.Store.Cfg.Data, "dev", ".git", "objects")
	if err := os.Rename(objects, objects+"-away"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(objects, 0o755); err != nil {
		t.Fatal(err)
	}
}

// brokenPastAgo: an age in a list, which a slow test sees change.
var brokenPastAgo = regexp.MustCompile(`\d+ (seconds?|minutes?) ago|just now`)

// With dev broken who doesn't see it is given the same pages, byte for
// byte; bob, who does, reads why his can't be shown, in words that name no
// place, not a bare 500 and never an empty list.
func TestThePastsPagesPastABrokenSpaceOnSQLiteToo(t *testing.T) {
	t.Parallel()
	wk, do := brokenPastWeb(t)
	paths := []string{"/changes", "/changes?under=zeta", "/changes?under=dev", "/changes?under=nosuch", "/changes?user=bob", "/page/_deleted", "/uncommitted", "/api/uncommitted"}
	ask := func(user, path string) string {
		w := do(user, "GET", path, nil)
		return http.StatusText(w.Code) + w.Header().Get("Location") + brokenPastAgo.ReplaceAllString(w.Body.String(), "ago")
	}
	before := map[string]string{}
	for _, user := range []string{"alice", "dana", ""} {
		for _, path := range paths {
			before[user+path] = ask(user, path)
		}
	}
	if !strings.Contains(before["alice/page/_deleted"], "/zeta/gone") || !strings.Contains(before["alice/changes"], "/zeta/p") {
		t.Fatalf("alice's before: %s, %s", before["alice/page/_deleted"], before["alice/changes"])
	}
	wikitest.Unlisted(t, wk, "dev", "dev/index")
	for _, user := range []string{"alice", "dana", ""} {
		for _, path := range paths {
			if got := ask(user, path); got != before[user+path] {
				t.Errorf("%q, %s: %s\nwant as before: %s", user, path, got, before[user+path])
			}
		}
	}
	brokenPastRefused(t, do("bob", "GET", "/page/_deleted", nil))
}

// brokenPastRefused: the answer is a 500 with the catalog's sentence alone.
func brokenPastRefused(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	if want := wiki.MsgPartUnread.With().String(); w.Code != 500 || strings.TrimSpace(w.Body.String()) != want {
		t.Errorf("%d %.300s; want 500 %q", w.Code, w.Body, want)
	}
}

// With dev's history gone bob reads the same sentence on each page of the
// past, and still gets his other space's changes.
func TestThePastOfABrokenSpaceIsRefusedInWords(t *testing.T) {
	t.Parallel()
	wikitest.OnDiskOnly(t, "git's objects gone")
	wk, do := brokenPastWeb(t)
	brokenPastBreak(t, wk)
	for _, path := range []string{"/page/_deleted", "/changes", "/changes?under=dev", "/uncommitted"} {
		brokenPastRefused(t, do("bob", "GET", path, nil))
	}
	if w := do("bob", "GET", "/api/uncommitted", nil); w.Code != 500 || strings.Contains(w.Body.String(), "dev") {
		t.Errorf("bob's /api/uncommitted: %d %s", w.Code, w.Body)
	}
	if w := do("bob", "GET", "/changes?under=zeta", nil); w.Code != 200 {
		t.Errorf("bob's changes in zeta: %d %.300s", w.Code, w.Body)
	}
}

// Commit all, and Commit of one file, with dev broken, commit what alice
// sees left uncommitted; bob is refused Commit all, nothing committed, and
// Commit of a file of dev, not of his other space's; refused too is
// alice's Commit all while her private spaces' files can't be listed, in
// words that name no space.
func TestCommitAllPastABrokenSpace(t *testing.T) {
	t.Parallel()
	wikitest.OnDiskOnly(t, "a file edited on disk, and git's objects gone")
	wk, do := brokenPastWeb(t)
	brokenPastBreak(t, wk)
	for _, rel := range []string{"zeta/p.md", "zeta/f/x.md", "zeta/index.md"} {
		if err := os.WriteFile(filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(rel)), []byte("# P\n\nby hand\n"), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	if w := do("bob", "POST", "/api/commit-all", url.Values{}); w.Code != 500 || !strings.Contains(w.Body.String(), `"committed":0`) && !strings.Contains(w.Body.String(), `"committed": 0`) {
		t.Errorf("bob's commit all: %d %s", w.Code, w.Body)
	}
	one := func(user, rel string) *httptest.ResponseRecorder {
		t.Helper()
		return brokenPastJSON(t, wk, user, "/api/commit-file", `{"filepath": "`+rel+`"}`)
	}
	if w := one("bob", "dev/p.md"); w.Code != 500 || strings.Contains(w.Body.String(), "dev") {
		t.Errorf("bob's commit of a file of dev: %d %s", w.Code, w.Body)
	}
	for user, rel := range map[string]string{"bob": "zeta/f/x.md", "alice": "zeta/index.md"} {
		if w := one(user, rel); w.Code != 200 {
			t.Errorf("%s's commit of %s: %d %s", user, rel, w.Code, w.Body)
		}
	}
	unlisted := wk.Access.StatePath(people.SpaceFilesDir, "~alice")
	if err := os.Symlink("nowhere", unlisted); err != nil {
		t.Fatal(err)
	}
	wk.Spaces.ReloadSettings()
	const untold = `{"committed":0,"error":"Which files aren't committed couldn't be read (see Zonewiki's log)","files":[]}`
	if w := do("alice", "POST", "/api/commit-all", url.Values{}); w.Code != 500 || strings.TrimSpace(w.Body.String()) != untold {
		t.Errorf("alice's commit all, her spaces untold: %d %s; want 500 %s", w.Code, w.Body, untold)
	}
	if err := os.Remove(unlisted); err != nil {
		t.Fatal(err)
	}
	wk.Spaces.ReloadSettings()
	if w := do("alice", "POST", "/api/commit-all", url.Values{}); w.Code != 200 || !strings.Contains(w.Body.String(), "zeta/p.md") {
		t.Errorf("alice's commit all: %d %s", w.Code, w.Body)
	}
}

// brokenPastVersion: the newest change of the space folder, as an address
// names it.
func brokenPastVersion(t *testing.T, wk *wiki.Wiki, folder string) string {
	t.Helper()
	return storage.VersionAt{Store: storage.StoreKey(folder), ID: storage.Version(wikitest.HeadSHA(t, wk, folder))}.String()
}

// Back from an undo with dev's history broken: bob, whose Changes can't be
// shown, reads that his undo was made, without what it did; that it wasn't, where it was refused;
// and neither of alice's undo, nor of his own in sharing mode, nor of a
// change that is no undo or could be undone. Alice's Changes are as ever.
func TestAnUndoPastABrokenSpaceIsSaid(t *testing.T) {
	t.Parallel()
	wikitest.OnDiskOnly(t, "git's objects gone")
	wk, do := brokenPastWeb(t)
	brokenPastBreak(t, wk)
	unread := wiki.MsgPartUnread.With().String()
	undo := func(who string, shas ...string) (back string) {
		t.Helper()
		w := do(who, "POST", "/changes/undo", url.Values{"sha": shas})
		if back = w.Header().Get("Location"); w.Code != http.StatusSeeOther {
			t.Fatalf("%s's undo of %q: %d %s", who, shas, w.Code, w.Body)
		}
		return back
	}
	reads := func(who, back, want string) {
		t.Helper()
		if w := do(who, "GET", back, nil); w.Code != 500 || strings.TrimSpace(w.Body.String()) != want {
			t.Errorf("%s at %s: %d %.400s\nwant %s", who, back, w.Code, w.Body, want)
		}
	}
	zeta := brokenPastVersion(t, wk, "zeta")
	reads("bob", "/changes?undone="+zeta, unread)
	reads("bob", "/changes?undo_refused="+zeta, unread)
	made := undo("bob", zeta)
	reads("bob", made, "Your undo was made. "+unread)
	reads("bob, sharing", made, unread)
	refused := undo("bob", zeta)
	if !strings.Contains(refused, "undo_refused=") {
		t.Fatalf("a second undo went to %s", refused)
	}
	reads("bob, sharing", refused, unread)
	if w := do("bob", "GET", refused, nil); w.Code != 500 || !strings.HasPrefix(w.Body.String(), "Not undone. zeta/p ") || !strings.HasSuffix(strings.TrimSpace(w.Body.String()), " "+unread) || strings.Contains(w.Body.String(), "dev") {
		t.Errorf("bob's refused undo: %d %s", w.Code, w.Body)
	}
	reads("bob", undo("bob", brokenPastVersion(t, wk, "zeta")), "Your undo was made. "+unread)
	hers := undo("alice", brokenPastVersion(t, wk, "zeta"))
	reads("bob", hers, unread)
	if w := do("alice", "GET", hers, nil); w.Code != 200 || !strings.Contains(w.Body.String(), "/zeta/p") {
		t.Errorf("alice's Changes after hers: %d %.400s", w.Code, w.Body)
	}
}

// A rename, a folder's move and a list's rename that a broken space of
// bob's refuses say that nothing was changed, in words that name no place.
func TestAMoveABrokenSpaceRefusesSaysSo(t *testing.T) {
	t.Parallel()
	wikitest.OnDiskOnly(t, "git's objects gone")
	wk, do := brokenPastWeb(t)
	if w := do("bob", "POST", "/tasks/new-list", url.Values{"name": {"hall"}}); w.Code != http.StatusFound || w.Header().Get("Location") != "/tasks?list=hall" {
		t.Fatalf("bob's new list: %d %s %s", w.Code, w.Header().Get("Location"), w.Body)
	}
	if err := os.WriteFile(filepath.Join(wk.Store.Cfg.Data, "dev", "index.md"), []byte("# D\n\nby hand [[/main/p]] [[/main/f/x]]\n\n[[tasks: list=main/hall]]\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	brokenPastBreak(t, wk)
	for target, form := range map[string]url.Values{"/rename/main/p": {"new_name": {"main/q"}}, "/move-folder/main/f": {"space": {"main"}, "path": {"g"}},
		"/tasks/rename-list": {"list": {"hall"}, "new_name": {"plank"}}} {
		if w := do("bob", "POST", target, form); w.Code != 500 || strings.TrimSpace(w.Body.String()) != wiki.MsgNothingChanged.With().String() {
			t.Errorf("%s: %d %s %.300s", target, w.Code, w.Header().Get("Location"), w.Body)
		}
	}
	for _, rel := range []string{"main/p.md", "main/f/x.md"} {
		if _, err := os.Stat(filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(rel))); err != nil {
			t.Error(err)
		}
	}
}

// With the folder of dev's tasks alone shut bob, who sees dev, is given his
// Changes, and alice, who doesn't see dev, hers as ever. With dev's own
// folder shut he is refused them: content's
// TestThePastPastABrokenSpaceOnSQLiteToo, in the words of
// TestThePastOfABrokenSpaceIsRefusedInWords.
func TestChangesWithASpacesFolderShut(t *testing.T) {
	t.Parallel()
	wikitest.OnDiskOnly(t, "a folder no one can read")
	wk, do := brokenPastWeb(t)
	dir := filepath.Join(wk.Store.Cfg.Data, "dev", "_tasks")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	ask := func(user string) (int, string) {
		w := do(user, "GET", "/changes", nil)
		return w.Code, brokenPastAgo.ReplaceAllString(w.Body.String(), "ago")
	}
	_, before := ask("alice")
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	if code, now := ask("alice"); code != 200 || now != before {
		t.Errorf("alice's: %d %s\nwant as before: %s", code, now, before)
	}
	if code, now := ask("bob"); code != 200 || !strings.Contains(now, "/dev/p") {
		t.Errorf("bob's: %d %.600s; want his Changes", code, now)
	}
}

// Files put by hand into hidden folders, of the main space and of a shared
// one, are named to nobody as uncommitted, by path or by title; one beside
// them is.
func TestUncommittedNamesNothingInAHiddenFolder(t *testing.T) {
	t.Parallel()
	wikitest.OnDiskOnly(t, "files put by hand on the disk")
	wk, do := brokenPastWeb(t)
	for rel, text := range map[string]string{"main/seen.md": "# Seen\n", "main/.x/secret.md": "# Hush\n", "main/.x/secret.txt": "hush\n", "zeta/.y/hidden.md": "# Hush\n"} {
		path := filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	for _, user := range []string{"alice", "bob", "dana"} {
		w := do(user, "GET", "/api/uncommitted", nil)
		if body := w.Body.String(); w.Code != 200 || !strings.Contains(body, "main/seen.md") {
			t.Errorf("%s: %d %s; want main/seen.md", user, w.Code, body)
		}
		for _, hidden := range []string{".x", "secret", ".y", "hidden", "hush"} {
			if strings.Contains(strings.ToLower(w.Body.String()), hidden) {
				t.Errorf("%s is told %q: %s", user, hidden, w.Body)
			}
		}
	}
}

// Back from a refused undo Changes says why only of a change the reader
// may be told of: nothing of one that isn't there, is no version, or lies
// in a space they don't see, nor to a viewer, who undoes nothing, nor in
// sharing mode, as the reason may name a page.
func TestARefusedUndoOfWhatIsNotTheReadersSaysNothing(t *testing.T) {
	t.Parallel()
	wikitest.OnDiskOnly(t, "each space's newest change by its own git HEAD")
	wk, do := brokenPastWeb(t)
	says := func(user, version string) bool {
		t.Helper()
		w := do(user, "GET", "/changes?undo_refused="+version, nil)
		if w.Code != 200 {
			t.Fatalf("%s, %s: %d %.300s", user, version, w.Code, w.Body)
		}
		return strings.Contains(w.Body.String(), "Not undone.")
	}
	zeta, dev := brokenPastVersion(t, wk, "zeta"), brokenPastVersion(t, wk, "dev")
	for _, version := range []string{zeta, dev} {
		if w := do("bob", "POST", "/changes/undo", url.Values{"sha": {version}}); w.Code != http.StatusSeeOther {
			t.Fatalf("bob's undo of %s: %d %s", version, w.Code, w.Body)
		}
		if !says("bob", version) {
			t.Errorf("bob isn't told why %s, undone already, was not undone", version)
		}
		if says("bob, sharing", version) {
			t.Errorf("sharing his screen, bob is told why %s was not undone", version)
		}
	}
	for _, version := range []string{dev, "nosuch", strings.Repeat("0", 40) + "@zeta"} {
		if says("alice", version) {
			t.Errorf("alice is told why %s was not undone", version)
		}
	}
	wk.Store.Settings().Users["bob"].Role = people.RoleViewer
	if says("bob", zeta) {
		t.Error("a viewer is told why a change was not undone")
	}
}

// pastVersionLink: a link to a version of a page on its history.
var pastVersionLink = regexp.MustCompile(`/(?:revision|diff)/[^"?#]+`)

// Alice's private space shed without its file any more: its past is
// nobody's, hers neither, in Changes, Deleted Pages, a page's history, a
// version, a diff and a clone, on SQLite too, whose one store keeps it at
// its name; with its file back she reads it again.
func TestThePastOfAPrivateSpaceWithoutItsFileIsNobodysOnSQLiteToo(t *testing.T) {
	t.Parallel()
	wk, do := brokenPastWeb(t)
	taken := func() {
		t.Helper()
		do("alice", "GET", "/changes", nil)
		storetest.GitOn(t, wk.Store) // the stores there are now
	}
	gitDoorSpaceFile(t, wk, "~alice/shed", "title = Shed\n")
	storetest.GitOn(t, wk.Store, "~/alice/shed")
	taken()
	one, two := "# Quillwort\n", "# Quillwort\n\nburrow\n"
	wikitest.LandTexts(t, wk, "alice", "Create quillwort", map[string]*string{"~/alice/shed/gone.md": &one, "~/alice/shed/p.md": &one})
	wikitest.LandTexts(t, wk, "alice", "Delete quillwort", map[string]*string{"~/alice/shed/gone.md": nil})
	wikitest.LandTexts(t, wk, "alice", "Edit quillwort", map[string]*string{"~/alice/shed/p.md": &two})
	lists := []string{"/changes", "/changes?under=~/alice/shed", "/changes?user=alice", "/page/_deleted"}
	pages := []string{"/page/~/alice/shed/p", "/history/~/alice/shed/p"}
	for _, from := range []string{"/history/~/alice/shed/p", "/page/_deleted"} {
		links := pastVersionLink.FindAllString(do("alice", "GET", from, nil).Body.String(), -1)
		if links = slices.DeleteFunc(links, func(l string) bool { return !strings.Contains(l, "/shed/") }); len(links) == 0 {
			t.Fatalf("%s links no version", from)
		}
		pages = append(pages, links...)
	}
	reads := func(user, path string) bool {
		w := do(user, "GET", path, nil)
		body := strings.ToLower(w.Body.String())
		return w.Code == http.StatusOK && (strings.Contains(body, "quillwort") || strings.Contains(body, "/shed/") && !strings.Contains(path, "/shed")) // a path asked for is said back
	}
	check := func(when string, hers bool) {
		t.Helper()
		for _, user := range []string{"alice", "bob", "dana", "", "bob, sharing"} {
			for _, path := range append(lists, pages...) {
				if got, want := reads(user, path), hers && user == "alice"; got != want {
					t.Errorf("%s: %q reads %s: %v, want %v", when, user, path, got, want)
				}
			}
		}
	}
	check("before", true)
	file := wk.Store.StatePath(people.SpaceFilesDir, "~alice", "shed")
	take := func(from, to string) {
		t.Helper()
		if err := os.Rename(from, to); err != nil {
			t.Fatal(err)
		}
		taken()
		if wk.Store.Settings().Users["dana"].Role != people.RoleAdmin {
			t.Fatal("dana is no admin any more")
		}
	}
	away := filepath.Join(t.TempDir(), "shed")
	take(file, away)
	check("its file gone", false)
	take(away, file)
	check("its file back", true)
}
