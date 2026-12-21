package pages

// The helpers pages' own tests call: a Pages alone (testPages), made as
// content's testContent makes a content, without tasks, and content's
// test helpers its moved tests use, copied with a *Pages.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/embeds"
	"zonewiki/internal/history"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/mdimport"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
)

// TestMain: a change of the settings file is read at once (no wait of
// people.ReloadEvery since the last look), for every test, set once
// before any runs, as content's tests do.
func TestMain(m *testing.M) {
	people.ReloadEvery = 0
	os.Exit(m.Run())
}

// testPages gives the test pages of their own: a store of a fresh folder
// with these pages (slug → text; pages under secret/ are not for sharing)
// and the settings testContent writes, and the main space's first list
// written, as testContent does. There are no tasks: the pages know no
// kind of embed (embeds.Of() with none, on purpose: a page's task lists
// are content's to test, with tasks), and the tasks' catch-up, which the
// task store calls on a write of a task file, fails the test (a scenario
// with task files' text uncommitted needs tasks, and is content's). A
// commit tells no one; a swap of the settings drops the pages' caches
// and a change of them ends the grants of users gone, as the wiki's
// hooks do. When the test ends, what it still had running has ended.
func testPages(t testing.TB, pages map[string]string) *Pages {
	t.Helper()
	for rel := range pages {
		if _, _, ok := place.StoreOf(place.SpaceStores, rel); !ok {
			t.Fatalf("the test's page %q is in no space's store: name the page's space (main/%s, dev/…, ~/alice/home/…)", rel, rel)
		}
	}
	var pg *Pages
	st, err := store.NewIn(t.TempDir(), nil, "noshare = #noshare, main/secret/\n",
		func(store.Commit) {},
		func() { pg.ForgetSettingsCaches() },
		func(old, s *people.Settings) { pg.EndGoneUsersGrants(old, s) })
	if err != nil {
		t.Fatal(err)
	}
	sh := shared.New(st, func(paths []string) error {
		t.Errorf("testPages: the tasks' catch-up called for %v: a test of task files needs tasks", paths)
		return nil
	})
	pg = New(sh, embeds.Of())
	t.Cleanup(func() { settlePages(pg) })
	if err := st.StartFolder(st.Settings()); err != nil { // without git: storetest.GitOn commits the pages
		t.Fatal(err)
	}
	if err := pg.WriteMainSpace(""); err != nil {
		t.Fatal(err)
	}
	storetest.PagesInStores(t, st, pages)
	for rel, text := range pages {
		p := filepath.Join(st.Cfg.Data, filepath.FromSlash(rel)+".md")
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	return pg
}

// settlePages: what the store still has running ended, as Wiki.Settle
// waits for it: a pack a commit started (waited for up to ten seconds),
// and a change of the settings waiting for the requests running.
func settlePages(pg *Pages) {
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		pg.Packing.Lock()
		running := pg.Packing.Running
		pg.Packing.Unlock()
		if !running || time.Now().After(end) {
			break
		}
	}
	pg.Draining.Wait()
}

// changesLogGit: git run in cn's wiki as alice (an author's name and
// address Zonewiki writes for her), its output trimmed.
func changesLogGit(t *testing.T, cn *Pages, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = cn.Cfg.Data
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=alice", "GIT_AUTHOR_EMAIL=alice@zone", "GIT_COMMITTER_NAME=alice", "GIT_COMMITTER_EMAIL=alice@zone")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// clock replaces now for a test.
func clock(t *testing.T, cn *Pages, at time.Time) *time.Time {
	t.Helper()
	cur := at
	set(t, &cn.Clock, func() time.Time { return cur })
	return &cur
}

// configContent: a test content with this settings file, Zonewiki started
// on it, and a space's file for each group it names (WriteGroupSpaces).
func configContent(t *testing.T, text string) (*Pages, string) {
	t.Helper()
	cn := testPages(t, nil)
	return cn, configTake(t, cn, text)
}

// configTake: configContent's settings, text, written into cn and taken;
// the settings file's path.
func configTake(t *testing.T, cn *Pages, text string) string {
	t.Helper()
	path := cn.ConfigPath()
	if text != "" {
		if err := settingsfile.Write(path, text); err != nil {
			t.Fatal(err)
		}
	}
	f, err := people.ReadConfigFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s, err := people.LoadSettings(f)
	if err != nil {
		t.Fatal(err)
	}
	if err := cn.WriteGroupSpaces(s); err != nil {
		t.Fatal(err)
	}
	cn.StartSettings(s)
	if _, err := cn.Store.StartStores(s); err != nil { // each user's own store, which no space's file makes
		t.Fatal(err)
	}
	return path
}

// cutTempsOld: rel's file in the wiki made older than a start an hour ago,
// as a write a kill cut off before that start left it.
func cutTempsOld(t *testing.T, cn *Pages, rel string) {
	t.Helper()
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)), old, old); err != nil {
		t.Fatal(err)
	}
}

// cutTempsOutside: a folder outside the wiki holding rel, a file of a
// temp's name older than any start, for a link in the wiki to reach.
func cutTempsOutside(t *testing.T, rel string) (dir, file string) {
	t.Helper()
	dir = t.TempDir()
	file = filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(file), 0o777); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * time.Hour)
	if err := os.WriteFile(file, []byte("theirs"), 0o666); err != nil || os.Chtimes(file, old, old) != nil {
		t.Fatal("can't make the file outside")
	}
	return dir, file
}

// deletedB6Gone: a page rel (alice's commit, its text text) committed and
// then deleted; the deleting commit.
func deletedB6Gone(t *testing.T, cn *Pages, rel, text string) string {
	t.Helper()
	if store.OpenerInUse() != nil { // the SQLite store: landed through it, an upload by hand (no Write takes one)
		if strings.Contains("/"+rel, "/_assets/") {
			storeByHand(t, cn, rel, &text)
			storeByHand(t, cn, rel, nil)
			return storeHead(t, cn)
		}
		storeLand(t, cn, "alice", "Create "+rel, map[string]string{rel: text})
		return storeLand(t, cn, "alice", "Delete "+rel, map[string]*string{rel: nil})
	}
	path := commitPage(t, cn, rel, "alice", "Create "+rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil { // not there where commitPage landed in the store alone
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := storeCommit(t, cn, "alice", "Save "+rel, path); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := storeCommit(t, cn, "alice", "Delete "+rel, path); err != nil {
		t.Fatal(err)
	}
	return storeHead(t, cn)
}

// deletedB6History: the history of rel's store, as Deleted Pages reads it.
func deletedB6History(cn *Pages, rel string) (storage.History, bool) { return cn.deletedHistory(rel) }

// deletedB6Slugs: the slugs Deleted Pages lists.
func deletedB6Slugs(cn *Pages) []string {
	out := []string{}
	for _, p := range cn.ListDeletedPages() {
		out = append(out, p.Slug)
	}
	return out
}

func digestOf(err error) string {
	var ask *shared.AskError
	if errors.As(err, &ask) {
		return ask.Digest()
	}
	return ""
}

// draftSaveRead: the page slug as cn's editor reads it before a save
// (EditorRead); its slug and path alone where it can't be read.
func draftSaveRead(cn *Pages, slug string) *EditorSave {
	if s, err := cn.EditorRead(slug); err == nil {
		return s
	}
	return &EditorSave{Slug: slug, Path: cn.SafePath(slug)}
}

// draftWriterOf: Writer of the file at path ("" outside the wiki), its
// error said in the answer, which no test's name matches.
func draftWriterOf(cn *Pages, path string) string {
	w, err := cn.PathWriter(path)
	if err != nil {
		return "error: " + err.Error()
	}
	return w
}

// entriesUser: a user's section of a settings file, with more lines.
func entriesUser(name, more string) string {
	return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
}

// errPageWritesFailing: what pageWritesFailing's Stat fails with.
var errPageWritesFailing = errors.New("the page can't be looked at")

// errX5Failing: what x5Failing fails with.
var errX5Failing = errors.New("the store can't look at it (x5)")

// failingGit: from here to the test's end git exits 1, saying nothing on
// its standard output, when one of its arguments is sub, and is itself
// otherwise ("": it always fails). It changes PATH: no t.Parallel().
func failingGit(t *testing.T, sub string) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	bin := t.TempDir()
	script := "#!/bin/sh\nfor a in \"$@\"; do [ -z '" + sub + "' ] || [ \"$a\" = '" + sub + "' ] && { echo 'fatal: failing on purpose' >&2; exit 1; }; done\n" +
		"[ -z '" + sub + "' ] && exit 1\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func fileText(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(b)
}

// fillPageMetaAsking: a context whose first Err (git's walk asks it
// between pages) puts an entry for slug in the meta cache, as a page asked
// for while the fill reads every page.
type fillPageMetaAsking struct {
	context.Context
	cn    *Pages
	slug  string
	asked bool
}

// Err: nil; the first time, the entry put first.
func (c *fillPageMetaAsking) Err() error {
	if !c.asked {
		c.asked = true
		c.cn.MetaMu.Lock()
		c.cn.MetaCache[c.slug] = pagefiles.PageMetaEntry{Title: "Asked"}
		c.cn.MetaMu.Unlock()
	}
	return nil
}

// folderYes: the same of moving folder to newFolder.
func folderYes(cn *Pages, user access.Asker, folder, newFolder string) string {
	_, err := cn.CheckFolderMove(user, folder, newFolder, "")
	return digestOf(err)
}

// foldersOnStores: run on a content kept in git's store and, under the
// tag sqlitestore, in the SQLite store (store.OpenerInUse() with
// writersSQLiteOpen, put back after),
// alice its user. Not parallel: store.OpenerInUse() is the process's.
func foldersOnStores(t *testing.T, run func(t *testing.T, cn *Pages)) {
	for _, name := range []string{"git", "sqlite"} {
		t.Run(name, func(t *testing.T) {
			if name == "sqlite" {
				if writersSQLiteOpen == nil {
					t.Skip("the SQLite store is in the build with the tag sqlitestore alone")
				}
				before := store.OpenerInUse()
				store.UseStore(&store.Opener{Caps: storage.Caps{History: true}, Open: writersSQLiteOpen(t)})
				t.Cleanup(func() { store.UseStore(before) })
			}
			cn := testPages(t, map[string]string{"main/index": "# Home\n"})
			withUsers(t, cn, "alice")
			cn.PageStore() // opened before the first look
			run(t, cn)
		})
	}
}

// foldersRefused: err is a refusal of the kind k.
func foldersRefused(err error, k refusal.Refusal) bool {
	r, ok := refusal.RefusalOf(err)
	return ok && r.Kind == k
}

// freshUsage: the next UsedBytes walks the wiki (the figure is the
// process's, not a test's).
func freshUsage(t *testing.T, cn *Pages) {
	cn.ForgetUsage()
	t.Cleanup(cn.ForgetUsage)
}

// gitRefuses: on git's store, the wiki's git refuses a landing's commit
// when refuse says so, as a commit hook did before Zonewiki's git ran no
// hook: stopped at the commit step (cn.Store.Steps), its files placed and left
// uncommitted. Nothing on another store.
func gitRefuses(t *testing.T, cn *Pages, refuse func(store.Landing) bool) {
	t.Helper()
	if store.OpenerInUse() != nil {
		return
	}
	cn.Store.Steps = func(step store.Step, l store.Landing) error {
		if step == store.StepCommit && refuse(l) {
			return errors.New("refused by the commit step")
		}
		return nil
	}
	t.Cleanup(func() { cn.Store.Steps = nil })
}

// gitMoveWiki: moveWiki with git, a page y beside x, and a link to x on a
// page of each of places (as placeLinks puts them, "[[x]]" in the main space,
// "[[/main/x]]" from every other, as a link resolves from its own space),
// all committed, each place's store a repository; returns the pages'
// files by place.
func gitMoveWiki(t *testing.T, places ...string) (*Pages, map[string]string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn := movesWiki(t)
	cn.Cfg.Caps.History = true
	files := map[string]string{}
	texts := map[string]string{"main/y.md": "# P\n"}
	var keys []storage.StoreKey
	for _, f := range places {
		rel, text := layouttest.Main+"/links.md", "See [[x]].\n"
		if f != "" {
			rel, text = layouttest.Addressed(f)+"/links.md", "See [[/main/x]].\n"
		}
		files[f], texts[rel] = filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)), text
		if key, _, ok := place.StoreOf(place.SpaceStores, rel); ok {
			keys = append(keys, storage.StoreKey(key))
		}
	}
	if store.OpenerInUse() != nil {
		storeLand(t, cn, "alice", "The links", texts)
		return cn, files
	}
	storetest.GitOn(t, cn.Store, keys...)
	var paths []string
	for rel, text := range texts {
		storeByHand(t, cn, rel, storeText(text))
		paths = append(paths, filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)))
	}
	if _, err := cn.Store.StartStores(cn.Settings()); err != nil {
		t.Fatal(err)
	}
	storeCommitByStore(t, cn, "alice", "The links", paths...)
	return cn, files
}

