package content

// The helpers content's own tests call: a content alone (testContent),
// made as the wiki's testWiki makes a wiki, but without one, and the
// wiki's test helpers its moved tests use (internal/wiki/helpers_test.go),
// copied with a *Content.

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/tasks"
	"zonewiki/internal/tasksyntax"
)

// TestMain: a change of the settings file is read at once (no wait of
// people.ReloadEvery since the last look), for every test, set once
// before any runs, as the wiki's tests do: a test that set it itself
// would race the tests running beside it.
func TestMain(m *testing.M) {
	people.ReloadEvery = 0
	os.Exit(m.Run())
}

// testContent gives the test a content of its own, kept in a repository
// per space (place.SpaceStores): a fresh folder made a wiki as a start
// makes a new one (StartFolder: main/ made and listed, the format file
// written, its stores read by its settings), the settings testWiki
// writes (NewIn; pages under main/secret/ are not for sharing), the main
// space's first list written, then these pages put in it by hand (wiki
// rel without .md → text: main/x, dev/x, ~/alice/home/x), as wikitest.New
// makes a wiki. A rel in no store's folder (a bare slug, spaces/…) fails
// the test at once, and a page whose store the settings never make fails
// it when it ends (storetest.PagesInStores). No git: storetest.GitOn turns
// it on. Of the store's hooks, a commit marks the task files as the
// wiki's does (NoteTaskCommit; news's mentions are the wiki's), and a
// change of the settings does access's and content's parts of the wiki's
// settingsTaken; a task written tells no one (Hooks.TaskWritten does
// nothing). When the test ends, what it still had running has ended, as
// Wiki.Settle waits for it.
func testContent(t testing.TB, pages map[string]string) *Content {
	t.Helper()
	for rel := range pages {
		if _, _, ok := place.StoreOf(place.SpaceStores, rel); !ok {
			t.Fatalf("the test's page %q is in no space's store: name the page's space (main/%s, dev/…, ~/alice/home/…)", rel, rel)
		}
	}
	cn := contentIn(t, nil, true)
	storetest.PagesInStores(t, cn.Store, pages)
	for rel, text := range pages {
		p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)+".md")
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	return cn
}

// oneStoreContent: a content of the layout before a repository per space
// (place.OneStore, no format file), for the helpers whose subject is that
// layout (oldLayout): pages by their slug, secret/ not for sharing.
func oneStoreContent(t testing.TB, pages map[string]string) *Content {
	t.Helper()
	return contentIn(t, pages, false)
}

// contentIn: testContent's and oneStoreContent's content of a fresh
// folder with these pages (slug → text, put in by NewIn), made a new wiki
// of a repository per space as a start makes it where spaced
// (StartFolder), else left on one store; with the main space's first list.
func contentIn(t testing.TB, pages map[string]string, spaced bool) *Content {
	t.Helper()
	noshare := "noshare = #noshare, secret/\n"
	if spaced { // the main space's secret/, where rule 3 puts a test's secret pages
		noshare = "noshare = #noshare, main/secret/\n"
	}
	var cn *Content
	cn, err := NewIn(t.TempDir(), pages, noshare,
		func(c store.Commit) {
			if c.Sha.ID != "" {
				cn.NoteTaskCommit(c.Changed, c.Sha)
			}
		},
		func() { cn.ForgetSettingsCaches() },
		func(old, s *people.Settings) {
			cn.EndGoneUsersGrants(old, s)
		},
		tasks.Hooks{TaskWritten: func(tasks.TaskWrite) {}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleContent(cn) })
	if spaced {
		if err := cn.StartFolder(cn.Settings()); err != nil {
			t.Fatal(err)
		}
	}
	if err := cn.WriteMainSpace(""); err != nil {
		t.Fatal(err)
	}
	return cn
}

// settleContent: what the content still has running ended, as Wiki.Settle
// waits for it: a pack a commit started (waited for up to ten seconds), a
// change of the settings waiting for the requests running, and the mark
// that follows a commit of task files not written (EndTasksMark).
func settleContent(cn *Content) {
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		cn.Packing.Lock()
		running := cn.Packing.Running
		cn.Packing.Unlock()
		if !running || time.Now().After(end) {
			break
		}
	}
	cn.Draining.Wait()
	cn.EndTasksMark()
}

