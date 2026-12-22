package pages

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// storeRekeyedPages: a wiki on SpaceStores with git, alice and bob, each
// with a personal space, and the pages given, each in the store of one of
// keys as the test starts (storeRekeyedMove takes one's folder away, so
// testPages' look at the end wouldn't find them).
func storeRekeyedPages(t *testing.T, keys []storage.StoreKey, pages map[string]string) *Pages {
	t.Helper()
	if store.OpenerInUse() != nil {
		t.Skip("the rename moves a store's folder with its .git")
	}
	pg := testPages(t, nil)
	for rel, text := range pages {
		if k, _, ok := place.StoreOf(place.SpaceStores, rel); !ok || !slices.Contains(keys, storage.StoreKey(k)) {
			t.Fatalf("the test's page %q is in none of the stores %q", rel, keys)
		}
		putFile(t, pg, rel+".md", []byte(text))
	}
	for _, k := range keys {
		if err := os.MkdirAll(filepath.Join(pg.Cfg.Data, filepath.FromSlash(string(k))), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	pg.SplitStores(place.SpaceStores, keys)
	pg.Cfg.Caps.History = true
	if err := pg.GitSetup(); err != nil {
		t.Fatal(err)
	}
	return pg
}

// storeRekeyedMove: the store old's folder renamed to new's with its .git
// and the wiki kept in keys from now on, the lowest steps of a Share… or
// Make private the pages see (B1b's rename, the swap's table); the
// spaces' files are the caller's (writeSpace).
func storeRekeyedMove(t *testing.T, pg *Pages, old, new string, keys ...storage.StoreKey) {
	t.Helper()
	to := filepath.Join(pg.Cfg.Data, filepath.FromSlash(new))
	if err := os.MkdirAll(filepath.Dir(to), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(pg.Cfg.Data, filepath.FromSlash(old)), to); err != nil {
		t.Fatal(err)
	}
	pg.SplitStores(place.SpaceStores, keys)
	pg.TakeSpacesNow()
}

// devMadePrivate, devShared: alice's space dev's store renamed by Make
// private and by Share….
var (
	devMadePrivate = StoreRename{Old: "dev", New: "~/alice/dev", From: taskmodel.SpaceOwner("dev"), To: taskmodel.PrivateSpaceOwner("alice", "dev")}
	devShared      = StoreRename{Old: "~/alice/dev", New: "dev", From: taskmodel.PrivateSpaceOwner("alice", "dev"), To: taskmodel.SpaceOwner("dev")}
)

// storeRekeyedLanded: step 4's writes of the store renamed by r
// (ownAddressWrites, under ph), landed by alice as the operation's
// commit would, and their paths.
func storeRekeyedLanded(t *testing.T, pg *Pages, ph shared.PagesHeld, r StoreRename) []string {
	t.Helper()
	files, _, err := pg.ownAddressWrites(ph, access.AsUser("alice"), r)
	if err != nil {
		t.Fatal(err)
	}
	var writes []storage.Write
	var paths []string
	for _, f := range files {
		rel, _ := pg.WikiRel(f.Path)
		writes = append(writes, storage.Write{Rel: filepath.ToSlash(rel), Text: f.Text})
		paths = append(paths, filepath.ToSlash(rel))
	}
	if len(writes) > 0 {
		if _, err := pg.Store.Land(store.Landing{User: "alice", Message: "Make this space private", Writes: writes}); err != nil {
			t.Fatal(err)
		}
	}
	return paths
}

// After Make private (dev → ~/alice/dev) the space's own absolute
// addresses of itself point at its new key (step 4), its bare links
// stay, so do its links to the space's folder itself; alice's own
// personal space's links follow (step 5), in a commit
// of Zonewiki's whose words name nothing; the main space's and bob's
// keep the old address, nothing committed there. A second run of
// either changes nothing.
//
// So do an upload's absolute address and a folder's address in another
// case or with a fragment; dev2's addresses stay. (A list's address is
// the tasks' kind's to re-point, and the test pages know no kinds:
// spaces' TestSpaceMove tests it.)
func TestStoreRekeyedMakePrivatePointsOwnAndAlices(t *testing.T) {
	const devLists = "![i](/uploads/dev/i.png#z) [h](/page/DEV#top) [[/dev2/x]] [k](/uploads/dev2/i.png)\n"
	const (
		devD  = "# D\n\n[[/dev/b]] [x](/page/dev/b#s) [[b]] [y](b.md) `[[/dev/b]]` [[/dev]] [f](/folder/dev)\n" + devLists
		mainC = "# C\n\n[[/dev/b]] [z](/page/dev/b) [[/dev|Dev]] [f](/folder/dev/sub)\n" + devLists
		bobM  = "# M\n\n[[/dev/b|B]]\n"
	)
	keys := []storage.StoreKey{"main", "dev", "~/alice/home", "~/bob/home"}
	pg := storeRekeyedPages(t, keys, map[string]string{"dev/b": "# B\n", "dev/d": devD, "main/c": mainC,
		"~/alice/home/n": "# N\n\n[[/dev/b|B]] [y](/page/dev/b) [[/dev|Dev]] [f](/folder/dev/sub#s) [g](/page/dev/)\n" + devLists, "~/bob/home/m": bobM})
	withGroups(t, pg, nil, "alice:dev", "bob:dev")
	storeRekeyedMove(t, pg, "dev", "~/alice/dev", "main", "~/alice/dev", "~/alice/home", "~/bob/home")
	writeSpace(t, pg, "dev", "ended = private\nmembers = alice:owns\n")
	writeSpace(t, pg, "~alice/dev", "title = Dev\n")
	ph := sharedtest.HoldPages(t, pg)
	if got := storeRekeyedLanded(t, pg, ph, devMadePrivate); len(got) != 1 || got[0] != "~/alice/dev/d.md" {
		t.Fatalf("step 4 wrote %v, want ~/alice/dev/d.md alone", got)
	}
	if got, want := storePage(pg, "~/alice/dev/d.md"), "# D\n\n[[/~/alice/dev/b]] [x](/page/~/alice/dev/b#s) [[b]] [y](b.md) `[[/dev/b]]` [[/~/alice/dev]] [f](/folder/~/alice/dev)\n"+
		"![i](/uploads/~alice/dev/i.png#z) [h](/page/~/alice/dev#top) [[/dev2/x]] [k](/uploads/dev2/i.png)\n"; got != want {
		t.Errorf("the space's own page holds %q, want %q", got, want)
	}
	alice := access.AsUser("alice")
	if _, left, err := pg.RepointRekeyed(ph, alice, devMadePrivate); err != nil || left {
		t.Fatal(left, err)
	}
	if got, want := storePage(pg, "~/alice/home/n.md"), "# N\n\n[[/~/alice/dev/b|B]] [y](/page/~/alice/dev/b) [[/~/alice/dev|Dev]] [f](/folder/~/alice/dev/sub#s) [g](/page/~/alice/dev/)\n"+
		"![i](/uploads/~alice/dev/i.png#z) [h](/page/~/alice/dev#top) [[/dev2/x]] [k](/uploads/dev2/i.png)\n"; got != want {
		t.Errorf("alice's personal space holds %q, want %q", got, want)
	}
	for rel, want := range map[string]string{"main/c.md": mainC, "~/bob/home/m.md": bobM} {
		if got := storePage(pg, rel); got != want {
			t.Errorf("%s holds %q, want it kept: %q", rel, got, want)
		}
	}
	if log := movedLinksSaidLog(t, pg, "~/alice/home"); !strings.Contains(log, commitwords.MovedLinksPointed.Say()) || strings.Contains(log, "dev") {
		t.Errorf("alice's personal space's commits:\n%s\nwant %q, naming no rel of another store", log, commitwords.MovedLinksPointed.Say())
	}
	for _, key := range []storage.StoreKey{"main", "~/bob/home"} {
		if log := movedLinksSaidLog(t, pg, key); strings.Contains(log, commitwords.MovedLinksPointed.Say()) {
			t.Errorf("%s committed a re-pointing:\n%s", key, log)
		}
	}
	if w, left, err := pg.RepointRekeyed(ph, alice, devMadePrivate); err != nil || left || len(w) != 0 {
		t.Errorf("a second step 5 wrote %v (left %v, %v), want nothing", w, left, err)
	}
	if got := storeRekeyedLanded(t, pg, ph, devMadePrivate); len(got) != 0 {
		t.Errorf("a second step 4 wrote %v, want nothing", got)
	}
}

// After Share… (~/alice/dev → dev, members alice and bob) alice's links
// and bob's follow, since both see the made space; a task's link in
// alice's personal space too; the space's own "/"-led address of itself
// points at dev. alice's upload address follows.
func TestStoreRekeyedSharePointsMembers(t *testing.T) {
	keys := []storage.StoreKey{"main", "~/alice/dev", "~/alice/home", "~/bob/home"}
	pg := storeRekeyedPages(t, keys, map[string]string{"~/alice/dev/b": "# B\n", "~/alice/dev/d": "# D\n\n[[/~/alice/dev/b]]\n",
		"~/alice/home/n": "# N\n\n[[/~/alice/dev/b|B]] ![i](/uploads/~alice/dev/i.png)\n",
		"~/bob/home/m":   "# M\n\n[z](/page/~/alice/dev/b)\n"})
	withGroups(t, pg, nil, "alice", "bob")
	writeSpace(t, pg, "~alice/dev", "title = Dev\n")
	storeRekeyedMove(t, pg, "~/alice/dev", "dev", "main", "dev", "~/alice/home", "~/bob/home")
	if err := os.Remove(pg.StatePath(people.SpaceFilesDir, "~alice", "dev")); err != nil {
		t.Fatal(err)
	}
	writeSpace(t, pg, "dev", "members = alice:owns, bob\n")
	ph := sharedtest.HoldPages(t, pg)
	if got := storeRekeyedLanded(t, pg, ph, devShared); len(got) != 1 {
		t.Fatalf("step 4 wrote %v, want dev/d.md", got)
	}
	if got, want := storePage(pg, "dev/d.md"), "# D\n\n[[/dev/b]]\n"; got != want {
		t.Errorf("the space's own page holds %q, want %q", got, want)
	}
	if _, left, err := pg.RepointRekeyed(ph, access.AsUser("alice"), devShared); err != nil || left {
		t.Fatal(left, err)
	}
	for rel, want := range map[string]string{"~/alice/home/n.md": "# N\n\n[[/dev/b|B]] ![i](/uploads/dev/i.png)\n",
		"~/bob/home/m.md": "# M\n\n[z](/page/dev/b)\n"} {
		if got := storePage(pg, rel); got != want {
			t.Errorf("%s holds %q, want %q", rel, got, want)
		}
	}
	if got := pg.RekeyedTaskText(access.AsUser("alice"), taskmodel.UserOwner("alice"), "see [[/~/alice/dev/b]]", devShared); got != "see [[/dev/b]]" {
		t.Errorf("a task's link of alice's: %q", got)
	}
}

// An upload's address follows its renamed space in every form it is
// served under, each kept: /uploads/ and the older /spaces/…/_assets/,
// with the wiki's own address before it, a name with spaces, a query, in
// raw HTML; another space's, another site's and code stay. One written
// with spaces in the file's name follows too, encoded as the wiki writes one.
func TestStoreRekeyedUploadAddressesInEveryForm(t *testing.T) {
	pg := storeRekeyedPages(t, []storage.StoreKey{"main"}, map[string]string{"main/x": "# X\n"})
	withGroups(t, pg, nil, "alice")
	pg.Settings().BaseURL = "https://wiki.example"
	const theirs = "![k](/spaces/~alice/dev2/_assets/i.png) ![m](/_assets/i.png) ![h](/spaces/~alice/_assets/i.png) " +
		"![o](https://other.example/spaces/~alice/dev/_assets/i.png) `/spaces/~alice/dev/_assets/i.png`\n"
	private := "![i](/spaces/~alice/dev/_assets/i.png#z) [d](</spaces/~alice/dev/_assets/My%20Deck.pdf>) [u](/uploads/~alice/dev/i.png?a=1)\n" +
		"![w](https://wiki.example/spaces/~alice/dev/_assets/i.png) ![v](https://wiki.example/uploads/~alice/dev/i.png)\n" +
		"<img src=\"/spaces/~alice/dev/_assets/i.png\" srcset=\"/spaces/~alice/dev/_assets/i.png 1x, /uploads/~alice/dev/i.png 2x\">\n\n" +
		"[r]: /spaces/~alice/dev/_assets/i.png\n"
	shared := strings.NewReplacer("/spaces/~alice/dev/", "/spaces/dev/", "/uploads/~alice/dev/", "/uploads/dev/").Replace(private)
	alice := access.AsUser("alice")
	if got := pg.rekeyedPageText(alice, private+theirs, "main/x", devShared); got != shared+theirs {
		t.Errorf("after Share…:\n%s\nwant\n%s", got, shared+theirs)
	}
	if got := pg.rekeyedPageText(alice, shared+theirs, "main/x", devMadePrivate); got != private+theirs {
		t.Errorf("after Make private:\n%s\nwant\n%s", got, private+theirs)
	}
	spaced := "[d](/spaces/~alice/dev/_assets/My Deck.pdf) ![e](/spaces/~alice/dev/_assets/My%20Old Deck (1).pdf) \\[w](/spaces/~alice/dev/_assets/My Deck.pdf)\n"
	want := "[d](/spaces/dev/_assets/My%20Deck.pdf) ![e](/spaces/dev/_assets/My%20Old%20Deck%20%281%29.pdf) \\[w](/spaces/~alice/dev/_assets/My Deck.pdf)\n"
	if got := pg.rekeyedPageText(alice, spaced, "main/x", devShared); got != want {
		t.Errorf("spaced names after Share…:\n%s\nwant\n%s", got, want)
	}
}

// A page of bob's that can't be read when alice's Share… re-points the
// links (step 5) keeps its link, alice isn't told (she doesn't see bob's
// space), but something is left: the operation's intent stays open, and
// a rerun once the page reads again re-points it, with nothing left.
func TestStoreRekeyedLeftUnseenKeepsTheIntent(t *testing.T) {
	keys := []storage.StoreKey{"main", "~/alice/dev", "~/alice/home", "~/bob/home"}
	pg := storeRekeyedPages(t, keys, map[string]string{"~/alice/dev/b": "# B\n", "~/bob/home/m": "# M\n\n[z](/page/~/alice/dev/b)\n"})
	withGroups(t, pg, nil, "alice", "bob")
	writeSpace(t, pg, "~alice/dev", "title = Dev\n")
	storeRekeyedMove(t, pg, "~/alice/dev", "dev", "main", "dev", "~/alice/home", "~/bob/home")
	if err := os.Remove(pg.StatePath(people.SpaceFilesDir, "~alice", "dev")); err != nil {
		t.Fatal(err)
	}
	writeSpace(t, pg, "dev", "members = alice:owns, bob\n")
	m := filepath.Join(pg.Cfg.Data, "~", "bob", "home", "m.md")
	if err := os.Chmod(m, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(m, 0o644) })
	if _, err := os.ReadFile(m); err == nil {
		t.Skip("the process reads what it may not (root)")
	}
	ph, alice := sharedtest.HoldPages(t, pg), access.AsUser("alice")
	if _, left, err := pg.RepointRekeyed(ph, alice, devShared); err != nil || !left {
		t.Fatalf("bob's page unread: left %v, told %v; want left, alice told nothing", left, err)
	}
	if err := os.Chmod(m, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, left, err := pg.RepointRekeyed(ph, alice, devShared); err != nil || left {
		t.Fatalf("the rerun: left %v, %v; want nothing left", left, err)
	}
	if got, want := storePage(pg, "~/bob/home/m.md"), "# M\n\n[z](/page/dev/b)\n"; got != want {
		t.Errorf("bob's page after the rerun holds %q, want %q", got, want)
	}
}

// An unreadable task file sets left only where step 5 would re-point
// it: bob's (in dev, so his private place is one his links follow into)
// keeps the intent; carol's (not in dev: her tasks are never rewritten)
// is never read, so it can't keep the intent open at every start.
func TestStoreRekeyedUnreadTasksLeftWhereRepointed(t *testing.T) {
	for _, tc := range []struct {
		user string
		left bool
	}{{"bob", true}, {"carol", false}} {
		t.Run(tc.user, func(t *testing.T) {
			keys := []storage.StoreKey{"main", "~/alice/dev", "~/alice/home", "~/bob/home", "~/carol/home"}
			pg := storeRekeyedPages(t, keys, map[string]string{"~/alice/dev/b": "# B\n", "~/bob/home/m": "# M\n", "~/carol/home/m": "# M\n"})
			withGroups(t, pg, nil, "alice", "bob", "carol")
			writeSpace(t, pg, "~alice/dev", "title = Dev\n")
			storeRekeyedMove(t, pg, "~/alice/dev", "dev", "main", "dev", "~/alice/home", "~/bob/home", "~/carol/home")
			if err := os.Remove(pg.StatePath(people.SpaceFilesDir, "~alice", "dev")); err != nil {
				t.Fatal(err)
			}
			writeSpace(t, pg, "dev", "members = alice:owns, bob\n")
			file := filepath.Join(pg.TaskFiles.Dir(taskmodel.UserOwner(tc.user)), "tasks.json")
			if err := os.MkdirAll(filepath.Dir(file), 0o777); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte("[]\n"), 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(file, 0o644) })
			if _, err := os.ReadFile(file); err == nil {
				t.Skip("the process reads what it may not (root)")
			}
			ph := sharedtest.HoldPages(t, pg)
			if _, left, err := pg.RepointRekeyed(ph, access.AsUser("alice"), devShared); err != nil || left != tc.left {
				t.Fatalf("%s's task file unread (%s): left %v, told %v; want left %v, alice told nothing", tc.user, file, left, err, tc.left)
			}
		})
	}
}