// storeCommitByStore: storeCommit of the files at paths (absolute, each a
// page's file) as one commit in each store they are in, as a commit is
// one repository's; the test fails on an error.
func storeCommitByStore(t testing.TB, cn *Pages, user, message string, paths ...string) {
	t.Helper()
	byStore := map[string][]string{}
	for _, path := range paths {
		key, _, ok := place.StoreOf(place.SpaceStores, storeRel(cn, path))
		if !ok {
			t.Fatalf("%s is in no store's folder", path)
		}
		byStore[key] = append(byStore[key], path)
	}
	for _, key := range slices.Sorted(maps.Keys(byStore)) {
		if err := storeCommit(t, cn, user, message, byStore[key]...); err != nil {
			t.Fatal(err)
		}
	}
}

// guidedFoldersSkipping: a store whose listing of the pages hands out
// every page and then says it skipped one (storage.Skipped), as a folder
// it couldn't go into does.
type guidedFoldersSkipping struct{ storage.Store }

// Names: the store's names, then a Skipped.
func (s guidedFoldersSkipping) Names(ctx context.Context, in storage.Scope, see func(slug string) bool) error {
	if err := s.Store.Names(ctx, in, see); err != nil {
		return err
	}
	return &storage.Skipped{Entries: []string{"locked: can't be read"}, Folders: []string{"locked"}}
}

// Close: the store's.
func (s guidedFoldersSkipping) Close() error { return s.Store.(interface{ Close() error }).Close() }

func headSHA(t *testing.T, cn *Pages) string {
	t.Helper()
	return storetest.HeadSHA(t, cn.Store, place.MainSpaceName)
}

// importOpContent: a content with git and users: alice in the group dev,
// bob, and vera a viewer; its home page committed.
func importOpContent(t *testing.T) *Pages {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
	}
	cn, _ := configContent(t, user("alice", "groups = dev\n")+user("bob", "")+user("vera", "role = viewer\n"))
	if err := os.WriteFile(filepath.Join(cn.Cfg.Data, "main", "index.md"), []byte("# Home\n\nWelcome.\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	storetest.GitOn(t, cn.Store)
	storeMirror(t, cn, "main/index.md") // the home in the store too, where it isn't git's files
	return cn
}

// lineBreaks: the line breaks a heading or a name may hold, each of which
// a reader of the page's lines (mdtext.SplitLines) ends a line at.
var lineBreaks = []string{"\n", "\r", "\r\n", "\v", "\f", "\x1c", "\x1d", "\x1e", "\u0085", " ", " "}

// listsContentUnreadable: path made listsContentUnreadable for the test (back at its end); skips
// where the process reads it anyway (root keeping DAC_OVERRIDE).
func listsContentUnreadable(t *testing.T, path string) {
	t.Helper()
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o700) })
	if _, err := os.ReadFile(path); err == nil {
		t.Skip("the process reads what it may not (root): drop DAC_OVERRIDE and DAC_READ_SEARCH")
	} else if _, err := os.ReadDir(path); err == nil {
		t.Skip("the process reads what it may not (root): drop DAC_OVERRIDE and DAC_READ_SEARCH")
	}
}

// metaStampEnding: a context that ends after its Err was asked left
// times: a listing that hands out pages and then fails as a whole.
type metaStampEnding struct {
	context.Context
	left int
}

// Err: nil left times, then context.Canceled.
func (c *metaStampEnding) Err() error {
	if c.left--; c.left < 0 {
		return context.Canceled
	}
	return nil
}

// metaStampNoFile: the page slug's file made a folder, which the store
// can't stamp (an error, not "not there") for root too.
func metaStampNoFile(t *testing.T, cn *Pages, slug string) {
	t.Helper()
	storeOnDiskOnly(t, "a page's file made a folder, which the disk can't stamp")
	p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(slug)+".md")
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(p, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := cn.PageStore().Stat(context.Background(), slug); err == nil || os.IsNotExist(err) {
		t.Fatalf("%s's stamp read as %v: the test asks nothing", slug, err)
	}
}

// metaStampSwapReads: the wiki's pages, during running in each Read
// before the text is handed back.
type metaStampSwapReads struct {
	storage.Pages
	during func()
}

// Read: the page's text, after during.
func (r metaStampSwapReads) Read(ctx context.Context, slug string) (string, storage.Stamp, error) {
	r.during()
	return r.Pages.Read(ctx, slug)
}

// metaStampUnread: the wiki's pages, but every Read fails (not "not
// there") after its Stat answered, as for a file without permission, for
// root too.
type metaStampUnread struct{ storage.Pages }

// moveAsked: the move was held for its question, which is returned.
func moveAsked(err error) (string, bool) {
	var ask *shared.AskError
	if errors.As(err, &ask) {
		return ask.Text(), true
	}
	return "", false
}

// moveCrowdContent: alice and u01..u12, u01..u10 in the group crowd (its space
// spaces/crowd); a space big of alice and u01..u09 by name; a page in
// alice's personal space.
func moveCrowdContent(t *testing.T) *Pages {
	t.Helper()
	cn := testPages(t, nil)
	users := []string{"alice"}
	for i := 1; i <= 12; i++ {
		u := fmt.Sprintf("u%02d", i)
		if i <= 10 {
			u += ":crowd"
		}
		users = append(users, u)
	}
	withGroups(t, cn, nil, users...)
	writeSpace(t, cn, "big", "members = alice:owns, u01, u02, u03, u04, u05, u06, u07, u08, u09\n")
	movesPage(t, cn, layouttest.Own("alice", "x.md"))
	return cn
}

func moveDataFile(t *testing.T, cn *Pages, rel string) (string, bool) {
	t.Helper()
	if store.OpenerInUse() != nil {
		return storeRead(cn, rel) // a page through its pages, a file through its files
	}
	b, err := os.ReadFile(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)))
	return string(b), err == nil
}

// moveFollowed: which of the pages files has links that changed, by space.
func moveFollowed(t *testing.T, cn *Pages, files map[string]string) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	for f, p := range files {
		if storeFile(t, cn, p) != moveLinkText {
			out[f] = true
		}
	}
	return out
}

// moveFollowedTo: the places of files whose page now links to target.
func moveFollowedTo(t *testing.T, cn *Pages, files map[string]string, target string) []string {
	t.Helper()
	var out []string
	for f, p := range files {
		if strings.Contains(storeFile(t, cn, p), "[["+target+"]]") {
			out = append(out, f)
		}
	}
	slices.Sort(out)
	return out
}

// moveGitOpsContent: membersWiki (alice in dev and ops, bob in design,
// carol in dev and disabled, dana an admin in no group, vera a viewer in
// ops) with frank, an editor in no group, and the space garden that alice
// owns and bob writes in, with a page; with git, garden's page committed.
func moveGitOpsContent(t *testing.T) *Pages {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn := membersWiki(t)
	cn.Settings().Users["frank"] = &people.User{Name: "frank"}
	writeSpace(t, cn, "garden", "title = The garden\nmembers = alice:owns, bob:writes\n")
	cn.Cfg.Caps.History = true
	if store.OpenerInUse() != nil {
		storeLand(t, cn, "alice", "Save", map[string]string{layouttest.Space("garden", "beds.md"): "# P\n"})
		return cn
	}
	key, _, _ := place.StoreOf(place.SpaceStores, layouttest.Space("garden", "beds.md"))
	storetest.GitOn(t, cn.Store, storage.StoreKey(key)) // garden's repository made before its page, which then is Save's
	movesPage(t, cn, layouttest.Space("garden", "beds.md"))
	if _, err := cn.Store.StartStores(cn.Settings()); err != nil {
		t.Fatal(err)
	}
	if err := cn.GitCommit("alice", "Save", filepath.Join(cn.Cfg.Data, layouttest.Space("garden", "beds.md"))); err != nil {
		t.Fatal(err)
	}
	return cn
}

// moveLandingEditOnCommit: the file path put with text by hand once,
// when cn's next commit is made (inside an operation, after its reads),
// its folder made where it isn't there.
func moveLandingEditOnCommit(t *testing.T, cn *Pages, path, text string) {
	t.Helper()
	was, done := cn.Committed, false
	cn.Committed = func(c store.Commit) {
		was(c)
		if !done {
			done = true
			storeByHandAt(t, cn, path, text)
		}
	}
}

// moveLandingFile: the file rel of cn's wiki as it is ("" where it isn't
// there).
func moveLandingFile(cn *Pages, rel string) string {
	if store.OpenerInUse() != nil {
		return storePage(cn, rel)
	}
	b, err := os.ReadFile(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)))
	if err != nil {
		return ""
	}
	return string(b)
}

// moveLandingPage: MovePage of the page slug to newSlug by alice, then
// done once the move may be made.
func moveLandingPage(ph shared.PagesHeld, cn *Pages, slug, newSlug string, then func()) error {
	return moveLandingPageAs(ph, cn, "alice", slug, newSlug, then)
}

// moveLandingPageAs: moveLandingPage by user.
func moveLandingPageAs(ph shared.PagesHeld, cn *Pages, user, slug, newSlug string, then func()) error {
	from := filepath.Join(cn.Cfg.Data, filepath.FromSlash(slug+".md"))
	to := filepath.Join(cn.Cfg.Data, filepath.FromSlash(newSlug+".md"))
	_, err := cn.MovePage(ph, access.AsUser(user), from, to, slug, newSlug, "Move", func() error { then(); return nil }, nil, "")
	return err
}

// moveLinkContent: moveWiki with a page linking to spaces/dev/x (and to
// spaces/dev/f/a, a page of the folder spaces/dev/f) in dev, ops, far
// (bob's and @far's, which alice isn't in), owned (a space of alice's
// alone), alice's personal space and the main space; returns the pages'
// files by space.
func moveLinkContent(t *testing.T) (*Pages, map[string]string) {
	t.Helper()
	cn := movesWiki(t)
	movesPage(t, cn, layouttest.Space("dev", "f/a.md"))
	files := map[string]string{}
	for _, f := range []string{"dev", "ops", "far", "owned", "~alice", ""} {
		rel := layouttest.Main + "/links.md"
		if f != "" {
			rel = layouttest.Addressed(f) + "/links.md"
		}
		files[f] = filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
		storeByHand(t, cn, storeRel(cn, files[f]), storeText(moveLinkText))
	}
	return cn, files
}

// moveLinkPage writes a page at slug whose text links to [[target]]; its
// path.
func moveLinkPage(t *testing.T, cn *Pages, slug, target string) string {
	t.Helper()
	p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(slug+".md"))
	storeByHand(t, cn, slug+".md", storeText("# Notes\n\nSee [["+target+"]].\n"))
	return p
}

// moveRefusedWith: err is a refusal of this kind (wiki's refusedWith,
// helpers_test.go).
func moveRefusedWith(err error, kind refusal.Refusal) bool {
	rf, ok := refusal.RefusalOf(err)
	return ok && rf.Kind == kind
}

