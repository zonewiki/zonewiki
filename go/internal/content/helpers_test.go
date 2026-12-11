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
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/store"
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

// testContent gives the test a content of its own: a store of a fresh
// folder with these pages (slug → text; pages under secret/ are not for
// sharing) and the settings testWiki writes (NewIn), and the main space's
// first list written, as testWiki does. Of the store's hooks, a commit
// marks the task files as the wiki's does (NoteTaskCommit; news's
// mentions are the wiki's), and a change of the settings does access's
// and content's parts of the wiki's settingsTaken; a task written tells
// no one (Hooks.TaskWritten does nothing). When the test ends, what it
// still had running has ended, as Wiki.Settle waits for it.
func testContent(t testing.TB, pages map[string]string) *Content {
	t.Helper()
	var cn *Content
	cn, err := NewIn(t.TempDir(), pages, "noshare = #noshare, secret/\n",
		func(c store.Commit) {
			if c.Sha != "" {
				cn.NoteTaskCommit(c.Changed, c.Sha)
			}
		},
		func(old, s *people.Settings) {
			cn.EndGoneUsersGrants(old, s)
			cn.ForgetSettingsCaches()
		},
		Hooks{TaskWritten: func(TaskWrite) {}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleContent(cn) })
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
}

// configContent: a test content with this settings file, Zonewiki started
// on it, and a space's file for each group it names (WriteGroupSpaces).
func configContent(t *testing.T, text string) (*Content, string) {
	t.Helper()
	cn := testContent(t, nil)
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
	return cn, path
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
}