// A home that can't be read when step 4 asks for its text is an error,
// so step 4 isn't done and its stage stays for the next run (never a
// home left with the private space's words for good); once it reads,
// its text is given.
func TestStoreRekeyedUnreadHomeKeepsStepFour(t *testing.T) {
	keys := []storage.StoreKey{"main", "~/alice/dev", "~/alice/home", "~/bob/home"}
	pg := storeRekeyedPages(t, keys, map[string]string{"~/alice/dev/index": "# Dev\n"})
	withGroups(t, pg, nil, "alice", "bob")
	writeSpace(t, pg, "~alice/dev", "title = Dev\n")
	storeRekeyedMove(t, pg, "~/alice/dev", "dev", "main", "dev", "~/alice/home", "~/bob/home")
	home := filepath.Join(pg.Cfg.Data, "dev", "index.md")
	if err := os.Chmod(home, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(home, 0o644) })
	if _, err := os.ReadFile(home); err == nil {
		t.Skip("the process reads what it may not (root)")
	}
	text := func(string, bool) (string, bool) { return "# Dev, shared\n", true }
	if lands, err := pg.spaceOwnHome("dev/index", nil, text); err == nil {
		t.Fatalf("an unread home: %v, no error", lands)
	}
	if err := os.Chmod(home, 0o644); err != nil {
		t.Fatal(err)
	}
	if lands, err := pg.spaceOwnHome("dev/index", nil, text); err != nil || len(lands) != 1 || *lands[0].Text != "# Dev, shared\n" {
		t.Fatalf("the home read again: %+v, %v", lands, err)
	}
}