// The files of a vault: a picture with CR LF and NUL in it, which must
// arrive byte for byte, and a PDF.
var moveVaultFiles = fstest.MapFS{
	"My Vault/attachments/pic.png": {Data: []byte("\x89PNG\r\n\x1a\n\x00\x01\r\nend")},
	"My Vault/deck.pdf":            {Data: []byte("%PDF-1.4\n")},
}

// moveVaultPlan: a plan as the converter makes one, into folder, its files'
// names given in place's uploads.
func moveVaultPlan(folder string) *mdimport.Plan {
	return &mdimport.Plan{
		Pages: []mdimport.Page{
			{Slug: folder + "/garden", Text: "# Garden\n\n![pic](/_assets/pic.png)\n"},
			{Slug: folder + "/deep/notes", Text: "# Notes\n\n[deck](/_assets/deck.pdf)\n"},
		},
		Index: mdimport.Page{Slug: folder + "/index", Text: "# My Vault\n\n- [[" + folder + "/garden]]\n- [[" + folder + "/deep/notes]]\n"},
		Files: []mdimport.File{{Src: "My Vault/attachments/pic.png", Name: "pic.png"}, {Src: "My Vault/deck.pdf", Name: "deck.pdf"}},
	}
}

// moveWiki: alice in dev and ops, carol in dev, bob in ops and far, erin
// in none, dana an admin in none, vera a viewer in dev; the spaces dev
// (@dev), ops (@ops: overlapping dev), far (@far: disjoint from dev),
// owned (alice:owns, no one else), written (alice:writes, carol:owns),
// twin (@dev again, titled "Twin team"); spaces/nobody has no file. A page
// x in each, and one in alice's personal space and in the main space.
func moveWiki(t *testing.T) *Pages {
	t.Helper()
	cn := testPages(t, nil)
	withGroups(t, cn, nil, "alice:dev,ops", "carol:dev", "bob:ops,far", "erin", "dana", "vera:dev")
	cn.Settings().Users["dana"].Role = people.RoleAdmin
	cn.Settings().Users["vera"].Role = people.RoleViewer
	writeSpace(t, cn, "owned", "members = alice:owns\n")
	writeSpace(t, cn, "written", "members = alice:writes, carol:owns\n")
	writeSpace(t, cn, "twin", "title = Twin team\nmembers = @dev:owns\n")
	for _, f := range []string{layouttest.Main + "/", layouttest.Own("alice") + "/", layouttest.Space("dev") + "/", layouttest.Space("ops") + "/", layouttest.Space("far") + "/", layouttest.Space("owned") + "/",
		layouttest.Space("written") + "/", layouttest.Space("twin") + "/", layouttest.Space("nobody") + "/"} {
		writeTestPage(t, cn, f+"x.md")
	}
	if _, err := cn.Store.StartStores(cn.Settings()); err != nil { // the stores the pages by hand made, alice's own
		t.Fatal(err)
	}
	return cn
}

// movesLast: the newest version of rel, a file of cn's wiki, as its
// store's history lists it.
func movesLast(t *testing.T, cn *Pages, rel string) history.GitEntry {
	t.Helper()
	log, err := cn.GitLog(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)), 1)
	if err != nil || len(log) == 0 {
		t.Fatalf("%s's history: %v, %d versions", rel, err, len(log))
	}
	return log[0]
}

// movesPage: a page "# P" at rel in cn's wiki, put there by hand
// (storeByHand: on disk, or through the SQLite store's own handle).
func movesPage(t *testing.T, cn *Pages, rel string) {
	t.Helper()
	storeByHand(t, cn, rel, storeText("# P\n"))
}

// movesPutFile: data at rel in cn's wiki, put there by hand.
func movesPutFile(t *testing.T, cn *Pages, rel string, data []byte) {
	t.Helper()
	storeByHand(t, cn, rel, storeText(string(data)))
}

// movesWiki: moveWiki, its pages x put by hand in the wiki's store too
// where that isn't the files on disk (the SQLite store).
func movesWiki(t *testing.T) *Pages {
	t.Helper()
	cn := moveWiki(t)
	if store.OpenerInUse() != nil {
		for _, f := range []string{layouttest.Main + "/", layouttest.Own("alice") + "/", layouttest.Space("dev") + "/", layouttest.Space("ops") + "/", layouttest.Space("far") + "/", layouttest.Space("owned") + "/",
			layouttest.Space("written") + "/", layouttest.Space("twin") + "/", layouttest.Space("nobody") + "/"} {
			movesPage(t, cn, f+"x.md")
		}
	}
	return cn
}

// must: v, where err is nil; a panic, failing the test, otherwise.
func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// narrowedMain: spacesWiki with the main space narrowed to the group dev
// (alice) and its owners the admins (dana): bob, frank and vera are
// outside it, and every page outside spaces/ is no page to them.
func narrowedMain(t *testing.T) *Pages {
	t.Helper()
	cn := spacesWiki(t)
	writeSpace(t, cn, place.MainSpaceFile, "members = @dev, admins:owns\n")
	return cn
}

// ownChangeCommit changes a page and commits it as a terminal would, its
// author "name <email>", with msg (on the SQLite store a version landed
// by hand as name with that address).
func ownChangeCommit(t *testing.T, cn *Pages, rel, name, email, msg string) {
	t.Helper()
	if store.OpenerInUse() != nil {
		text := "# P\n\n" + msg + " " + email + "\n"
		storeLandByHandAs(t, cn, name, email, msg, []storage.Write{{Rel: rel, Text: &text}})
		return
	}
	writePageSaying(t, cn, rel, msg+" "+email)
	key, in, _ := place.StoreOf(place.SpaceStores, rel)
	if r := storetest.GitIn(t, cn.Store, key, "add", "--", in); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if r := storetest.GitIn(t, cn.Store, key, "commit", "-q", "--author", name+" <"+email+">", "-m", msg, "--", in); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
}

// pageThereBlocked makes a look at the page slug fail, as root too: a
// folder in its file's place ("a folder in its place"; a file where its
// folder would be is no page: not there, B4.4a's throughAFile), or a
// socket by its file's name, which a write's rename would replace. The check it returns
// fails the test where the obstacle was changed.
func pageThereBlocked(t *testing.T, cn *Pages, how, slug string) func() {
	t.Helper()
	file := filepath.Join(cn.Cfg.Data, filepath.FromSlash(slug)+".md")
	at, mode := file, fs.ModeDir
	if how == "a folder in its place" {
		if err := os.MkdirAll(at, 0o755); err != nil {
			t.Fatal(err)
		}
	} else {
		at, mode = file, fs.ModeSocket
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Chdir(filepath.Dir(at)) // a socket's path is short: the temp folder's may not be
		l, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Base(at), Net: "unix"})
		if err != nil {
			t.Fatal(err)
		}
		l.SetUnlinkOnClose(false)
		l.Close()
	}
	return func() {
		t.Helper()
		if st, err := os.Lstat(at); err != nil || st.Mode().Type() != mode {
			t.Errorf("%s was changed: %v", at, err)
		}
	}
}

// pageThereNote: the slug of a quick note user made an hour before the clock.
func pageThereNote(t *testing.T, ph shared.PagesHeld, cn *Pages, user access.Asker) string {
	t.Helper()
	clock := cn.Clock
	cn.Clock = func() time.Time { return clock().Add(-time.Hour) }
	defer func() { cn.Clock = clock }()
	note, err := cn.CreateQuicknote(ph, user, "Idea", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	return note
}

// pageThereRefused fails the test where err is nil or a refusal (one that
// says the page is or isn't there): the store couldn't say, and its error
// is the answer.
func pageThereRefused(t *testing.T, what string, err error) {
	t.Helper()
	if _, ok := refusal.RefusalOf(err); err == nil || ok {
		t.Errorf("%s at a page the store couldn't look at: %v", what, err)
	}
}

// pageThereRefusedAs fails the test where err isn't the refusal of kind k
// saying msg of folder.
func pageThereRefusedAs(t *testing.T, err error, k refusal.Refusal, msg message, folder string) {
	t.Helper()
	if re, ok := refusal.RefusalOf(err); !ok || re.Kind != k || err.Error() != msg.With(folder).String() {
		t.Errorf("the move of %s/: told %v, not %q", folder, err, msg.With(folder))
	}
}

// pageThereSocket puts a socket at rel, a page's name on something that is
// no file: a listing of the pages skips it (storage.Skipped).
func pageThereSocket(t *testing.T, cn *Pages, rel string) {
	t.Helper()
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)), Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	l.SetUnlinkOnClose(false)
	l.Close()
}

// pageWritesErr: the error of an operation's answer, its other values
// dropped.
func pageWritesErr(v ...any) error {
	err, _ := v[len(v)-1].(error)
	return err
}

// pageWritesMovesGarden: pageWritesWiki with bob's page spaces/garden/p,
// alice's private page home, and garden's guide pulling in its page new
// (not there yet), which bob, who writes the space but not its guides,
// may not make.
func pageWritesMovesGarden(t *testing.T) (cn *Pages, fail *bool) {
	t.Helper()
	cn, fail, _ = pageWritesWiki(t)
	writersLand(t, cn, "bob", layouttest.Space("garden", "p.md"), "# P\n", false)
	writersLand(t, cn, "alice", layouttest.Space("garden", "AGENTS.md"), "# Guide\n\n@new.md\n", false)
	writersLand(t, cn, "alice", layouttest.Own("alice", "home.md"), "# Home\n", false)
	cn.ForgetGuideReadings([]string{filepath.Join(cn.WikiRoot(), layouttest.Space("garden", "AGENTS.md"))})
	return cn, fail
}

// pageWritesMovesStatFails: a store whose Stat fails for the page *slug
// alone.
type pageWritesMovesStatFails struct {
	storage.Store
	slug *string
}

// Stat: errPageWritesFailing for *slug, else the store's.
func (f pageWritesMovesStatFails) Stat(ctx context.Context, slug string) (storage.PageInfo, error) {
	if slug == *f.slug {
		return storage.PageInfo{}, errPageWritesFailing
	}
	return f.Store.Stat(ctx, slug)
}

// Close: the store's.
func (f pageWritesMovesStatFails) Close() error { return f.Store.(interface{ Close() error }).Close() }

// pageWritesRefused: err is a refusal of kind.
func pageWritesRefused(err error, kind refusal.Refusal) bool {
	r, ok := refusal.RefusalOf(err)
	return ok && r.Kind == kind
}

// pageWritesText: the page slug's text in the store, "" where it isn't
// there.
func pageWritesText(t *testing.T, cn *Pages, slug string) string {
	t.Helper()
	text, _, err := cn.PageStore().Read(context.Background(), slug)
	if err != nil && !errors.Is(err, storage.ErrNotExist) {
		t.Fatal(err)
	}
	return text
}

// pageWritesVersion: the text of the page at path in the version sha of
// its log.
func pageWritesVersion(t *testing.T, cn *Pages, path string, log []history.GitEntry, sha string) (string, bool) {
	t.Helper()
	text, deleted, ok, err := cn.VersionText(context.Background(), path, log, sha)
	if err != nil {
		t.Fatal(err)
	}
	return text, ok && !deleted
}

// pageWritesWiki: writersOnSQLite with alice, who owns the space garden,
// bob, an editor who writes in it, and vera, a viewer; the page notes
// (main space) committed by alice. fail: the store's Stat fails while set
// (pageWritesFailing); inner: the store under the double, to land on
// beside the wiki's own landings.
func pageWritesWiki(t *testing.T) (cn *Pages, fail *bool, inner *storage.Store) {
	t.Helper()
	fail, inner = new(bool), new(storage.Store)
	cn = writersOnSQLiteAs(t, func(s storage.Store) storage.Store {
		*inner = s
		return pageWritesFailing{Store: s, fail: fail}
	})
	configTake(t, cn, entriesUser("alice", "")+entriesUser("bob", "")+entriesUser("vera", "role = viewer\n"))
	writeSpace(t, cn, "garden", "members = alice:owns, bob:writes, vera:reads\n")
	writersLand(t, cn, "alice", "notes.md", "# Notes\n\nOne.\n", false)
	return cn, fail, inner
}