// importOpContent: a content with git and users: alice in the group dev,
// bob, and vera a viewer; its home page committed.
func importOpContent(t *testing.T) *Content {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
	}
	cn, _ := configContent(t, user("alice", "groups = dev\n")+user("bob", "")+user("vera", "role = viewer\n"))
	if err := os.WriteFile(filepath.Join(cn.Cfg.Data, "index.md"), []byte("# Home\n\nWelcome.\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	cn.Cfg.GitEnabled = true
	cn.GitSetup()
	return cn
}

func headSHA(t *testing.T, cn *Content) string {
	t.Helper()
	return strings.TrimSpace(cn.RunGit("rev-parse", "HEAD").Stdout)
}

// set changes a variable for one test.
func set[T any](t *testing.T, v *T, to T) {
	old := *v
	*v = to
	t.Cleanup(func() { *v = old })
}

// clock replaces now for a test.
func clock(t *testing.T, cn *Content, at time.Time) *time.Time {
	t.Helper()
	cur := at
	set(t, &cn.Clock, func() time.Time { return cur })
	return &cur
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
func mustList(t *testing.T, cn *Content, user, name string, private bool) string {
	t.Helper()
	ref, err := cn.CreateListOp(access.AsUser(user), name, private, false, "", "")
	if err != nil {
		t.Fatal(err)
	}
	return ref
}

// confirmOf: the yes to the question err asks of a move to the name to, as a
// door sends it back; fails where err asks nothing.
func confirmOf(t *testing.T, err error, to string) string {
	t.Helper()
	var ask *AskError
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
	var ask *AskError
	if !errors.As(err, &ask) {
		t.Fatalf("asked nothing: %v", err)
	}
	return ask.Digest()
}

// ownList: user's private list "own", made when it isn't there.
func ownList(t *testing.T, cn *Content, user string) string {
	t.Helper()
	if _, ok := cn.TaskLists(access.AsUser(user))["private/own"]; !ok {
		if _, err := cn.CreateListOp(access.AsUser(user), "own", true, false, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	return "private/own"
}

// teamList: the shared list "team", made when it isn't there.
func teamList(t *testing.T, cn *Content, user string) string {
	t.Helper()
	if _, ok := tasksyntax.ResolveList("team", cn.TaskLists(access.AsUser(user))); !ok {
		if _, err := cn.CreateListOp(access.AsUser(user), "team", false, false, "", ""); err != nil {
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
func newTestTask(t *testing.T, cn *Content, user, title string, private bool, more ...string) *access.Task {
	t.Helper()
	data := jsonobj.Obj{}
	data.Set("title", title)
	if private {
		data.Set("list", ownList(t, cn, user))
	} else if cn.InboxOwner(access.AsUser(user)) != "" && !slices.Contains(more, "list") {
		data.Set("list", teamList(t, cn, user))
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
// twin (@dev again, titled "Twin team"); spaces/nobody has no file. A page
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
	for _, f := range []string{"", "spaces/~/alice/", "spaces/dev/", "spaces/ops/", "spaces/far/", "spaces/owned/",
		"spaces/written/", "spaces/twin/", "spaces/nobody/"} {
		writeTestPage(t, cn, f+"x.md")
	}
	return cn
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
	var ask *AskError
	if errors.As(err, &ask) {
		return ask.Digest()
	}
	return ""
}

// placeLinks: a page linking to target in each of the places (a space's
// name, "~user" for a personal one, "" for the main space); returns their
// files by place.
func placeLinks(t *testing.T, cn *Content, target string, places ...string) map[string]string {
	t.Helper()
	files := map[string]string{}
	for _, f := range places {
		rel := "links.md"
		if f != "" {
			rel = place.AddressedFolder(f) + "/links.md"
		}
		files[f] = filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(files[f]), 0o777)
		if err := os.WriteFile(files[f], []byte("See [["+target+"]].\n"), 0o666); err != nil {
			t.Fatal(err)
		}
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
	cn := moveWiki(t)
	cn.Cfg.GitEnabled = true
	if err := cn.GitSetup(); err != nil {
		t.Fatal(err)
	}
	writeTestPage(t, cn, "y.md")
	files := placeLinks(t, cn, "x", places...)
	if err := cn.GitCommit("alice", "The links", cn.Cfg.Data); err != nil {
		t.Fatal(err)
	}
	return cn, files
}

// gitHook: the wiki's git hook name refuses a commit when script says so.
func gitHook(t *testing.T, cn *Content, name, script string) {
	t.Helper()
	hook := filepath.Join(cn.Cfg.Data, ".git", "hooks", name)
	_ = os.MkdirAll(filepath.Dir(hook), 0o777)
	if err := os.WriteFile(hook, []byte("#!/bin/sh\n"+script+"\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

// putFile writes data at rel in the wiki, its folders made.
func putFile(t *testing.T, cn *Content, rel string, data []byte) {
	t.Helper()
	path := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o666); err != nil {
		t.Fatal(err)
	}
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
	for _, l := range []struct{ name, space string }{{"board", ""}, {"later", ""}, {"devboard", "dev"}, {"beds", "garden"}, {"plots", "yard"}, {"all", "wide"}} {
		if _, err := cn.CreateListOp(access.AsUser("alice"), l.name, false, false, l.space, ""); err != nil {
			t.Fatal(err)
		}
	}
	ownList(t, cn, "alice")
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

// writeRegistry writes owner's lists.json as written by hand.
func writeRegistry(t *testing.T, cn *Content, owner access.Owner, text string) {
	t.Helper()
	if err := os.MkdirAll(cn.TaskFiles.Dir(owner), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cn.TaskFiles.ListsPath(owner), []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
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
// OldLayoutMove. Made as wikitest.OldLayout makes a wiki.
func oldLayout(t *testing.T) *Content {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn, _ := configContent(t, entriesUser("alice", "groups = dev, artemis\n")+entriesUser("bob", "")+entriesUser("carol", "role = admin\n")+
		entriesUser("vera", "role = viewer\ngroups = dev\n")+"[group artemis]\nwas = apollo\n")
	cn.Cfg.GitEnabled = true
	cn.GitSetup()
	at := func(rel string) string { return filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)) }
	commit := func(msg string, rels ...string) {
		t.Helper()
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
	for from, to := range map[string]string{"private/alice": place.UserFolder("alice"), "private/bob": place.UserFolder("bob"), "groups/dev": place.SpaceFolder("dev")} {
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

// newGeneralContent: listsContentOpsWiki (garden alice's and bob's, dev
// alice's, ops alice's and vera's, a viewer; frank in no space) in git,
// for a test of a new task that names its space's general before there
// is one.
func newGeneralContent(t *testing.T) *Content {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn := listsContentOpsWiki(t)
	cn.Cfg.GitEnabled = true
	if err := cn.GitSetup(); err != nil {
		t.Fatal(err)
	}
	return cn
}

// newGeneralTask: user's new task titled title in the list ref.
func newGeneralTask(cn *Content, user access.Asker, title, ref string) (*access.Task, error) {
	data := jsonobj.Obj{}
	data.Set("title", title)
	data.Set("list", ref)
	return cn.CreateTask(user, data, "Add task "+title)
}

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

// ownerHoldsOneTask: a hand-written file of one task (the wiki's
// oneTaskJSON, ownerholds_test.go).
const ownerHoldsOneTask = `[{"id":"t1","title":"Water","created_at":"2026-01-01T00:00:00Z"}]`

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

// taskWrittenContent: a content of alice, bob and carol, with alice's shared
// list team, whose hook Hooks.TaskWritten
// records what each task write tells it, in place of testContent's, which
// tells no one (the wiki's taskWrittenWiki, taskwritten_test.go).
func taskWrittenContent(t *testing.T) (*Content, *[]TaskWrite) {
	t.Helper()
	config := ""
	for _, name := range []string{"alice", "bob", "carol"} {
		config += "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n"
	}
	cn, _ := configContent(t, config)
	if _, err := cn.CreateListOp(access.AsUser("alice"), "team", false, false, "", ""); err != nil {
		t.Fatal(err)
	}
	var got []TaskWrite
	cn.Hooks.TaskWritten = func(w TaskWrite) { got = append(got, w) }
	return cn, &got
}

// watchFileContent: listsContentOpsWiki with garden listed (the wiki's
// askWiki, spaceask_test.go), its clock set; the clock, to move.
func watchFileContent(t *testing.T) (*Content, *time.Time) {
	t.Helper()
	cn := listsContentOpsWiki(t)
	writeSpace(t, cn, "garden", "title = The garden\nmembers = alice:owns, bob:writes\nlisted = yes\n")
	cn.Settings().ListedSpaces = true
	clock := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	set(t, &cn.Clock, func() time.Time { return clock })
	return cn, &clock
}

// brokenWatchFile writes user's watch file with text that doesn't read.
func brokenWatchFile(t *testing.T, cn *Content, user string) string {
	t.Helper()
	path := filepath.Join(cn.WatchDir(), user+".json")
	if err := os.MkdirAll(cn.WatchDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// taskRecordsByID: every task's record, by its id (the wiki's,
// taskrecords_test.go).
func taskRecordsByID(cn *Content) map[string]*TaskRecord {
	out := map[string]*TaskRecord{}
	for _, r := range cn.TaskRecords() {
		out[r.Task.ID] = r
	}
	return out
}

// spacesPastOldLayout (wikitest.OldLayout, copied with a *Content): a
// content with git and users (alice in dev and artemis, bob, carol an
// admin in neither, vera a viewer in dev; artemis went by apollo) whose
// history was written in the folders a user's and a group's pages were
// kept in before spaces/ (private/<user>/, groups/<group>/), then moved by
// one commit, as an upgrade moves them: private/alice/ to spaces/~/alice/,
// private/bob/ to spaces/~/bob/, groups/dev/ to spaces/dev/. What else was
// there stays on disk where it was (groups/apollo/, private/ghost/,
// groups/nobody/, Private/Alice/, private/alice.md, groups/x_y/), as a
// folder left by hand. Each commit's message names what it did ("Create
// private/alice/diary"); the move's is spacesPastOldLayoutMove.
func spacesPastOldLayout(t *testing.T) *Content {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
	}
	cn, _ := configContent(t, user("alice", "groups = dev, artemis\n")+user("bob", "")+user("carol", "role = admin\n")+
		user("vera", "role = viewer\ngroups = dev\n")+"[group artemis]\nwas = apollo\n")
	cn.Cfg.GitEnabled = true
	cn.GitSetup()
	at := func(rel string) string { return filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)) }
	commit := func(msg string, rels ...string) {
		t.Helper()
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
	for from, to := range map[string]string{"private/alice": place.UserFolder("alice"), "private/bob": place.UserFolder("bob"), "groups/dev": place.SpaceFolder("dev")} {
		if err := os.MkdirAll(filepath.Dir(at(to)), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(at(from), at(to)); err != nil {
			t.Fatal(err)
		}
		moved = append(moved, from, to)
	}
	commit(spacesPastOldLayoutMove, moved...)
	return cn
}

// spacesPastOldLayoutMove: the message of spacesPastOldLayout's commit
// that moves the folders (wikitest.OldLayoutMove).
const spacesPastOldLayoutMove = "Keep the users' and the groups' pages in spaces"

// trackedStateContent: a content with git whose .zone/config and .zone/secret_key
// git tracks, in a commit by hand as an early build made it, beside a page
// whose name begins with .zone and a file in .zonefoo/; uncommitted: an
// edit of index.md, and a page staged by hand.
func trackedStateContent(t *testing.T) *Content {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn := testContent(t, map[string]string{"index": "# Home\n", ".zone-notes": "# Notes\n"})
	cn.Cfg.GitEnabled = true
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