func withUsers(t *testing.T, cn *Content, names ...string) {
	t.Helper()
	cn.Settings().Users = map[string]*people.User{}
	for _, n := range names {
		cn.Settings().Users[n] = &people.User{Name: n}
	}
	if _, err := cn.StartStores(cn.Settings()); err != nil { // each user's own space a store
		t.Fatal(err)
	}
}

// withGroups: users as "name" or "name:group,group", and the groups made of
// groups (group → what it includes), as a settings file would give them;
// each group's folder its people's, as a space's file of @<group>:writes
// makes it (WriteGroupSpaces).
func withGroups(t *testing.T, cn *Content, includes map[string][]string, users ...string) {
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
	if _, err := cn.StartStores(cn.Settings()); err != nil { // a user's own space, which no space's file makes
		t.Fatal(err)
	}
}

// configContent: a test content with this settings file, Zonewiki started
// on it, and a space's file for each group it names (WriteGroupSpaces).
func configContent(t *testing.T, text string) (*Content, string) {
	t.Helper()
	cn := testContent(t, nil)
	return cn, configTake(t, cn, text)
}

// configTake: configContent's settings, text, written into cn and taken;
// the settings file's path.
func configTake(t *testing.T, cn *Content, text string) string {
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
	if _, err := cn.StartStores(s); err != nil { // its stores read by it
		t.Fatal(err)
	}
	return path
}

func writeTestPage(t *testing.T, cn *Content, rel string) {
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

// importOpContent: a content with git and users: alice in the group dev,
// bob, and vera a viewer; its home page (main/index) committed.
func importOpContent(t *testing.T) *Content {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
	}
	cn, _ := configContent(t, user("alice", "groups = dev\n")+user("bob", "")+user("vera", "role = viewer\n"))
	home := "# Home\n\nWelcome.\n"
	if store.OpenerInUse() != nil { // no main/ on disk: the home landed in the store
		storetest.GitOn(t, cn.Store)
		storeByHand(t, cn, "main/index.md", &home)
		return cn
	}
	if err := os.WriteFile(filepath.Join(cn.Cfg.Data, "main", "index.md"), []byte(home), 0o666); err != nil {
		t.Fatal(err)
	}
	storetest.GitOn(t, cn.Store)
	return cn
}

// headSHA: the commit the main space's repository is at
// (storetest.HeadSHA); another space's is storetest.HeadSHA's with its key.
func headSHA(t *testing.T, cn *Content) string {
	t.Helper()
	return storetest.HeadSHA(t, cn.Store, "main")
}

// set changes a variable for one test.
func set[T any](t *testing.T, v *T, to T) {
	old := *v
	*v = to
	t.Cleanup(func() { *v = old })
}

// openByID: the open tasks user sees, by id.
func openByID(cn *Content, user string) map[string]*access.Task {
	out := map[string]*access.Task{}
	for _, t := range cn.TaskFiles.Open(access.AsUser(user)) {
		out[t.ID] = t
	}
	return out
}

// mustList makes a list, unpinned (as an assistant's create_task_list does).
func mustList(t *testing.T, ph shared.PagesHeld, cn *Content, user, name string, private bool) string {
	t.Helper()
	ref, err := cn.CreateListOp(ph, access.AsUser(user), name, private, false, "", "")
	if err != nil {
		t.Fatal(err)
	}
	return ref
}

// confirmOf: the yes to the question err asks of a move to the name to, as a
// door sends it back; fails where err asks nothing.
func confirmOf(t *testing.T, err error, to string) string {
	t.Helper()
	var ask *shared.AskError
	if !errors.As(err, &ask) {
		t.Fatalf("asked nothing: %v", err)
	}
	return ask.Confirm(to)
}

// askDigest: the digest of the question err asks (an AskError: a move to
// another space), as an operation is given its yes; fails where err asks
// nothing.
func askDigest(t *testing.T, err error) string {
	t.Helper()
	var ask *shared.AskError
	if !errors.As(err, &ask) {
		t.Fatalf("asked nothing: %v", err)
	}
	return ask.Digest()
}