// pastContentCommitFiles writes each file (by its path in the wiki) and commits them
// all, in alice's name.
func pastContentCommitFiles(t *testing.T, cn *Pages, msg string, files map[string]string) {
	t.Helper()
	var paths []string
	for rel, text := range files {
		p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	if err := cn.GitCommit("alice", msg, paths...); err != nil {
		t.Fatal(err)
	}
}

// pastContentGitWrites: helpers that change the test wiki's pages and commit each
// change, as Zonewiki's page writes do (rel: a file's path in the wiki).
type pastContentGitWrites struct{ t *testing.T }

func (g pastContentGitWrites) at(cn *Pages, rel string) string {
	return filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
}

func (g pastContentGitWrites) write(cn *Pages, rel, text string) {
	g.t.Helper()
	if err := os.MkdirAll(filepath.Dir(g.at(cn, rel)), 0o777); err != nil {
		g.t.Fatal(err)
	}
	if err := os.WriteFile(g.at(cn, rel), []byte(text), 0o666); err != nil {
		g.t.Fatal(err)
	}
	if err := storeCommit(g.t, cn, "", "Save "+rel, g.at(cn, rel)); err != nil {
		g.t.Fatal(err)
	}
}

func (g pastContentGitWrites) move(cn *Pages, from, to string) {
	g.t.Helper()
	if err := os.MkdirAll(filepath.Dir(g.at(cn, to)), 0o777); err != nil {
		g.t.Fatal(err)
	}
	if store.OpenerInUse() != nil { // a move, as git's rename detection finds one
		storeLandByHand(g.t, cn, "", "Rename "+from, []storage.Write{{Rel: to, From: from}})
		return
	}
	if err := os.Rename(g.at(cn, from), g.at(cn, to)); err != nil {
		g.t.Fatal(err)
	}
	if store.OpenerInUse() != nil { // a move, as git's rename detection finds the one on disk
		x5Moves(g.t, cn, "", "Rename "+from, []string{from}, func(string) string { return to })
		return
	}
	storeCommitByStore(g.t, cn, "", "Rename "+from, g.at(cn, from), g.at(cn, to)) // a move to another space: a commit in each
}

func (g pastContentGitWrites) remove(cn *Pages, rel string) {
	g.t.Helper()
	if err := os.Remove(g.at(cn, rel)); err != nil {
		g.t.Fatal(err)
	}
	if err := storeCommit(g.t, cn, "", "Delete "+rel, g.at(cn, rel)); err != nil {
		g.t.Fatal(err)
	}
}

// pastContentSelectiveSyncs: atomicfile.SyncFile swapped, till the test ends, for one
// that syncs nothing and keeps what it was asked to: a file's or folder's
// path. at, when not nil, is called at each before it is kept. Not for a
// test that runs in parallel.
func pastContentSelectiveSyncs(t *testing.T, at func(path string)) func() []string {
	var mu sync.Mutex
	var synced []string
	was := atomicfile.SyncFile
	atomicfile.SyncFile = func(f *os.File) error {
		path := f.Name()
		if at != nil {
			at(path)
		}
		mu.Lock()
		defer mu.Unlock()
		synced = append(synced, path)
		return nil
	}
	t.Cleanup(func() { atomicfile.SyncFile = was })
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(synced)
	}
}

// pastContentSyncedIn: how many files right in dir were synced (a folder's own sync,
// Land's, is no file of it).
func pastContentSyncedIn(synced []string, dir string) int {
	n := 0
	for _, s := range synced {
		if filepath.Dir(s) == dir && s != dir {
			n++
		}
	}
	return n
}

// pastContentSyncedWrite: path was written by atomicfile.WriteSynced or
// WriteDurable: a temp file of it synced.
func pastContentSyncedWrite(synced []string, path string) bool {
	dir, base := filepath.Split(path)
	return slices.ContainsFunc(synced, func(s string) bool { return strings.HasPrefix(s, dir+"."+base+".tmp-") })
}

// pastContentTaskPastMove: what Zonewiki 0.8's move into spaces/ did to
// pastContentTaskPastWiki, in one commit under its words: alice's and dev's tasks,
// with their files, into their spaces' folders (the main task's and those
// of the task deleted for good stay), and format 2; the format then, as
// the move returned it.
func pastContentTaskPastMove(t *testing.T, cn *Pages) (int, error) {
	t.Helper()
	for from, to := range map[string]string{
		"private/alice/_tasks/tasks.json":                layouttest.TasksFile(layouttest.Own("alice")),
		"groups/dev/_tasks/tasks.json":                   layouttest.TasksFile(layouttest.Space("dev")),
		layouttest.TaskFiles(layouttest.Main, "t-alice"): layouttest.TaskFiles(layouttest.Own("alice"), "t-alice"),
		layouttest.TaskFiles(layouttest.Main, "t-dev"):   layouttest.TaskFiles(layouttest.Space("dev"), "t-dev"),
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(cn.Cfg.Data, filepath.FromSlash(to))), 0o777); err != nil {
			t.Fatal(err)
		}
		pastContentGitIn(t, cn, "mv", from, to)
	}
	pastContentWriteRel(t, cn, ".zone-format", "2\n")
	pastContentGitIn(t, cn, "add", "-A")
	pastContentGitIn(t, cn, "commit", "-q", "-m", commitwords.FoldersMoved.Say())
	return cn.CheckWikiFormat()
}

// pastContentTaskPastWiki: a wiki with git and users (alice in dev, bob) whose
// history holds every task's files in the main space's folder, as an
// earlier Zonewiki kept them: alice's private task's (t-alice), dev's
// (t-dev), the main task's (t-shared) and those of a task deleted for
// good (t-gone), each task in its owner's tasks file of the earlier
// layout; written by hand, in the format before spaces (1).
// pastContentTaskPastMove then moves them as Zonewiki 0.8's move did.
func pastContentTaskPastWiki(t *testing.T) *Pages {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
	}
	cn, _ := configContent(t, user("alice", "groups = dev\n")+user("bob", ""))
	cn.Cfg.Caps.History = true
	if err := cn.GitSetup(); err != nil {
		t.Fatal(err)
	}
	for rel, text := range map[string]string{
		".zone-format": "1\n",
		layouttest.TaskUpload(layouttest.Main, "t-alice", "scan.png"): "PNG",
		layouttest.TaskUpload(layouttest.Main, "t-dev", "spec.txt"):   "spec",
		layouttest.TaskUpload(layouttest.Main, "t-dev", "old.txt"):    "old",
		layouttest.TaskUpload(layouttest.Main, "t-shared", "s.txt"):   "s",
		layouttest.TaskUpload(layouttest.Main, "t-gone", "g.txt"):     "g",
	} {
		pastContentWriteRel(t, cn, rel, text)
	}
	pastContentTaskPastTasks(t, cn, "private/alice/_tasks/tasks.json", "t-alice")
	pastContentTaskPastTasks(t, cn, "groups/dev/_tasks/tasks.json", "t-dev")
	pastContentTaskPastTasks(t, cn, layouttest.TasksFile(layouttest.Main), "t-shared")
	pastContentGitIn(t, cn, "add", "-A")
	pastContentGitIn(t, cn, "commit", "-q", "-m", "Tasks and their files in the earlier layout")
	return cn
}

// The files of a vault: a picture with CR LF and NUL in it, which must
// arrive byte for byte, and a PDF.
var pastContentVaultFiles = fstest.MapFS{
	"My Vault/attachments/pic.png": {Data: []byte("\x89PNG\r\n\x1a\n\x00\x01\r\nend")},
	"My Vault/deck.pdf":            {Data: []byte("%PDF-1.4\n")},
}

// pastContentVaultPlan: a plan as the converter makes one, into folder, its files'
// names given in place's uploads.
func pastContentVaultPlan(folder string) *mdimport.Plan {
	return &mdimport.Plan{
		Pages: []mdimport.Page{
			{Slug: folder + "/garden", Text: "# Garden\n\n![pic](/_assets/pic.png)\n"},
			{Slug: folder + "/deep/notes", Text: "# Notes\n\n[deck](/_assets/deck.pdf)\n"},
		},
		Index: mdimport.Page{Slug: folder + "/index", Text: "# My Vault\n\n- [[" + folder + "/garden]]\n- [[" + folder + "/deep/notes]]\n"},
		Files: []mdimport.File{{Src: "My Vault/attachments/pic.png", Name: "pic.png"}, {Src: "My Vault/deck.pdf", Name: "deck.pdf"}},
	}
}

// placeLinks: a page linking to target in each of the places (a space's
// name, "~user" for a personal one, "" for the main space); returns their
// files by place.
func placeLinks(t *testing.T, cn *Pages, target string, places ...string) map[string]string {
	t.Helper()
	files := map[string]string{}
	for _, f := range places {
		rel := layouttest.Main + "/links.md"
		if f != "" {
			rel = layouttest.Addressed(f) + "/links.md"
		}
		files[f] = filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
		storeByHand(t, cn, rel, storeText("See [["+target+"]].\n"))
	}
	return files
}

// pullsDiary: the wiki's guide pulls in the diary now, read anew, or dana
// (outside the main space) reads it.
func pullsDiary(cn *Pages) bool {
	cn.GuidePulls.Lock()
	cn.GuidePulls.Slugs = nil
	cn.GuidePulls.Unlock()
	return cn.ReadGuidePulls(nil)["main/diary"] || cn.CanSee(access.AsUser("dana"), "main/diary") || cn.PlaceOf("main/diary").WikiGuide()
}

// pullsWiki: a wiki whose main space is owner's alone (members =
// owner:owns), with dana an admin outside it, who owns the space ops (her
// group's),
// and the files given (by their paths from the wiki); with git where git.
// dana writes the wiki's guide, as every admin does, but must never make it
// pull in a page of the main space, diary.md among them.
func pullsWiki(t *testing.T, git bool, files map[string]string) *Pages {
	t.Helper()
	cn, _ := configContent(t, entriesUser("owner", "")+entriesUser("dana", "role = admin\ngroups = ops\n")+"[group ops]\nowners = dana\n")
	writeSpace(t, cn, place.MainSpaceFile, "members = owner:owns\n")
	writeSpace(t, cn, "ops", "members = dana:owns\n")
	if git {
		storetest.GitOn(t, cn.Store, "ops")
	}
	files["main/diary.md"] = "# Diary\n\nsecret\n"
	rels := make([]string, 0, len(files))
	for rel, text := range files {
		p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o777)
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
		rels = append(rels, rel)
	}
	storeMirror(t, cn, rels...) // and in the store, where it isn't git
	if git {
		for _, key := range []string{place.MainSpaceName, "ops"} {
			if r := storetest.GitIn(t, cn.Store, key, "add", "-A"); r.Code != 0 {
				t.Fatal(r.Stderr)
			}
			if r := storetest.GitIn(t, cn.Store, key, "commit", "-q", "--allow-empty", "-m", "The wiki's files"); r.Code != 0 {
				t.Fatal(r.Stderr)
			}
		}
	}
	return cn
}

// putFile writes data at rel in the wiki, its folders made (by hand in
// the store too, where it isn't git: storeMirror).
func putFile(t *testing.T, cn *Pages, rel string, data []byte) {
	t.Helper()
	path := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o666); err != nil {
		t.Fatal(err)
	}
	storeMirror(t, cn, rel) // and in the store, where it isn't git
}

// set changes a variable for one test.
func set[T any](t *testing.T, v *T, to T) {
	old := *v
	*v = to
	t.Cleanup(func() { *v = old })
}

// spaceLinksFile: the text of the page slug in cn's wiki.
func spaceLinksFile(t *testing.T, cn *Pages, slug string) string {
	t.Helper()
	return storeFile(t, cn, filepath.Join(cn.Cfg.Data, filepath.FromSlash(slug+".md")))
}