// ownList: user's private list "own", made when it isn't there.
func ownList(t *testing.T, ph shared.PagesHeld, cn *Content, user string) string {
	t.Helper()
	if _, ok := cn.TaskLists(access.AsUser(user))["private/own"]; !ok {
		if _, err := cn.CreateListOp(ph, access.AsUser(user), "own", true, false, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	return "private/own"
}

// teamList: the shared list "team", made when it isn't there.
func teamList(t *testing.T, ph shared.PagesHeld, cn *Content, user string) string {
	t.Helper()
	if _, ok := tasksyntax.ResolveList("team", cn.TaskLists(access.AsUser(user))); !ok {
		if _, err := cn.CreateListOp(ph, access.AsUser(user), "team", false, false, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	return "team"
}

// newTestTask creates a task as user through the API's path; private asks
// for it to be theirs alone: in their private list "own". With users a
// shared task is always in a list: one that isn't private and names none
// (more: "list") is in the shared list "team"; pass "list", "" for the
// user's Inbox. Without users it is in no list.
func newTestTask(t *testing.T, ph shared.PagesHeld, cn *Content, user, title string, private bool, more ...string) *access.Task {
	t.Helper()
	data := jsonobj.Obj{}
	data.Set("title", title)
	if private {
		data.Set("list", ownList(t, ph, cn, user))
	} else if !cn.InboxOwner(access.AsUser(user)).Shared() && !slices.Contains(more, "list") {
		data.Set("list", teamList(t, ph, cn, user))
	}
	for i := 0; i+1 < len(more); i += 2 {
		data.Set(more[i], more[i+1])
	}
	task, err := cn.CreateTask(access.AsUser(user), data, commitwords.TaskCreated.Say())
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func fileText(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(b)
}

// must: v, where err is nil; a panic, failing the test, otherwise.
func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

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

// The helpers of the wiki's other test files (moves_test.go, moveuploads_test.go,
// spacefile_test.go, spacemoves_test.go, tasklists_test.go,
// wikitest) the moved tests call, copied with a *Content.

// moveWiki: alice in dev and ops, carol in dev, bob in ops and far, erin
// in none, dana an admin in none, vera a viewer in dev; the spaces dev
// (@dev), ops (@ops: overlapping dev), far (@far: disjoint from dev),
// owned (alice:owns, no one else), written (alice:writes, carol:owns),
// twin (@dev again, titled "Twin team"); nobody/ has no file. A page
// x in each, and one in alice's personal space and in the main space.
func moveWiki(t *testing.T) *Content {
	t.Helper()
	cn := testContent(t, nil)
	withGroups(t, cn, nil, "alice:dev,ops", "carol:dev", "bob:ops,far", "erin", "dana", "vera:dev")
	cn.Settings().Users["dana"].Role = people.RoleAdmin
	cn.Settings().Users["vera"].Role = people.RoleViewer
	writeSpace(t, cn, "owned", "members = alice:owns\n")
	writeSpace(t, cn, "written", "members = alice:writes, carol:owns\n")
	writeSpace(t, cn, "twin", "title = Twin team\nmembers = @dev:owns\n")
	for _, f := range []string{"main/", "~/alice/home/", "dev/", "ops/", "far/", "owned/",
		"written/", "twin/", "nobody/"} {
		writeTestPage(t, cn, f+"x.md")
	}
	if _, err := cn.StartStores(cn.Settings()); err != nil { // the spaces' folders just made, each its store
		t.Fatal(err)
	}
	return cn
}

// appendYesTo: the door's yes to what appending the note to the page
// target under heading asks of user now (a move of the note to another
// space: AskError.Digest; "" where it asks none).
func appendYesTo(cn *Content, user access.Asker, note, target, heading string) string {
	return digestOf(cn.CheckAppend(user, note, target, heading, ""))
}

// yesTo: the door's yes to what moving the page slug to newSlug asks of
// user now (AskError.Digest; "" where it asks none).
func yesTo(cn *Content, user access.Asker, slug, newSlug string) string {
	_, _, err := cn.CheckRename(user, slug, newSlug, "")
	return digestOf(err)
}

// folderYes: the same of moving folder to newFolder.
func folderYes(cn *Content, user access.Asker, folder, newFolder string) string {
	_, err := cn.CheckFolderMove(user, folder, newFolder, "")
	return digestOf(err)
}
func digestOf(err error) string {
	var ask *shared.AskError
	if errors.As(err, &ask) {
		return ask.Digest()
	}
	return ""
}

// placeLinks: a page linking to target (a link from the top, "/main/x",
// reaches across spaces) in each of the places (a space's name, "~user"
// for a personal one, "" for the main space), the stores read again;
// returns their files by place.
func placeLinks(t *testing.T, cn *Content, target string, places ...string) map[string]string {
	t.Helper()
	files := map[string]string{}
	for _, f := range places {
		rel := "main/links.md"
		if f != "" {
			rel = layouttest.Addressed(f) + "/links.md"
		}
		files[f] = filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
		storeByHand(t, cn, rel, storeText("See [["+target+"]].\n"))
	}
	if _, err := cn.StartStores(cn.Settings()); err != nil { // a personal space's folder just made, its store
		t.Fatal(err)
	}
	return files
}

// gitMoveWiki: moveWiki with git, a page y beside x, and a link to x on a
// page of each of places (placeLinks), all committed; returns the pages'
// files by place.
func gitMoveWiki(t *testing.T, places ...string) (*Content, map[string]string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn := movesWiki(t)
	if store.OpenerInUse() != nil {
		cn.Cfg.Caps.History = true
		texts := map[string]string{"main/y.md": "# P\n"}
		files := map[string]string{}
		for f, path := range placeLinks(t, cn, "/main/x", places...) {
			files[f] = path
			texts[storeRel(cn, path)] = "See [[/main/x]].\n"
		}
		storeLand(t, cn, "alice", "The links", texts)
		return cn, files
	}
	storetest.GitOn(t, cn.Store)
	writeTestPage(t, cn, "main/y.md")
	files := placeLinks(t, cn, "/main/x", places...)
	paths := []string{filepath.Join(cn.Cfg.Data, "main", "y.md")} // and moveWiki's pages, committed by GitOn
	for _, p := range files {
		paths = append(paths, p)
	}
	for _, p := range paths { // a commit per page: each place is its space's repository
		if err := storeCommit(t, cn, "alice", "The links", p); err != nil {
			t.Fatal(err)
		}
	}
	return cn, files
}

// putFile writes data at rel in the wiki, its folders made (by hand in
// the store too, where it isn't git: storeMirror).
func putFile(t *testing.T, cn *Content, rel string, data []byte) {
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

// spacesWiki: membersWiki (alice in dev and ops, so in product; bob in
// design, so in product; carol in dev, disabled; dana an admin in no
// group; vera a viewer in ops), with erin, who waits for approval and is in
// dev, and frank, an editor in no group; each group's space as the
// fixtures write it (@<group>:writes).
func spacesWiki(t *testing.T) *Content {
	t.Helper()
	cn := membersWiki(t)
	s := cn.Settings()
	s.Users["erin"] = &people.User{Name: "erin", Groups: []string{"dev"}, Disabled: true, Pending: true}
	s.Users["frank"] = &people.User{Name: "frank"}
	s.JoinGroups()
	return cn
}

// writeSpace: the space name's file is text, written past Zonewiki and
// taken up as a running Zonewiki takes it up between requests.
func writeSpace(t *testing.T, cn *Content, name, text string) {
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

// writePages: pages "# P" at these slugs.
func writePages(t *testing.T, cn *Content, slugs ...string) {
	t.Helper()
	for _, s := range slugs {
		writeTestPage(t, cn, s+".md")
	}
}

// taskMoveWiki: alice (in dev), bob and carol, editors, and vera, a viewer;
// the spaces garden (alice owns it, bob writes), yard (alice and carol
// write) and wide (everyone writes); a list in each, board and later in
// the main space, devboard in dev, and alice's private own.
func taskMoveWiki(t *testing.T) *Content {
	t.Helper()
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
	}
	cn, _ := configContent(t, user("alice", "groups = dev\n")+user("bob", "")+user("carol", "")+user("vera", "role = viewer\n"))
	writeSpace(t, cn, "garden", "members = alice:owns, bob:writes\n")
	writeSpace(t, cn, "yard", "members = alice:writes, carol:writes\n")
	writeSpace(t, cn, "wide", "members = everyone:writes\n")
	cn.WithPagesLocked(func(ph shared.PagesHeld) {
		for _, l := range []struct{ name, space string }{{"board", ""}, {"later", ""}, {"devboard", "dev"}, {"beds", "garden"}, {"plots", "yard"}, {"commons", "wide"}} {
			if _, err := cn.CreateListOp(ph, access.AsUser("alice"), l.name, false, false, l.space, ""); err != nil {
				t.Fatal(err)
			}
		}
		ownList(t, ph, cn, "alice")
	})
	return cn
}

// moveTask: the task id moved to the list to by user, with confirm ("":
// none); the error the write answers.
func moveTask(cn *Content, user, id, to, confirm string) error {
	data := jsonobj.Obj{}
	data.Set("list", to)
	if confirm != "" {
		data.Set("confirm", confirm)
	}
	_, err := cn.UpdateTask(access.AsUser(user), id, data, "")
	return err
}

// entriesUser: a user's section of a settings file, with more lines.
func entriesUser(name, more string) string {
	return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
}

// oldLayout: a content with git and users (alice in dev and artemis, bob,
// carol an admin in neither, vera a viewer in dev; artemis went by apollo)
// whose history was written in the folders a user's and a group's pages
// were kept in before spaces/ (private/<user>/, groups/<group>/), then
// moved by one commit, as an upgrade moves them: private/alice/ to
// spaces/~/alice/, private/bob/ to spaces/~/bob/, groups/dev/ to spaces/dev/.
// What else was there stays on disk where it was (groups/apollo/,
// private/ghost/, groups/nobody/, Private/Alice/, private/alice.md,
// groups/x_y/), as a folder left by hand. Each commit's message names what
// it did ("Create private/alice/diary"); the move's is wikitest's
// OldLayoutMove. Made as wikitest.OldLayout makes a wiki: on one store.
func oldLayout(t *testing.T) *Content {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn := oneStoreContent(t, nil) // its subject is the layout before a repository per space
	configTake(t, cn, entriesUser("alice", "groups = dev, artemis\n")+entriesUser("bob", "")+entriesUser("carol", "role = admin\n")+
		entriesUser("vera", "role = viewer\ngroups = dev\n")+"[group artemis]\nwas = apollo\n")
	cn.Cfg.Caps.History = true
	cn.GitSetup()
	at := func(rel string) string { return filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)) }
	landed := map[string]bool{} // on the SQLite store: the rels landed there
	commit := func(msg string, rels ...string) {
		t.Helper()
		if store.OpenerInUse() != nil {
			x3OldLayoutLand(t, cn, msg, landed, rels...)
			return
		}
		var paths []string
		for _, rel := range rels {
			paths = append(paths, at(rel))
		}
		if _, err := cn.Land(store.Landing{User: "alice", Message: msg, Paths: paths}); err != nil {
			t.Fatal(err)
		}
	}
	write := func(rel, text, msg string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(at(rel)), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(at(rel), []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
		commit(msg, rel)
	}
	move := func(from, to, msg string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(at(to)), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(at(from), at(to)); err != nil {
			t.Fatal(err)
		}
		commit(msg, from, to)
	}
	remove := func(rel, msg string) {
		t.Helper()
		if err := os.Remove(at(rel)); err != nil {
			t.Fatal(err)
		}
		commit(msg, rel)
	}
	long := "\n\nlong enough a text to be found again\nline\nline\n"
	write("private/alice/diary.md", "# Diary\n\nfirst\n", "Create private/alice/diary")
	write("private/alice/diary.md", "# Diary\n\nfirst\nsecond\n", "Update private/alice/diary")
	write("private/alice/old.md", "# Old\n\nher old words\n", "Create private/alice/old")
	remove("private/alice/old.md", "Delete private/alice/old")
	write("private/bob/b.md", "# B\n", "Create private/bob/b")
	write("groups/dev/plan.md", "# Plan\n\none\n", "Create groups/dev/plan")
	write("groups/dev/plan.md", "# Plan\n\none\ntwo\n", "Update groups/dev/plan")
	write("groups/dev/gone.md", "# Gone\n", "Create groups/dev/gone")
	remove("groups/dev/gone.md", "Delete groups/dev/gone")
	write("groups/apollo/a.md", "# A\n", "Create groups/apollo/a")
	write("private/ghost/g.md", "# G\n", "Create private/ghost/g")
	write("groups/nobody/n.md", "# N\n", "Create groups/nobody/n")
	write("Private/Alice/caps.md", "# Caps\n", "Create Private/Alice/caps")
	write("private/alice.md", "# Alice\n", "Create private/alice")
	write("groups/x_y/z.md", "# Z\n", "Create groups/x_y/z")
	write("notes/shared.md", "# Shared\n", "Create notes/shared")
	write("private/alice/moved.md", "# Moved"+long, "Create private/alice/moved")
	move("private/alice/moved.md", "notes/moved.md", "Rename private/alice/moved to notes/moved")
	write("groups/dev/out.md", "# Out"+long, "Create groups/dev/out")
	move("groups/dev/out.md", "notes/out.md", "Rename groups/dev/out to notes/out")
	// The upgrade: the folders moved whole, in one commit.
	var moved []string
	for from, to := range map[string]string{"private/alice": place.OneStore.UserFolder("alice"), "private/bob": place.OneStore.UserFolder("bob"), "groups/dev": place.OneStore.SpaceFolder("dev")} {
		if err := os.MkdirAll(filepath.Dir(at(to)), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(at(from), at(to)); err != nil {
			t.Fatal(err)
		}
		moved = append(moved, from, to)
	}
	commit("Keep the users' and the groups' pages in spaces", moved...)
	return cn
}

// The helpers of the wiki's tasks_newgeneral_test.go its moved tests call,
// copied with a *Content.

// whileTasksHeld (the wiki's spaceops_test.go), copied with a *Content.

// whileTasksHeld: op run while the task files' lock is held, and the
// garden's list changed to members meanwhile, as a member list changes,
// taking no lock a write holds; then the lock let go: op's error. op asks
// who writes under that lock, so it answers by the list changed.
func whileTasksHeld(t *testing.T, cn *Content, members string, op func() error) error {
	t.Helper()
	cn.TaskFiles.Lock()
	done := make(chan error, 1)
	go func() { done <- op() }()
	time.Sleep(100 * time.Millisecond) // op is past what it asks before the lock
	writeSpace(t, cn, "garden", members)
	cn.TaskFiles.Unlock()
	return <-done
}

// viewBackWait: what ch gives within a while, or the test fails on what
// (the wiki's, viewback_test.go).
func viewBackWait[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(10 * time.Second):
		t.Fatalf("%s: still waiting after 10s", what)
		panic("unreached")
	}
}

// trackedStateContent: a content with git whose .zone/config and .zone/secret_key
// git tracks, in a commit by hand as an early build made it, beside a page
// whose name begins with .zone and a file in .zonefoo/; uncommitted: an
// edit of index.md, and a page staged by hand.
func trackedStateContent(t *testing.T) *Content {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	// One repository at the top, as the early build had it: the layout
	// before a repository per space.
	cn := oneStoreContent(t, map[string]string{"index": "# Home\n", ".zone-notes": "# Notes\n"})
	cn.Cfg.Caps.History = true
	if err := cn.GitSetup(); err != nil {
		t.Fatal(err)
	}
	history.ExcludeState(cn.Cfg.Data)
	for rel, text := range map[string]string{".zone/config": "[user alice]\npassword = hash\n", ".zone/secret_key": "key", ".zonefoo/x.md": "# X\n"} {
		pastContentWriteRel(t, cn, rel, text)
	}
	moveGitIn(t, cn, "add", "-f", ".zone/config", ".zone/secret_key", ".zonefoo/x.md", ".zone-notes.md")
	moveGitIn(t, cn, "commit", "-q", "-m", "Save settings")
	pastContentWriteRel(t, cn, ".zone/config", "[user alice]\npassword = newer\n") // the file as it is now: modified
	pastContentWriteRel(t, cn, "index.md", "# Home\n\nedited\n")
	pastContentWriteRel(t, cn, "staged.md", "# Staged\n")
	moveGitIn(t, cn, "add", "staged.md")
	return cn
}