// spacesWiki: membersWiki (alice in dev and ops, so in product; bob in
// design, so in product; carol in dev, disabled; dana an admin in no
// group; vera a viewer in ops), with erin, who waits for approval and is in
// dev, and frank, an editor in no group; each group's space as the
// fixtures write it (@<group>:writes).
func spacesWiki(t *testing.T) *Pages {
	t.Helper()
	cn := membersWiki(t)
	s := cn.Settings()
	s.Users["erin"] = &people.User{Name: "erin", Groups: []string{"dev"}, Disabled: true, Pending: true}
	s.Users["frank"] = &people.User{Name: "frank"}
	s.JoinGroups()
	return cn
}

// stderrOf: what f writes on standard error, Zonewiki's log among it.
// It swaps os.Stderr, the process's: never from a test that runs in parallel,
// or the log of another test races with the swap.
func stderrOf(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	was := os.Stderr
	os.Stderr = w
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	f()
	os.Stderr = was
	w.Close()
	return <-done
}

// storeByHand: text put at rel (nil: removed) as a hand does it, outside
// Zonewiki: the file written in (or removed from) the wiki's folder on
// git, or landed in the SQLite store's database by hand.
func storeByHand(t testing.TB, cn *Pages, rel string, text *string) {
	t.Helper()
	if store.OpenerInUse() != nil {
		storeLandByHand(t, cn, "", "", []storage.Write{{Rel: rel, Text: text}})
		return
	}
	p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	if text == nil {
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
		return
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(*text), 0o666); err != nil {
		t.Fatal(err)
	}
}

// storeByHandAt: text put at path (absolute) as a hand does it.
func storeByHandAt(t testing.TB, cn *Pages, path, text string) {
	t.Helper()
	storeByHand(t, cn, storeRel(cn, path), &text)
}

// storeCommit: GitCommit of the files at paths (absolute; a folder: every
// file in it but hidden ones and the store's database) as the test wrote
// them on disk: on git that commit; on the SQLite store, which can't land
// files written on disk, their texts landed through it as user's version
// with message (storeLand's way), one whose file is gone removed; the
// files that aren't pages by hand (storeMirror).
func storeCommit(t testing.TB, cn *Pages, user, message string, paths ...string) error {
	if store.OpenerInUse() == nil {
		return cn.GitCommit(user, message, paths...)
	}
	var writes []storage.Write
	var files []string
	for _, p := range paths {
		err := filepath.WalkDir(p, func(path string, d fs.DirEntry, err error) error {
			rel := storeRel(cn, path)
			switch {
			case errors.Is(err, fs.ErrNotExist) && path == p:
				writes = append(writes, storage.Write{Rel: rel})
				return nil
			case err != nil:
				return err
			case path != cn.Cfg.Data && (strings.HasPrefix(d.Name(), ".") || strings.HasPrefix(d.Name(), store.DBName)):
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			case d.IsDir():
				return nil
			}
			if strings.Contains("/"+rel, "/_assets/") {
				files = append(files, rel) // an upload: landed by hand, as Zonewiki's Writes take no upload
				return nil
			}
			b, err := os.ReadFile(path)
			writes = append(writes, storage.Write{Rel: rel, Text: storeText(string(b))})
			return err
		})
		if err != nil {
			return err
		}
	}
	storeMirror(t, cn, files...)
	if len(writes) == 0 {
		return nil
	}
	cn.PageStore()
	_, err := cn.Land(store.Landing{User: user, Message: message, Writes: writes})
	return err
}

// storeFile: the text of the file at path (absolute) as the wiki's store
// has it ("" where it has none): fileText's on git.
func storeFile(t *testing.T, cn *Pages, path string) string {
	t.Helper()
	if store.OpenerInUse() == nil {
		return fileText(t, path)
	}
	return storePage(cn, storeRel(cn, path))
}

// storeHas: the wiki's store holds a file at path (absolute).
func storeHas(cn *Pages, path string) bool {
	_, ok := storeRead(cn, storeRel(cn, path))
	return ok
}

// storeHistory: the main space's history where the wiki is kept in a
// repository per space, else the one store's.
func storeHistory(t testing.TB, cn *Pages) storage.History {
	t.Helper()
	key := storage.StoreKey("")
	if cn.Layout() == place.SpaceStores {
		key = place.MainSpaceName
	}
	h, err := cn.HistoryIn(key)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// storeHead: the version storeHistory holds last.
func storeHead(t testing.TB, cn *Pages) string {
	t.Helper()
	v, err := storeHistory(t, cn).Head(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return string(v)
}

// storeLand: texts (rel to text; a nil *string removes) landed as user's
// version with message through the wiki's store, whichever keeps it: a
// test's setup of pages as Zonewiki writes them (wikitest.LandTexts), in
// place of files written on disk and committed by path. Returns the
// version's id.
func storeLand[S string | *string](t testing.TB, cn *Pages, user, message string, texts map[string]S) string {
	t.Helper()
	rels := make([]string, 0, len(texts))
	for rel := range texts {
		rels = append(rels, rel)
	}
	slices.Sort(rels)
	writes := make([]storage.Write, 0, len(rels))
	for _, rel := range rels {
		w := storage.Write{Rel: rel}
		switch v := any(texts[rel]).(type) {
		case string:
			w.Text = &v
		case *string:
			w.Text = v
		}
		writes = append(writes, w)
	}
	cn.PageStore() // opens the pages, which a Landing of Writes lands in
	id, err := cn.Land(store.Landing{User: user, Message: message, Writes: writes})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// storeLandByHand: writes landed in the SQLite store's database through a
// handle of its own, no hook told (wikitest.ByHand's way), as user's
// version with message ("": "By hand"; any name, an upload too, a move by
// From); the version's id ("" for no writes).
func storeLandByHand(t testing.TB, cn *Pages, user, message string, writes []storage.Write) string {
	t.Helper()
	return storeLandByHandAs(t, cn, user, "", message, writes)
}

// storeMirror: the files at rels (paths from the wiki's folder) as the
// test wrote them on disk, taken into the wiki's store as a hand does it:
// nothing more on git, which reads the disk; on the SQLite store each
// landed by hand, the file there now or gone. A hidden one (.zone, .git)
// stays on disk alone.
func storeMirror(t testing.TB, cn *Pages, rels ...string) {
	t.Helper()
	if store.OpenerInUse() == nil {
		return
	}
	writes := make([]storage.Write, 0, len(rels))
	for _, rel := range rels {
		if strings.HasPrefix(rel, ".") || strings.Contains(rel, "/.") {
			continue // Zonewiki's and git's own (.zone, .git), on disk on every store
		}
		w := storage.Write{Rel: rel}
		if b, err := os.ReadFile(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))); err == nil {
			w.Text = storeText(string(b))
		} else if !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
		writes = append(writes, w)
	}
	storeLandByHand(t, cn, "", "", writes)
}

// storeNotYet: the test skipped on a store other than git's, since
// Zonewiki doesn't yet do there what it checks (why: the gap, and who
// owes it; wikitest.NotYetOnSQLite).
func storeNotYet(t testing.TB, why string) {
	t.Helper()
	if store.OpenerInUse() != nil {
		t.Skip("not yet on this store: " + why)
	}
}

// storeOnDiskOnly: the test skipped on a store other than git's, since
// what it looks at only a disk or git has (wikitest.OnDiskOnly).
func storeOnDiskOnly(t testing.TB, why string) {
	t.Helper()
	if store.OpenerInUse() != nil {
		t.Skip("only a wiki kept as files on disk has it: " + why)
	}
}

// storePage: the file rel as the wiki's store has it ("" where it has
// none).
func storePage(cn *Pages, rel string) string {
	text, _ := storeRead(cn, rel)
	return text
}

// storeRead: the text at rel as the wiki's store holds it (a page's
// through its pages, a file's through its files); false where it can't
// be read.
func storeRead(cn *Pages, rel string) (string, bool) {
	ctx := context.Background()
	if slug, ok := strings.CutSuffix(rel, ".md"); ok {
		text, _, err := cn.PageStore().Read(ctx, slug)
		return text, err == nil
	}
	f, err := cn.FileStore().Open(ctx, rel)
	if err != nil {
		return "", false
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	return string(b), err == nil
}

// storeRel: path's path from the wiki's folder, as the store names it.
func storeRel(cn *Pages, path string) string {
	rel, _ := filepath.Rel(cn.Cfg.Data, path)
	return filepath.ToSlash(rel)
}

// storeRoot: the first version of the wiki's history, followed back from
// its last.
func storeRoot(t testing.TB, cn *Pages) string {
	t.Helper()
	return storeBack(t, cn, -1)
}

// storeShort: a version's id cut to n, as a short sha is; an id shorter
// than n (a store that counts its versions) whole.
func storeShort(v string, n int) string { return v[:min(n, len(v))] }

// storeText: the address of a copy of s, a text for storeLand.
func storeText(s string) *string { return &s }

// unversionedWiki: a wiki with git holding main's p, q, notes/r, notes/gone,
// and bob's private x, committed; then alice's draft of p, bob's of q,
// notes/r edited by hand, notes/gone removed by hand, new.md and bob's
// new.md never committed, added.md added but not committed, "a b.md" and
// "ü.md" edited, and sub/ a repository of its own.
func unversionedWiki(t *testing.T) *Pages {
	t.Helper()
	cn := importOpContent(t)
	t.Cleanup(func() { cn.ForgetDrafts("main/p.md", "main/q.md") })
	for _, rel := range []string{"main/p.md", "main/q.md", "main/notes/r.md", "main/notes/gone.md", layouttest.Own("bob", "x.md"), "main/a b.md", "main/ü.md"} {
		pastContentCommitPage(t, cn, rel, "# "+rel+"\n", "Create "+rel)
	}
	write := func(rel, text string) {
		t.Helper()
		p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil || os.WriteFile(p, []byte(text), 0o666) != nil {
			t.Fatal("can't write", rel)
		}
	}
	for _, rel := range []string{"main/p.md", "main/q.md", "main/notes/r.md", "main/new.md", layouttest.Own("bob", "new.md"), "main/added.md", "main/a b.md", "main/ü.md", "main/sub/s.md"} {
		write(rel, "# "+rel+"\nchanged\n")
	}
	cn.NoteDraft(filepath.Join(cn.Cfg.Data, "main", "p.md"), "alice")
	cn.NoteDraft(filepath.Join(cn.Cfg.Data, "main", "q.md"), "bob")
	if err := os.Remove(filepath.Join(cn.Cfg.Data, "main", "notes", "gone.md")); err != nil {
		t.Fatal(err)
	}
	if r := storetest.GitIn(t, cn.Store, "main", "add", "--", "added.md"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if out, err := exec.Command("git", "-C", filepath.Join(cn.Cfg.Data, "main", "sub"), "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init sub: %v %s", err, out)
	}
	return cn
}

// uploadLandingFS: an import's source whose file named at, once opened,
// first calls then (a page or a file made meanwhile), or fails to open.
type uploadLandingFS struct {
	fstest.MapFS
	at   string
	then func()
}

func (f uploadLandingFS) Open(name string) (fs.File, error) {
	if name == f.at {
		if f.then == nil {
			return nil, errors.New("can't be read")
		}
		f.then()
	}
	return f.MapFS.Open(name)
}

// uploadLandingFile: the bytes at rel in cn's wiki, "" where none.
func uploadLandingFile(t *testing.T, cn *Pages, rel string) string {
	t.Helper()
	got, _ := storeRead(cn, rel)
	return got
}

// uploadLandingLocked: dir (a rel) set to mode for the test (0: EACCES on a
// look into it; 0o555: on a write into it), given back after it. Skips where
// the mode doesn't stop the test (root without the cap drop).
func uploadLandingLocked(t *testing.T, cn *Pages, dir string, mode os.FileMode) {
	t.Helper()
	path := filepath.Join(cn.Cfg.Data, filepath.FromSlash(dir))
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o777) })
	switch mode {
	case 0:
		if _, err := os.ReadDir(path); err == nil {
			t.Skip("the folder can still be read (root without the cap drop)")
		}
	case 0o555:
		if f, err := os.CreateTemp(path, ".probe-"); err == nil {
			_ = f.Close()
			_ = os.Remove(f.Name())
			t.Skip("the folder can still be written (root without the cap drop)")
		}
	}
}

// uploadLandingNoSeek: a body whose size can't be told (a Seek to its
// end fails; one to its start doesn't).
type uploadLandingNoSeek struct{ *strings.Reader }

func (r uploadLandingNoSeek) Seek(off int64, whence int) (int64, error) {
	if whence == io.SeekEnd {
		return 0, errors.New("no seek")
	}
	return r.Reader.Seek(off, whence)
}

// uploadReadsNames: the names in the folder rel of the wiki, sorted.
func uploadReadsNames(t *testing.T, cn *Pages, rel string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// usedKnown: what the wiki holds (UsedBytes), the test failed where its
// size can't be told.
func usedKnown(t *testing.T, cn *Pages, fresh bool) int64 {
	t.Helper()
	n, err := cn.UsedBytes(fresh)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// wikiFile: the text of the file rel of the wiki, "" when it isn't there.
func wikiFile(cn *Pages, rel string) string {
	if store.OpenerInUse() != nil && strings.HasSuffix(rel, ".md") {
		text, _, _ := cn.PageStore().Read(context.Background(), strings.TrimSuffix(rel, ".md"))
		return text
	}
	b, _ := os.ReadFile(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)))
	return string(b)
}

// withGroups: users as "name" or "name:group,group", and the groups made of
// groups (group → what it includes), as a settings file would give them;
// each group's folder its people's, as a space's file of @<group>:writes
// makes it (WriteGroupSpaces).
func withGroups(t *testing.T, cn *Pages, includes map[string][]string, users ...string) {
	t.Helper()
	s := cn.Settings()
	s.Users, s.Includes = map[string]*people.User{}, includes
	for _, u := range users {
		name, groups, _ := strings.Cut(u, ":")
		s.Users[name] = &people.User{Name: name}
		if groups != "" {
			s.Users[name].Groups = strings.Split(groups, ",")
		}
	}
	s.JoinGroups()
	if err := cn.WriteGroupSpaces(s); err != nil {
		t.Fatal(err)
	}
	if _, err := cn.Store.StartStores(cn.Settings()); err != nil { // each user's own store, which no space's file makes
		t.Fatal(err)
	}
}

func withUsers(t *testing.T, cn *Pages, names ...string) {
	t.Helper()
	cn.Settings().Users = map[string]*people.User{}
	for _, n := range names {
		cn.Settings().Users[n] = &people.User{Name: n}
	}
	if _, err := cn.Store.StartStores(cn.Settings()); err != nil { // each user's own store, which no space's file makes
		t.Fatal(err)
	}
}

// writePages: pages "# P" at these slugs.
func writePages(t *testing.T, cn *Pages, slugs ...string) {
	t.Helper()
	for _, s := range slugs {
		writeTestPage(t, cn, s+".md")
	}
}

// writeSpace: the space name's file is text, written past Zonewiki and
// taken up as a running Zonewiki takes it up between requests.
func writeSpace(t *testing.T, cn *Pages, name, text string) {
	t.Helper()
	p := cn.StatePath(people.SpaceFilesDir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	cn.TakeSpacesNow()
}

func writeTestPage(t *testing.T, cn *Pages, rel string) {
	t.Helper()
	p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("# P\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	storeMirror(t, cn, rel) // and in the store, where it isn't git
}

// writersLand: rel's text landed by user, as a draft or as a version.
func writersLand(t *testing.T, cn *Pages, user, rel, text string, draft bool) {
	t.Helper()
	l := store.Landing{User: user, Message: "Edit " + rel, Draft: draft, Writes: []storage.Write{{Rel: rel, Text: &text}}}
	if _, err := cn.LandWrites(context.Background(), l); err != nil {
		t.Fatal(err)
	}
}

// writersOnSQLite: testContent on the SQLite store (store.OpenerInUse(), put
// back when the test ends), with what it can do (a history), its pages
// opened; skipped in
// a build without the tag. Not parallel: store.OpenerInUse() is the process's.
func writersOnSQLite(t *testing.T) *Pages {
	t.Helper()
	cn, _ := writersOnSQLiteUnreadable(t)
	return cn
}

// writersOnSQLiteAs: writersOnSQLite, each store opened handed out as
// wrap makes it (a test's double around it).
func writersOnSQLiteAs(t *testing.T, wrap func(storage.Store) storage.Store) *Pages {
	t.Helper()
	x4WrapStores(t, "the SQLite store is in the build with the tag sqlitestore alone", wrap)
	cn := testPages(t, nil)
	cn.Cfg.Caps = store.OpenerInUse().Caps
	cn.PageStore()
	return cn
}

// writersOnSQLiteUnreadable: writersOnSQLite, its store's Unversioned
// failing (so Writer and Writers fail) while *fail is set.
func writersOnSQLiteUnreadable(t *testing.T) (*Pages, *bool) {
	t.Helper()
	fail := new(bool)
	cn := writersOnSQLiteAs(t, func(s storage.Store) storage.Store { return writersUnreadable{Store: s, fail: fail} })
	return cn, fail
}

// x1Draft: user's draft of the page rel (a page "# P"): on git the file
// written and its writer noted (NoteDraft), as a write that doesn't land
// yet does; on the SQLite store, which keeps its drafts' writers itself,
// a draft landed as user's.
func x1Draft(t *testing.T, cn *Pages, rel, user string) {
	t.Helper()
	if store.OpenerInUse() == nil {
		writeTestPage(t, cn, rel)
		cn.NoteDraft(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)), user)
		return
	}
	x1LandDraft(t, cn, rel, user, "# P\n")
}

// x2Log: the wiki's history as git log --format="%an %s" gives it, newest
// first, each version's author and subject on a line of its own, followed
// back by first parents from the last.
func x2Log(t *testing.T, cn *Pages) string {
	t.Helper()
	if store.OpenerInUse() == nil {
		return storetest.GitIn(t, cn.Store, place.MainSpaceName, "log", "--format=%an %s").Stdout
	}
	var out strings.Builder
	for v := storage.Version(storeHead(t, cn)); v != ""; {
		c, err := storeHistory(t, cn).Change(context.Background(), v)
		if err != nil {
			t.Fatal(err)
		}
		subject, _, _ := strings.Cut(c.Message, "\n")
		out.WriteString(c.Author + " " + subject + "\n")
		v = ""
		if len(c.Parents) > 0 {
			v = c.Parents[0]
		}
	}
	return out.String()
}

// x2OffDisk: the files at rels, which a test wrote on disk and took into
// the store (storeMirror), taken off the disk where the store isn't git's:
// that store's wiki has no files there.
func x2OffDisk(t *testing.T, cn *Pages, rels ...string) {
	t.Helper()
	if store.OpenerInUse() == nil {
		return
	}
	for _, rel := range rels {
		if err := os.Remove(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))); err != nil {
			t.Fatal(err)
		}
	}
}

// x2Older: the page file rel made older than the pages at newer, as a
// list by last edit orders them: on git its mtime set to at; on a store
// that keeps the time of a version, each of newer landed again by hand
// after it (a newline added, so it is a change).
func x2Older(t *testing.T, cn *Pages, rel string, at time.Time, newer ...string) {
	t.Helper()
	if store.OpenerInUse() == nil {
		if err := os.Chtimes(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)), at, at); err != nil {
			t.Fatal(err)
		}
		return
	}
	for _, n := range newer {
		text, ok := storeRead(cn, n)
		if !ok {
			t.Fatalf("%s can't be read", n)
		}
		storeByHand(t, cn, n, storeText(text+"\n"))
	}
}

// x2Under: the rels the wiki's store holds under any of the folders (each
// ending in "/"); none on git, whose files a test looks for on disk. A
// listing that fails fails the test, never "none there".
func x2Under(t *testing.T, cn *Pages, folders ...string) []string {
	t.Helper()
	if store.OpenerInUse() == nil {
		return nil
	}
	var got []string
	err := cn.FileStore().Entries(context.Background(), storage.Whole(), func(e storage.Entry) bool {
		for _, f := range folders {
			if strings.HasPrefix(e.Rel, f) {
				got = append(got, e.Rel)
			}
		}
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// x3ByHand: rel changed by author as a hand does it, outside Zonewiki
// (byHand: on git a commit in a terminal, under another address); on the
// SQLite store a version landed by author through a handle of its own.
func x3ByHand(t *testing.T, cn *Pages, rel, author string) {
	t.Helper()
	if store.OpenerInUse() == nil {
		byHand(t, cn, rel, author)
		return
	}
	text := "# P\n\nby hand, " + author + "\n"
	storeLandByHand(t, cn, author, "by hand", []storage.Write{{Rel: rel, Text: &text}})
}

// x3Delete: rel removed as user's version with msg, through the store
// (on git: the file removed and committed by path, as before); its id.
func x3Delete(t testing.TB, cn *Pages, user, msg, rel string) string {
	t.Helper()
	if store.OpenerInUse() != nil {
		return storeLand(t, cn, user, msg, map[string]*string{rel: nil})
	}
	p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := cn.GitCommit(user, msg, p); err != nil {
		t.Fatal(err)
	}
	return storeHead(t, cn)
}

// x3Draft: text put at rel as a page's text not in a version yet: on git
// the file written on disk, uncommitted; on the SQLite store a draft of
// no writer (as a hand's).
func x3Draft(t testing.TB, cn *Pages, rel, text string) {
	t.Helper()
	if store.OpenerInUse() == nil {
		p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
		return
	}
	// A copy a setup left on disk (written there and mirrored) goes: the
	// store refuses to commit a rel the wiki's folder holds a file of.
	if err := os.Remove(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))); err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	cn.PageStore()
	if _, err := cn.LandWrites(context.Background(), store.Landing{Draft: true, Writes: []storage.Write{{Rel: rel, Text: &text}}}); err != nil {
		t.Fatal(err)
	}
}

// x3FailingWiki: a wiki on the SQLite store (skipped without it) whose
// store fails as *fail names (x3Failing), users and spaces as config and
// spaces give them (name to its members line).
func x3FailingWiki(t *testing.T, config string, spaces map[string]string) (*Pages, *string) {
	t.Helper()
	fail := new(string)
	cn := writersOnSQLiteAs(t, func(s storage.Store) storage.Store { return x3Failing{Store: s, fail: fail} })
	configTake(t, cn, config)
	for name, members := range spaces {
		writeSpace(t, cn, name, members)
	}
	return cn, fail
}

// x3Files: the rels the version v changed.
func x3Files(t testing.TB, cn *Pages, v string) []string {
	t.Helper()
	var rels []string
	for _, f := range x3Version(t, cn, v).Files {
		rels = append(rels, f.Rel)
	}
	return rels
}

// x3PageThere: the page slug is there, as the store says (on git: its
// file on disk); a failed look fails the test, never "not there".
func x3PageThere(t testing.TB, cn *Pages, slug string) bool {
	t.Helper()
	if store.OpenerInUse() == nil {
		return pagefiles.Exists(cn.SafePath(slug))
	}
	_, err := cn.PageStore().Stat(context.Background(), slug)
	if errors.Is(err, fs.ErrNotExist) {
		return false
	} else if err != nil {
		t.Fatal(err)
	}
	return true
}

// x3RefuseCommits: on the SQLite store, which runs no git hook, every
// landing refuse takes stopped at its commit step (Store.Steps, as a
// pre-commit or commit-msg hook stops git's commit).
func x3RefuseCommits(t *testing.T, cn *Pages, refuse func(store.Landing) bool) {
	t.Helper()
	cn.Store.Steps = func(step store.Step, l store.Landing) error {
		if step == store.StepCommit && refuse(l) {
			// Named as git's error names the commit, so that a refusal
			// passing it on to who may not read it is seen.
			return fmt.Errorf("refused at the commit step (x3): %s's %q of %v", l.User, l.Message, l.Also)
		}
		return nil
	}
	t.Cleanup(func() { cn.Store.Steps = nil })
}

// x3Subjects: the first lines of the history's versions, newest first, as
// "author subject".
func x3Subjects(t testing.TB, cn *Pages) []string {
	t.Helper()
	var out []string
	err := storeHistory(t, cn).Log(context.Background(), storage.LogAsk{In: storage.Whole()}, func(c storage.Change) bool {
		subject, _, _ := strings.Cut(c.Message, "\n")
		out = append(out, c.Author+" "+subject)
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// x3Version: the version v of the wiki's history, read through its store.
func x3Version(t testing.TB, cn *Pages, v string) storage.Change {
	t.Helper()
	c, err := storeHistory(t, cn).Change(context.Background(), storage.Version(v))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// x4Failing: a fault failing each op of ops whatever its arg.
func x4Failing(ops ...string) x4Fault {
	return func(op, _ string) error {
		if slices.Contains(ops, op) {
			return errX4Unreadable
		}
		return nil
	}
}

// x4FailingOn: a fault failing op on arg alone.
func x4FailingOn(op, arg string) x4Fault {
	return func(o, a string) error {
		if o == op && a == arg {
			return errX4Unreadable
		}
		return nil
	}
}

// x4LandHand: text landed at rel on the store s itself, as bob, beside
// the wiki's own landings (no Steps, no lock).
func x4LandHand(s storage.Store, rel, text string) error {
	_, err := s.Land(context.Background(), storage.Landing{User: "bob", Message: "Create " + rel, Writes: []storage.Write{{Rel: rel, Text: &text}}})
	return err
}

// x4OnSQLite: the SQLite store's opener swapped in for the rest of the
// test (x4WrapStores), each store it opens an x4Store asking *fault (nil:
// none fails); skipped in a build without the tag sqlitestore, git's
// store's case being the disk's tests (of: which). inner: the store under the double opened last and still open,
// to land on beside the wiki's own landings.
func x4OnSQLite(t *testing.T, of string) (fault *x4Fault, inner func() storage.Store) {
	t.Helper()
	fault = new(x4Fault)
	inner = x4WrapStores(t, "the SQLite store's case of "+of+", which is git's", func(s storage.Store) storage.Store {
		return x4Store{Store: s, fault: fault}
	})
	return fault, inner
}

// x4Uncommitted: the files not yet in a version, A-Z.
func x4Uncommitted(t *testing.T, cn *Pages) []string {
	t.Helper()
	var out []string
	for _, f := range must(cn.UncommittedFiles()) {
		out = append(out, f.Filepath)
	}
	slices.Sort(out)
	return out
}

// x4Unreadable: a fault failing the files' reads (Files.Stat, Open,
// List, Entries) of each of rels and of what lies under it: rows the
// store can't read through Files (its pages' reads still answer).
func x4Unreadable(rels ...string) x4Fault {
	return func(op, arg string) error {
		if !strings.HasPrefix(op, "Files.") {
			return nil
		}
		for _, rel := range rels {
			if arg == rel || strings.HasPrefix(arg, strings.TrimSuffix(rel, "/")+"/") {
				return errX4Unreadable
			}
		}
		return nil
	}
}

// x5EditAtCommit: on a store other than git's, text put at rel by hand
// (storeByHand) at the commit step of the next landing (Store.Steps,
// before its transaction): a change made meanwhile, after the landing
// read what it writes over.
func x5EditAtCommit(t *testing.T, cn *Pages, rel, text string) {
	t.Helper()
	done := false
	cn.Steps = func(step store.Step, l store.Landing) error {
		if step == store.StepCommit && !done {
			done = true
			storeByHand(t, cn, rel, &text)
		}
		return nil
	}
	t.Cleanup(func() { cn.Steps = nil })
}

// x5FailingWiki: a wiki on the SQLite store (skipped without it) whose
// store is x5Failing, with alice and bob, alice owning the space garden;
// the two switches, "" for off.
func x5FailingWiki(t *testing.T) (cn *Pages, slug, skip *string) {
	t.Helper()
	slug, skip = new(string), new(string)
	cn = writersOnSQLiteAs(t, func(s storage.Store) storage.Store { return x5Failing{Store: s, slug: slug, skip: skip} })
	configTake(t, cn, entriesUser("alice", "")+entriesUser("bob", ""))
	writeSpace(t, cn, "garden", "members = alice:owns\n")
	return cn, slug, skip
}

// x5LookOnly: before the name in x5Failing's *slug, its Stat fails but
// its Read is the store's: a guard's look fails, a read after it would
// not hide a look taken as "there".
const x5LookOnly = "look only:"

// yesTo: the door's yes to what moving the page slug to newSlug asks of
// user now (AskError.Digest; "" where it asks none).
func yesTo(cn *Pages, user access.Asker, slug, newSlug string) string {
	_, _, err := cn.CheckRename(user, slug, newSlug, "")
	return digestOf(err)
}

// errX4Unreadable: what the double fails with.
var errX4Unreadable = errors.New("the store can't read it (a test's double)")

// membersWiki: a wiki whose users are in groups every way there is: alice
// in two (dev, ops) and, as dev is part of it, in product; bob in design
// and so in product; carol in dev but disabled; dana an admin in none; vera
// a viewer in ops; and the group old, which nobody is in.
func membersWiki(t *testing.T) *Pages {
	t.Helper()
	cn := testPages(t, nil)
	withGroups(t, cn, map[string][]string{"product": {"dev", "design"}, "old": {}}, "alice:dev,ops", "bob:design", "carol:dev", "dana", "vera:ops")
	cn.Settings().Users["dana"].Role = people.RoleAdmin
	cn.Settings().Users["vera"].Role = people.RoleViewer
	cn.Settings().Users["carol"].Disabled = true
	return cn
}

// moveLinkText: moveLinkContent's page's text, its links /-led as they
// are written from any space to dev's pages.
const moveLinkText = "# Links\n\nSee [[/dev/x]], [x](/page/dev/x) and [[/dev/f/a]].\n"

// pageWritesFailing: a store whose Stat fails while *fail is set.
type pageWritesFailing struct {
	storage.Store
	fail *bool
}

// Stat: errPageWritesFailing while *fail is set, else the store's.
func (f pageWritesFailing) Stat(ctx context.Context, slug string) (storage.PageInfo, error) {
	if *f.fail {
		return storage.PageInfo{}, errPageWritesFailing
	}
	return f.Store.Stat(ctx, slug)
}

// Close: the store's.
func (f pageWritesFailing) Close() error { return f.Store.(interface{ Close() error }).Close() }

// pastContentCommitPage writes text to rel and commits it as alice.
func pastContentCommitPage(t *testing.T, cn *Pages, rel, text, msg string) string {
	t.Helper()
	return storeLand(t, cn, "alice", msg, map[string]*string{rel: &text})
}

func pastContentGitIn(t *testing.T, cn *Pages, args ...string) string {
	t.Helper()
	r := storetest.GitIn(t, cn.Store, place.MainSpaceName, args...)
	if r.Code != 0 {
		t.Fatalf("git %v: %s", args, r.Stderr)
	}
	return strings.TrimSpace(r.Stdout)
}

// pastContentTaskPastTasks writes a tasks file at rel in cn holding the task id.
func pastContentTaskPastTasks(t *testing.T, cn *Pages, rel, id string) {
	t.Helper()
	p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := taskfiles.Write(p, []*access.Task{{ID: id, Title: "Task " + id, CreatedAt: "2026-01-02T10:00:00"}}, false); err != nil {
		t.Fatal(err)
	}
}

func pastContentWriteRel(t *testing.T, cn *Pages, rel, text string) {
	t.Helper()
	p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil || os.WriteFile(p, []byte(text), 0o600) != nil {
		t.Fatal("can't write", rel)
	}
}

// storeBack: the version back versions before the wiki's last, following
// first parents (back < 0: the first version); the test fails where the
// history holds fewer.
func storeBack(t testing.TB, cn *Pages, back int) string {
	t.Helper()
	v := storage.Version(storeHead(t, cn))
	for n := 0; n != back; n++ {
		c, err := storeHistory(t, cn).Change(context.Background(), v)
		if err != nil {
			t.Fatal(err)
		}
		if len(c.Parents) == 0 {
			if back < 0 {
				break
			}
			t.Fatalf("no version %d back from the last: %s has no parent", back, v)
		}
		v = c.Parents[0]
	}
	return string(v)
}

// storeLandByHandAs: storeLandByHand with the author's address email, as
// a hand committing as "user <email>" gives it.
func storeLandByHandAs(t testing.TB, cn *Pages, user, email, message string, writes []storage.Write) string {
	t.Helper()
	all := func(string) bool { return true }
	s, err := store.OpenerInUse().Open(filepath.Join(cn.Cfg.Data, store.DBName), storage.NameRules{Page: all, File: all}, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.(io.Closer).Close()
	if len(writes) == 0 {
		return ""
	}
	if message == "" {
		message = "By hand"
	}
	l, err := s.Land(context.Background(), storage.Landing{User: user, Email: email, Message: message, Writes: writes})
	if err != nil {
		t.Fatal(err)
	}
	return string(l.Version)
}

// writersSQLiteOpen: the SQLite store's opener for a test, set in the
// build with the tag sqlitestore alone (writers_sqlite_test.go); nil:
// the tests on it are skipped.
var writersSQLiteOpen func(t testing.TB) func(db string, rules storage.NameRules, sync bool) (storage.Store, error)

// writersUnreadable: a store whose Unversioned fails while *fail is set.
type writersUnreadable struct {
	storage.Store
	fail *bool
}

// Unversioned: an error while *fail is set, else the store's.
func (u writersUnreadable) Unversioned(ctx context.Context, ask storage.UnversionedAsk) ([]storage.Unversioned, error) {
	if *u.fail {
		return nil, errors.New("the writers can't be read")
	}
	return u.Store.Unversioned(ctx, ask)
}

// Close: the store's.
func (u writersUnreadable) Close() error { return u.Store.(interface{ Close() error }).Close() }

// x1LandDraft: user's draft of rel with text, landed through the wiki's
// store (a write that places its text and commits it later).
func x1LandDraft(t *testing.T, cn *Pages, rel, user, text string) {
	t.Helper()
	cn.PageStore()
	if _, err := cn.Land(store.Landing{User: user, Message: "Save " + rel, Draft: true, Writes: []storage.Write{{Rel: rel, Text: &text}}}); err != nil {
		t.Fatal(err)
	}
}

// x3Failing: a store whose Folders, Names and TextAt of a rel fail while
// set: fail names the method ("Folders", "Names", "TextAt <rel>"; "TextAt" every rel, "Read <slug>" a page's read, "Stat <slug>" a page's stat, "Open <rel>" a file's open, "Deleted texts" a walk of the deleted with their texts).
type x3Failing struct {
	storage.Store
	fail *string
}

func (f x3Failing) Folders(ctx context.Context, under string) ([]string, error) {
	if *f.fail == "Folders" {
		return nil, errX3Failing
	}
	return f.Store.Folders(ctx, under)
}

func (f x3Failing) Names(ctx context.Context, in storage.Scope, see func(string) bool) error {
	if *f.fail == "Names" {
		return errX3Failing
	}
	return f.Store.Names(ctx, in, see)
}

func (f x3Failing) Read(ctx context.Context, slug string) (string, storage.Stamp, error) {
	if *f.fail == "Read "+slug {
		return "", storage.Stamp{}, errX3Failing
	}
	return f.Store.Read(ctx, slug)
}

func (f x3Failing) Stat(ctx context.Context, slug string) (storage.PageInfo, error) {
	if *f.fail == "Stat "+slug {
		return storage.PageInfo{}, errX3Failing
	}
	return f.Store.Stat(ctx, slug)
}

func (f x3Failing) TextAt(ctx context.Context, v storage.Version, rel string) (string, error) {
	if *f.fail == "TextAt" || *f.fail == "TextAt "+rel {
		return "", errX3Failing
	}
	return f.Store.TextAt(ctx, v, rel)
}

func (f x3Failing) Deleted(ctx context.Context, ask storage.DeletedAsk, see func(storage.Removal) bool) error {
	if *f.fail == "Deleted texts" && ask.Texts {
		return errX3Failing
	}
	return f.Store.Deleted(ctx, ask, see)
}

// Files: the store's files, whose Open of a rel fails while *fail names
// it ("Open <rel>").
func (f x3Failing) Files() storage.Files { return x3FailingFiles{Files: f.Store.Files(), fail: f.fail} }

func (f x3Failing) Close() error { return f.Store.(interface{ Close() error }).Close() }

// x4Fault: the double's answer to op on arg, in place of the store's: an
// error fails it, nil lets the store answer (the fault may act first, as
// a writer landing meanwhile). op: "Files.Stat", "Files.Open" (arg: the
// rel), "Files.List" (arg: the folder), "Files.Entries" (arg: each of
// the scope's prefixes, the walk failing; then each entry's rel, a failed
// one skipped as an entry the store can't read, storage.Skipped.Files),
// "Unversioned" (arg: the ask's Rel), "At" (TextAt, OpenAt, CopyAt,
// SizeAt, SameAt; arg: "version:rel"), "Log" (arg: the ask's Rel),
// "Change" (arg: the version), "Changes", "Head", "Diff" (arg: the ask's
// FromRel), "Land" (arg: the landing's message).
type x4Fault func(op, arg string) error

// x4Store: a store whose answers *fault may fail.
type x4Store struct {
	storage.Store
	fault *x4Fault
}

func (s x4Store) Files() storage.Files { return x4Files{Files: s.Store.Files(), fault: s.fault} }

func (s x4Store) Unversioned(ctx context.Context, ask storage.UnversionedAsk) ([]storage.Unversioned, error) {
	if err := x4Ask(s.fault, "Unversioned", ask.Rel); err != nil {
		return nil, err
	}
	return s.Store.Unversioned(ctx, ask)
}

func (s x4Store) TextAt(ctx context.Context, v storage.Version, rel string) (string, error) {
	if err := x4Ask(s.fault, "At", x4At(v, rel)); err != nil {
		return "", err
	}
	return s.Store.TextAt(ctx, v, rel)
}

func (s x4Store) OpenAt(ctx context.Context, v storage.Version, rel string) (io.ReadCloser, error) {
	if err := x4Ask(s.fault, "At", x4At(v, rel)); err != nil {
		return nil, err
	}
	return s.Store.OpenAt(ctx, v, rel)
}

func (s x4Store) CopyAt(ctx context.Context, v storage.Version, rel string, w io.Writer) error {
	if err := x4Ask(s.fault, "At", x4At(v, rel)); err != nil {
		return err
	}
	return s.Store.CopyAt(ctx, v, rel, w)
}

func (s x4Store) SizeAt(ctx context.Context, v storage.Version, rel string) (int64, error) {
	if err := x4Ask(s.fault, "At", x4At(v, rel)); err != nil {
		return 0, err
	}
	return s.Store.SizeAt(ctx, v, rel)
}

func (s x4Store) SameAt(ctx context.Context, v storage.Version, rel string) (bool, error) {
	if err := x4Ask(s.fault, "At", x4At(v, rel)); err != nil {
		return false, err
	}
	return s.Store.SameAt(ctx, v, rel)
}

func (s x4Store) Log(ctx context.Context, ask storage.LogAsk, see func(storage.Change) bool) error {
	if err := x4Ask(s.fault, "Log", ask.Rel); err != nil {
		return err
	}
	return s.Store.Log(ctx, ask, see)
}

func (s x4Store) Change(ctx context.Context, v storage.Version) (storage.Change, error) {
	if err := x4Ask(s.fault, "Change", string(v)); err != nil {
		return storage.Change{}, err
	}
	return s.Store.Change(ctx, v)
}

func (s x4Store) Changes(ctx context.Context, ids []storage.Version, ask storage.ChangesAsk, see func(storage.Change) bool) error {
	if err := x4Ask(s.fault, "Changes", ""); err != nil {
		return err
	}
	return s.Store.Changes(ctx, ids, ask, see)
}

func (s x4Store) Head(ctx context.Context) (storage.Version, error) {
	if err := x4Ask(s.fault, "Head", ""); err != nil {
		return "", err
	}
	return s.Store.Head(ctx)
}

func (s x4Store) Diff(ctx context.Context, ask storage.DiffAsk) (string, error) {
	if err := x4Ask(s.fault, "Diff", ask.FromRel); err != nil {
		return "", err
	}
	return s.Store.Diff(ctx, ask)
}

func (s x4Store) Land(ctx context.Context, l storage.Landing) (storage.Landed, error) {
	if err := x4Ask(s.fault, "Land", l.Message); err != nil {
		return storage.Landed{}, err
	}
	return s.Store.Land(ctx, l)
}

// x4WrapStores: the SQLite store's opener (writersSQLiteOpen, set under
// the tag sqlitestore) in store.OpenerInUse() for the rest of the test,
// each store it opens handed out as wrap makes it (a test's double around
// it), closed by the wiki or, when the test ends, by the opener; skipped
// with skip where writersSQLiteOpen is nil (a build without the tag). Not
// parallel: store.OpenerInUse() is the process's, put back after. The one
// swap of the store's opener for a double in pages' tests (x4OnSQLite,
// writersOnSQLiteAs). inner: the store under the double opened last and
// still open.
func x4WrapStores(t *testing.T, skip string, wrap func(storage.Store) storage.Store) (inner func() storage.Store) {
	t.Helper()
	if writersSQLiteOpen == nil {
		t.Skip(skip)
	}
	before, sqliteOpen := store.OpenerInUse(), writersSQLiteOpen(t)
	var mu sync.Mutex
	var open []storage.Store
	closed := func(s storage.Store) {
		mu.Lock()
		defer mu.Unlock()
		open = slices.DeleteFunc(open, func(o storage.Store) bool { return o == s })
	}
	o := store.Opener{Caps: storage.Caps{History: true}}
	o.Open = func(db string, rules storage.NameRules, sync bool) (storage.Store, error) {
		s, err := sqliteOpen(db, rules, sync)
		if err != nil {
			return nil, err
		}
		mu.Lock()
		defer mu.Unlock()
		open = append(open, s)
		return x4Closing{Store: wrap(s), close: func() error {
			closed(s)
			return s.(interface{ Close() error }).Close()
		}}, nil
	}
	store.UseStore(&o)
	t.Cleanup(func() { store.UseStore(before) })
	return func() storage.Store {
		mu.Lock()
		defer mu.Unlock()
		if len(open) == 0 {
			t.Fatal("no store open")
		}
		return open[len(open)-1]
	}
}

// x5Failing: a store whose Stat and Read of the page *slug fail (a look
// that can't be told, never "not there"; its Stat alone where *slug is
// x5LookOnly before the page's name), and whose listings of pages
// (Names) skip the page *skip as one they couldn't read
// (storage.Skipped), while each is set.
type x5Failing struct {
	storage.Store
	slug, skip *string
}

// Stat: errX5Failing for *slug, else the store's.
func (f x5Failing) Stat(ctx context.Context, slug string) (storage.PageInfo, error) {
	if *f.slug != "" && path.Clean(slug) == strings.TrimPrefix(*f.slug, x5LookOnly) {
		return storage.PageInfo{}, errX5Failing
	}
	return f.Store.Stat(ctx, slug)
}

// Read: errX5Failing for *slug, else the store's.
func (f x5Failing) Read(ctx context.Context, slug string) (string, storage.Stamp, error) {
	if *f.slug != "" && path.Clean(slug) == *f.slug {
		return "", storage.Stamp{}, errX5Failing
	}
	return f.Store.Read(ctx, slug)
}

// Names: the store's, then *skip told skipped where it is set.
func (f x5Failing) Names(ctx context.Context, in storage.Scope, see func(string) bool) error {
	if err := f.Store.Names(ctx, in, see); err != nil || *f.skip == "" {
		return err
	}
	return &storage.Skipped{Entries: []string{*f.skip + ".md: can't be read (x5)"}, Pages: []string{*f.skip}}
}

// Close: the store's.
func (f x5Failing) Close() error { return f.Store.(io.Closer).Close() }

// x5Moves: on the SQLite store, each of rels moved to to(rel) in one
// version of user's with message (a Write from the old name, uploads
// too), landed by hand (storeLandByHand), as a hand that moves files and
// commits them does on git; the version's id.
func x5Moves(t testing.TB, cn *Pages, user, message string, rels []string, to func(string) string) string {
	t.Helper()
	writes := make([]storage.Write, 0, len(rels))
	for _, rel := range rels {
		writes = append(writes, storage.Write{Rel: to(rel), From: rel})
	}
	return storeLandByHand(t, cn, user, message, writes)
}

// errX3Failing: what x3Failing fails with.
var errX3Failing = errors.New("the store can't be read (x3)")

// x3FailingFiles: x3Failing's files.
type x3FailingFiles struct {
	storage.Files
	fail *string
}

func (f x3FailingFiles) Open(ctx context.Context, rel string) (storage.File, error) {
	if *f.fail == "Open "+rel {
		return nil, errX3Failing
	}
	return f.Files.Open(ctx, rel)
}

// x4Ask: the fault's answer to op on arg; nil without a fault.
func x4Ask(fault *x4Fault, op, arg string) error {
	if f := *fault; f != nil {
		return f(op, arg)
	}
	return nil
}

// x4At: arg of an "At" op.
func x4At(v storage.Version, rel string) string { return string(v) + ":" + rel }

// x4Closing: a wrapped store whose Close closes the store under it, once
// noted as closed (x4WrapStores).
type x4Closing struct {
	storage.Store
	close func() error
}

func (c x4Closing) Close() error { return c.close() }

// x4Files: a store's files whose answers *fault may fail.
type x4Files struct {
	storage.Files
	fault *x4Fault
}

func (f x4Files) Stat(ctx context.Context, rel string) (storage.FileInfo, error) {
	if err := x4Ask(f.fault, "Files.Stat", rel); err != nil {
		return storage.FileInfo{}, err
	}
	return f.Files.Stat(ctx, rel)
}

func (f x4Files) List(ctx context.Context, folder string) ([]storage.FileInfo, error) {
	if err := x4Ask(f.fault, "Files.List", folder); err != nil {
		return nil, err
	}
	return f.Files.List(ctx, folder)
}

func (f x4Files) Open(ctx context.Context, rel string) (storage.File, error) {
	if err := x4Ask(f.fault, "Files.Open", rel); err != nil {
		return nil, err
	}
	return f.Files.Open(ctx, rel)
}

// Entries: the store's; its error where the fault fails one of the
// scope's prefixes (the walk itself failing), an entry the fault fails
// skipped as the SQLite store skips a row it can't read (Skipped.Files,
// by its rel).
func (f x4Files) Entries(ctx context.Context, in storage.Scope, see func(storage.Entry) bool) error {
	for _, pre := range in.Prefixes() {
		if err := x4Ask(f.fault, "Files.Entries", pre); err != nil {
			return err
		}
	}
	var skipped storage.Skipped
	err := f.Files.Entries(ctx, in, func(e storage.Entry) bool {
		if err := x4Ask(f.fault, "Files.Entries", e.Rel); err != nil {
			skipped.Entries = append(skipped.Entries, fmt.Sprintf("%s: %v", e.Rel, err))
			skipped.Files = append(skipped.Files, e.Rel)
			return true
		}
		return see(e)
	})
	if err == nil && skipped.Entries != nil {
		return &skipped
	}
	return err
}

// Read: an error, never the text.
func (metaStampUnread) Read(context.Context, string) (string, storage.Stamp, error) {
	return "", storage.Stamp{}, errors.New("permission denied")
}
