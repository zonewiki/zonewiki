package spaces

// The helpers spaces' own tests call: spaces over a content and news of
// their own (testSpaces), made as NewWiki makes a wiki's, but without
// one, and copies of the wiki's test helpers those tests use, each with a
// *spacesTestWiki. Named spaces…, so none meets a name of another
// package's tests; TestSpacesHelpersAreTheWikis (go/twins_guard_test.go)
// holds each copy to its twin among the wiki's tests.

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/content"
	"zonewiki/internal/history"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/news"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
	taskspkg "zonewiki/internal/tasks"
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

// spacesTestWiki: a content, the news on it and the spaces on both, side
// by side, embedded, so that a test reaches all three as wk.X, as the
// layers' own code does (a wiki spells each layer, wk.Spaces.X). No Search: spaces' tests call none of its methods.
type spacesTestWiki struct {
	*content.Content
	*news.News
	*Spaces
}

// testSpaces gives the test spaces of their own, as testWiki gives it a
// wiki: a fresh folder with these pages (slug → text; pages under secret/
// are not for sharing), the settings testWiki writes, the main space's
// first list written, and each store a listed repository with history on
// (storetest.GitOn). Its hooks are NewWiki's, bound to the news and the spaces once
// they are made (both need the content, the content its hooks): a commit
// marks the task files (NoteTaskCommit) and tells who its pages name anew
// (TellCommit); a swap of the settings forgets content's caches, as the
// wiki's settingsSwapped (ForgetSettingsCaches); a change of the settings
// is the wiki's settingsTaken (EndGoneUsersGrants, EndFormerAdminsLinks,
// SeedMineTabs, KickDigests); a task written is news's (TaskWritten). When the test
// ends, what it still had running has ended, as Wiki.Settle waits for it.
func testSpaces(t testing.TB, pages map[string]string) *spacesTestWiki {
	t.Helper()
	var sps *Spaces
	var nw *news.News
	var cn *content.Content
	for rel := range pages {
		if _, _, ok := place.StoreOf(place.SpaceStores, rel); !ok {
			t.Fatalf("the test's page %q is in no space's store: name the page's space", rel)
		}
	}
	cn, err := content.NewIn(t.TempDir(), nil, "noshare = #noshare, main/secret/\n",
		func(c store.Commit) {
			if c.Sha.ID != "" {
				cn.Tasks.NoteTaskCommit(c.Changed, c.Sha)
			}
			nw.TellCommit(c)
		},
		func() { cn.Pages.ForgetSettingsCaches() },
		func(old, s *people.Settings) {
			_ = cn.Access.EndGoneUsersGrants(old, s)
			_ = sps.EndFormerAdminsLinks(old, s)
			cn.Tasks.SeedMineTabs()
			nw.KickDigests()
		},
		taskspkg.Hooks{TaskWritten: func(w taskspkg.TaskWrite) { nw.TaskWritten(w) }})
	if err != nil {
		t.Fatal(err)
	}
	nw = news.New(cn)
	sps = New(cn, nw)
	t.Cleanup(func() { settleSpaces(cn) })
	if err := cn.StartFolder(cn.Settings()); err != nil {
		t.Fatal(err)
	}
	if err := cn.WriteMainSpace(""); err != nil {
		t.Fatal(err)
	}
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
	storetest.GitOn(t, cn.Store)
	return &spacesTestWiki{Content: cn, News: nw, Spaces: sps}
}

// settleSpaces: what the content still has running ended, as Wiki.Settle
// waits for it: a pack a commit started (waited for up to ten seconds), a
// change of the settings waiting for the requests running, and the mark
// that follows a commit of task files not written (EndTasksMark).
func settleSpaces(cn *content.Content) {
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

func spacesWithUsers(t *testing.T, wk *spacesTestWiki, names ...string) {
	t.Helper()
	s := wk.Store.Settings()
	s.Users = map[string]*people.User{}
	for _, n := range names {
		s.Users[n] = &people.User{Name: n, Role: people.RoleEditor}
	}
	if _, err := wk.Store.StartStores(s); err != nil {
		t.Fatal(err)
	}
}

// spacesConfig: test spaces with this settings file, Zonewiki started on
// it, and a space's file for each group it names (WriteGroupSpaces), as
// the wiki's configWiki.
func spacesConfig(t *testing.T, text string) (*spacesTestWiki, string) {
	t.Helper()
	return spacesConfigOn(t, testSpaces(t, nil), text)
}

func spacesMustParse(t *testing.T, text string) *settingsfile.File {
	t.Helper()
	f, err := people.ParseConfig(text)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func spacesWriteTestPage(t *testing.T, wk *spacesTestWiki, rel string) {
	t.Helper()
	spacesByHand(t, wk, rel, "# P\n")
}

// spacesImportOpWiki: test spaces with git and users: alice in the group
// dev, bob, and vera a viewer; its home page committed.
func spacesImportOpWiki(t *testing.T) *spacesTestWiki {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
	}
	wk, _ := spacesConfig(t, user("alice", "groups = dev\n")+user("bob", "")+user("vera", "role = viewer\n"))
	spacesPathByHand(t, wk, filepath.Join(wk.Cfg.Data, "main/index.md"), "# Home\n\nWelcome.\n", 0o666)
	storetest.GitOn(t, wk.Store)
	return wk
}

// spacesSet changes a variable for one test.
func spacesSet[T any](t *testing.T, v *T, to T) {
	old := *v
	*v = to
	t.Cleanup(func() { *v = old })
}

// spacesClock replaces now for a test.
func spacesClock(t *testing.T, wk *spacesTestWiki, at time.Time) *time.Time {
	t.Helper()
	cur := at
	spacesSet(t, &wk.Store.Clock, func() time.Time { return cur })
	return &cur
}

// spacesOpenByID: the open tasks user sees, by id.
func spacesOpenByID(wk *spacesTestWiki, user string) map[string]*access.Task {
	out := map[string]*access.Task{}
	for _, t := range wk.Access.TaskFiles.Open(access.AsUser(user)) {
		out[t.ID] = t
	}
	return out
}

// spacesMustList makes a list, unpinned (as an assistant's
// create_task_list does).
func spacesMustList(ph shared.PagesHeld, t *testing.T, wk *spacesTestWiki, user, name string, private bool) string {
	t.Helper()
	ref, err := wk.Tasks.CreateListOp(ph, access.AsUser(user), name, private, false, "", "")
	if err != nil {
		t.Fatal(err)
	}
	return ref
}

// spacesAskDigest: the digest of the question err asks (an AskError: a
// move to another space), as an operation is given its yes; fails where
// err asks nothing.
func spacesAskDigest(t *testing.T, err error) string {
	t.Helper()
	var ask *shared.AskError
	if !errors.As(err, &ask) {
		t.Fatalf("asked nothing: %v", err)
	}
	return ask.Digest()
}

func spacesRefusedWith(err error, kind refusal.Refusal) bool {
	rf, ok := refusal.RefusalOf(err)
	return ok && rf.Kind == kind
}

// spacesOwnList: user's private list "own", made when it isn't there.
func spacesOwnList(ph shared.PagesHeld, t *testing.T, wk *spacesTestWiki, user string) string {
	t.Helper()
	if _, ok := wk.Tasks.TaskLists(access.AsUser(user))["private/own"]; !ok {
		if _, err := wk.Tasks.CreateListOp(ph, access.AsUser(user), "own", true, false, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	return "private/own"
}

// spacesTeamList: the shared list "team", made when it isn't there.
func spacesTeamList(ph shared.PagesHeld, t *testing.T, wk *spacesTestWiki, user string) string {
	t.Helper()
	if _, ok := tasksyntax.ResolveList("team", wk.Tasks.TaskLists(access.AsUser(user))); !ok {
		if _, err := wk.Tasks.CreateListOp(ph, access.AsUser(user), "team", false, false, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	return "team"
}

// spacesNewTestTask creates a task as user through the API's path, as the
// wiki's newTestTask: private in their list "own"; a shared one, with
// users, in the shared list "team" unless more names "list".
func spacesNewTestTask(ph shared.PagesHeld, t *testing.T, wk *spacesTestWiki, user, title string, private bool, more ...string) *access.Task {
	t.Helper()
	data := jsonobj.Obj{}
	data.Set("title", title)
	if private {
		data.Set("list", spacesOwnList(ph, t, wk, user))
	} else if !wk.Tasks.InboxOwner(access.AsUser(user)).Shared() && !slices.Contains(more, "list") {
		data.Set("list", spacesTeamList(ph, t, wk, user))
	}
	for i := 0; i+1 < len(more); i += 2 {
		data.Set(more[i], more[i+1])
	}
	task, err := wk.Tasks.CreateTask(access.AsUser(user), data, commitwords.TaskCreated.Say())
	if err != nil {
		t.Fatal(err)
	}
	return task
}

// spacesMust: v, where err is nil; a panic, failing the test, otherwise.
func spacesMust[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// spacesFailingGit: from here to the test's end git exits 1, saying
// nothing on its standard output, when one of its arguments is sub, and
// is itself otherwise ("": it always fails). It changes PATH: no
// t.Parallel().
func spacesFailingGit(t *testing.T, sub string) {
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

// testSpaces's hooks are NewWiki's, each doing its part: one left out of
// testSpaces fails its part here. A commit of task files moves the task
// files' mark to it (NoteTaskCommit), and a commit of a page that names
// someone anew tells them (TellCommit); a change of the settings ends a
// gone user's connections (EndGoneUsersGrants), forgets the pages'
// noshare tags (ForgetSettingsCaches), ends the links of an admin no
// longer one (EndFormerAdminsLinks) and kicks the morning's mail
// (KickDigests); a task given to someone tells them (TaskWritten). Not in
// parallel: it shortens tasks.TaskMarkDelay, which every commit reads.
func TestTestSpacesHasNewWikisHooks(t *testing.T) {
	spacesSet(t, &taskspkg.TaskMarkDelay, 10*time.Millisecond)
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\nemail = " + name + "@example.org\n" + more
	}
	t.Run("commit", func(t *testing.T) {
		if _, err := exec.LookPath("git"); err != nil {
			t.Skip("no git")
		}
		wk, _ := spacesConfig(t, user("alice", "")+user("bob", ""))
		storetest.GitOn(t, wk.Store)
		wk.WithPagesLocked(func(ph shared.PagesHeld) { spacesNewTestTask(ph, t, wk, "alice", "Milk", false) })
		marked := func() bool { // the mark names main's newest commit, where the tasks are
			mark, err := os.ReadFile(wk.TasksCheckedPath())
			return err == nil && strings.Contains(string(mark), "head="+storetest.HeadSHA(t, wk.Store, "main"))
		}
		wk.SetUpTasks() // the mark, at the commit the repository is at
		if !marked() {
			t.Fatal("the task files aren't checked after a start")
		}
		wk.WithPagesLocked(func(ph shared.PagesHeld) { spacesNewTestTask(ph, t, wk, "alice", "Eggs", false) })
		for end := time.Now().Add(5 * time.Second); !marked() && time.Now().Before(end); {
			time.Sleep(10 * time.Millisecond)
		}
		if !marked() {
			t.Error("the mark didn't follow Zonewiki's own commit of a task file")
		}
		page := filepath.Join(wk.Cfg.Data, "main/plan.md")
		if err := os.MkdirAll(filepath.Dir(page), 0o777); err != nil { // none on disk where the SQLite store keeps main's pages
			t.Fatal(err)
		}
		if err := os.WriteFile(page, []byte("# Plan\n\nAsk @alice.\n"), 0o666); err != nil {
			t.Fatal(err)
		}
		if err := spacesCommitAs(t, wk, "bob", "Save plan", page); err != nil {
			t.Fatal(err)
		}
		if m := wk.WatchesOf("alice").Mentions; m["main/plan"].By != "bob" {
			t.Errorf("alice, named on plan by bob, wasn't told: %+v", m)
		}
		// A commit of task files git named no commit of (no Sha) leaves the
		// mark where it is: moved to no commit, it would match none.
		wk.SetUpTasks()
		if !marked() {
			t.Fatal("the task files aren't checked after a start")
		}
		wk.Committed(store.Commit{Changed: []string{taskfiles.DirName + "/tasks.json"}})
		time.Sleep(20 * taskspkg.TaskMarkDelay)
		if !marked() {
			t.Error("a commit with no sha moved the task files' mark")
		}
	})
	t.Run("settings", func(t *testing.T) {
		wk, _ := spacesConfig(t, user("alice", "role = admin\n")+user("bob", "")+user("carol", "role = admin\n"))
		spacesPathByHand(t, wk, filepath.Join(wk.Cfg.Data, "main/p.md"), "---\ntags: [noshare]\n---\n# P\n", 0o666)
		if _, _, err := wk.NewGrant("bob", "C", people.HashToken("c"), "client.example", access.Less{}, func(string) bool { return true }); err != nil {
			t.Fatal(err)
		}
		if _, err := wk.MakeLink(wk.Settings(), "invite", "dave", people.RoleEditor, "alice"); err != nil {
			t.Fatal(err)
		}
		if !wk.IsNoshare("main/p") {
			t.Fatal("p, tagged noshare, is for sharing")
		}
		wk.Kicked() // a kick from before, if any
		if err := wk.ChangeSettings("carol", func(f *settingsfile.File) error {
			f.Set("", "noshare", "#other")
			f.RemoveUser("bob")
			f.Set("alice", "role", people.RoleEditor)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if grants, err := wk.ReadGrants(); err != nil || len(grants) != 0 {
			t.Errorf("bob, gone, keeps his connections: %+v (%v)", grants, err)
		}
		if wk.IsNoshare("main/p") {
			t.Error("p is still not for sharing, by a tag the settings no longer name")
		}
		if links, err := wk.ReadLinks(); err != nil || len(links) != 0 {
			t.Errorf("alice, no longer admin, keeps her links: %+v (%v)", links, err)
		}
		if !wk.Kicked() {
			t.Error("the morning's mail wasn't told to look again")
		}
	})
	t.Run("task written", func(t *testing.T) {
		wk, _ := spacesConfig(t, user("alice", "")+user("bob", ""))
		spacesSet(t, &wk.Cfg.Mail, store.MailConfig{Spool: true})
		wk.SetMails(wk.Settings(), "bob", []string{"assigned"})
		wk.WithPagesLocked(func(ph shared.PagesHeld) {
			spacesNewTestTask(ph, t, wk, "alice", "Offer for Acme", false, "assignee", "bob")
		})
		for end := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			mails, _ := filepath.Glob(filepath.Join(wk.StatePath("outbox"), "*"))
			var text strings.Builder
			for _, m := range mails {
				text.WriteString(spacesFileText(t, wk, m))
			}
			if strings.Contains(text.String(), "alice gave you a task: Offer for Acme") {
				break
			}
			if time.Now().After(end) {
				t.Fatalf("bob's mail about the task he was given didn't come: the task hook tells no one (%q)", text.String())
			}
		}
	})
}

// The helpers of other test files of the wiki the moving tests call
// (spacefile_test.go, contenthelpers_test.go, tasklists_test.go and
// others), copied the same way, with those they call in turn
// (spacesWithGroups, spacesDigestOf).

// spacesWithGroups: users as "name" or "name:group,group", and the groups
// made of groups (group → what it includes), as the wiki's withGroups.
func spacesWithGroups(t *testing.T, wk *spacesTestWiki, includes map[string][]string, users ...string) {
	t.Helper()
	s := wk.Store.Settings()
	s.Users, s.Includes = map[string]*people.User{}, includes
	for _, u := range users {
		name, groups, _ := strings.Cut(u, ":")
		s.Users[name] = &people.User{Name: name, Role: people.RoleEditor}
		if groups != "" {
			s.Users[name].Groups = strings.Split(groups, ",")
		}
	}
	s.JoinGroups()
	if err := wk.Access.WriteGroupSpaces(s); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.Store.StartStores(wk.Store.Settings()); err != nil { // a user's own space, which no space's file makes
		t.Fatal(err)
	}
}

// spacesSpacesWiki: the wiki's spacesWiki (spacefile_test.go):
// spacesMembersWiki, with erin, who waits for approval and is in dev, and
// frank, an editor in no group.
func spacesSpacesWiki(t *testing.T) *spacesTestWiki {
	t.Helper()
	wk := spacesMembersWiki(t)
	s := wk.Store.Settings()
	s.Users["erin"] = &people.User{Name: "erin", Groups: []string{"dev"}, Disabled: true, Pending: true}
	s.Users["frank"] = &people.User{Name: "frank"}
	s.JoinGroups()
	return wk
}

// spacesWriteSpace: the space name's file is text, written past Zonewiki
// and taken up as a running Zonewiki takes it up between requests, its
// store made a listed repository (storetest.GitOn).
func spacesWriteSpace(t *testing.T, wk *spacesTestWiki, name, text string) {
	t.Helper()
	p := wk.Store.StatePath(people.SpaceFilesDir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.Access.TakeSpacesNow()
	key := name // a private space's file, "~alice/journal", is the store "~/alice/journal"
	if user, space, private := strings.Cut(strings.TrimPrefix(name, "~"), "/"); private && strings.HasPrefix(name, "~") {
		key = "~/" + user + "/" + space
	}
	if _, _, ok := place.StoreOf(place.SpaceStores, key+"/x"); !ok {
		return // a name no store's folder is (spaces): the file alone
	}
	if _, err := os.Lstat(filepath.Join(wk.Cfg.Data, filepath.FromSlash(key), ".git")); err == nil || store.OpenerInUse() != nil {
		return // a space already made, or the wiki kept whole in SQLite: its file changed alone, as a test changes it while a request is held
	}
	if _, err := wk.Store.StartStores(wk.Store.Settings()); err != nil { // the space's own store
		t.Fatal(err)
	}
	storetest.GitOn(t, wk.Store, storage.StoreKey(key))
}

// spacesStderrOf: what f writes on standard error, Zonewiki's log among
// it. It swaps os.Stderr, the process's: never from a test that runs in
// parallel.
func spacesStderrOf(t *testing.T, f func()) string {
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

// spacesWritePages: pages "# P" at these slugs.
func spacesWritePages(t *testing.T, wk *spacesTestWiki, slugs ...string) {
	t.Helper()
	for _, s := range slugs {
		spacesWriteTestPage(t, wk, s+".md")
	}
}

// spacesWriteTasks writes owner's open tasks as a file edited by hand has
// them (spacesTasksByHand).
func spacesWriteTasks(t *testing.T, wk *spacesTestWiki, owner access.Owner, tasks ...*access.Task) {
	t.Helper()
	spacesTasksByHand(t, wk, wk.TaskFiles.OpenPath(owner), tasks...)
}

func spacesOldTask(id, title string, tags ...string) *access.Task {
	return &access.Task{ID: id, Title: title, Tags: tags, CreatedAt: "2026-01-01T10:00:00"}
}

// spacesMembersWiki: test spaces whose users are in groups every way there
// is, as the wiki's membersWiki: alice in dev and ops (so in product), bob
// in design (so in product), carol in dev but disabled, dana an admin in
// none, vera a viewer in ops, and the group old, which nobody is in.
func spacesMembersWiki(t *testing.T) *spacesTestWiki {
	t.Helper()
	wk := testSpaces(t, nil)
	spacesWithGroups(t, wk, map[string][]string{"product": {"dev", "design"}, "old": {}}, "alice:dev,ops", "bob:design", "carol:dev", "dana", "vera:ops")
	wk.Store.Settings().Users["dana"].Role = people.RoleAdmin
	wk.Store.Settings().Users["vera"].Role = people.RoleViewer
	wk.Store.Settings().Users["carol"].Disabled = true
	return wk
}

// spacesEntriesUser: a user's section of a settings file, with more lines.
func spacesEntriesUser(name, more string) string {
	return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
}

// spacesMembersOf: the space name's members value as its file has it now.
func spacesMembersOf(t *testing.T, wk *spacesTestWiki, name string) string {
	t.Helper()
	b, err := spacesReadFile(t, wk, wk.StatePath(people.SpaceFilesDir, name))
	if err != nil {
		t.Fatal(err)
	}
	f, err := settingsfile.Parse(name, string(b), people.SpaceKeys)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return f.Top["members"].Value
}

// spacesYesTo: the door's yes to what moving the page slug to newSlug
// asks of user now (AskError.Digest; "" where it asks none).
func spacesYesTo(wk *spacesTestWiki, user access.Asker, slug, newSlug string) string {
	_, _, err := wk.Pages.CheckRename(user, slug, newSlug, "")
	return spacesDigestOf(err)
}

func spacesDigestOf(err error) string {
	var ask *shared.AskError
	if errors.As(err, &ask) {
		return ask.Digest()
	}
	return ""
}

// spacesGitIn: what git says to args in the repository of the store key
// (storetest.GitIn), trimmed; the test fails where git does.
func spacesGitIn(t *testing.T, wk *spacesTestWiki, key string, args ...string) string {
	t.Helper()
	r := storetest.GitIn(t, wk.Store, key, args...)
	if r.Code != 0 {
		t.Fatalf("git %v: %s", args, r.Stderr)
	}
	return strings.TrimSpace(r.Stdout)
}

// spacesChangesSay: the messages of user's Changes, one per line.
func spacesChangesSay(wk *spacesTestWiki, user string) string {
	var out []string
	for _, e := range spacesMust(wk.Content.WikiChanges(access.AsUser(user), history.ChangesOf{}, 100)) {
		out = append(out, e.Msg)
	}
	return strings.Join(out, "\n")
}

// spacesHeadCommit: the newest commit of the store key's repository: its
// subject and the files it changed, as paths inside that repository.
func spacesHeadCommit(t *testing.T, wk *spacesTestWiki, key string) (string, []string) {
	t.Helper()
	r := storetest.GitIn(t, wk.Store, key, "show", "--name-only", "--format=%s", "HEAD")
	if r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	lines := strings.Split(strings.TrimSpace(r.Stdout), "\n")
	var files []string
	for _, l := range lines[1:] {
		if l != "" {
			files = append(files, l)
		}
	}
	slices.Sort(files)
	return lines[0], files
}

// spacesTaskFilesOf: TaskFiles.Files of owners, every folder listed.
func spacesTaskFilesOf(t *testing.T, wk *spacesTestWiki, owners []access.Owner) []taskfiles.File {
	t.Helper()
	files, err := wk.Access.TaskFiles.Files(owners)
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// testSpaces wires each hook NewWiki wires to the same actions: the store's
// hooks NewWiki hands store.New and the Hooks it hands content.New
// (wiki.go) are start's functions (startup.go), and each one's body is
// the body of testSpaces' closure for it, statement for statement, once
// the wiki's names (wk, wk.Content, wk.News, wk.Spaces) and testSpaces'
// (cn, nw, sps) are read as one (spacesHookBody). An action added to one
// of NewWiki's hooks, a condition or a goroutine around one, or a hook
// added, fails here until testSpaces has it too; so does a hook set
// anywhere else, in package wiki's code or in testSpaces. It reads the
// source of package wiki (../wiki: wiki.go, startup.go) and spaces' own;
// it alone catches EndFormerAdminsLinks dropped from the wiki's own
// settingsTaken.
func TestTestSpacesWiresNewWikisHooks(t *testing.T) {
	fset := token.NewFileSet()
	names, err := filepath.Glob("../wiki/*.go")
	if err != nil || len(names) == 0 {
		t.Fatal("no Go files of package wiki in ../wiki:", err)
	}
	own, err := filepath.Glob("*.go") // spaces' own: no hook is set here either
	if err != nil || !slices.Contains(own, "spaceshelpers_test.go") {
		t.Fatal("spaceshelpers_test.go isn't here:", err)
	}
	names = append(names, own...)
	files := map[string]*ast.File{} // by path as globbed: a spaces file never hides a wiki file of its name
	for _, n := range names {
		if files[n], err = parser.ParseFile(fset, n, nil, 0); err != nil {
			t.Fatal(err)
		}
	}
	decl := func(file, name string) *ast.FuncDecl {
		if f := files[file]; f != nil {
			for _, d := range f.Decls {
				if fn, ok := d.(*ast.FuncDecl); ok && fn.Name.Name == name && fn.Body != nil {
					return fn
				}
			}
		}
		t.Fatalf("%s isn't a function of %s: this test reads it", name, file)
		return nil
	}
	callOf := func(n ast.Node, pkg, name string) *ast.CallExpr { // the first call of pkg.name in n
		var found *ast.CallExpr
		ast.Inspect(n, func(x ast.Node) bool {
			if c, ok := x.(*ast.CallExpr); ok && found == nil {
				if sel, ok := c.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == name {
					if id, ok := sel.X.(*ast.Ident); ok && id.Name == pkg {
						found = c
					}
				}
			}
			return found == nil
		})
		if found == nil {
			t.Fatalf("no call of %s.%s where this test looks for it", pkg, name)
		}
		return found
	}
	hooks := func(call *ast.CallExpr) map[string]ast.Expr { // the Hooks{…} literal, a call's last argument, by key
		lit, ok := call.Args[len(call.Args)-1].(*ast.CompositeLit)
		if !ok {
			t.Fatalf("%s: the Hooks aren't a literal: this test reads them", fset.Position(call.Pos()))
		}
		out := map[string]ast.Expr{}
		for _, e := range lit.Elts {
			kv, ok := e.(*ast.KeyValueExpr)
			if ok {
				_, ok = kv.Key.(*ast.Ident)
			}
			if !ok {
				t.Fatalf("%s: a Hooks field not given by name", fset.Position(e.Pos()))
			}
			out[kv.Key.(*ast.Ident).Name] = kv.Value
		}
		return out
	}
	newWiki, mine := decl("../wiki/wiki.go", "NewWiki"), decl("spaceshelpers_test.go", "testSpaces")
	// NewWiki: store.New(wk.committed, wk.settingsSwapped,
	// wk.settingsTaken), then assemble's content.New(st, tasks.Hooks{…});
	// testSpaces: content.NewIn(dir, pages, settings, committed,
	// settingsSwapped, settingsTaken, tasks.Hooks{…}).
	storeNew, newIn := callOf(newWiki, "store", "New"), callOf(mine, "content", "NewIn")
	type pair struct {
		what       string
		wiki, mine ast.Expr
	}
	var pairs []pair
	fields := map[string]bool{"Committed": true, "SettingsSwapped": true, "SettingsTaken": true, "Hooks": true}
	for i, a := range storeNew.Args {
		if 3+i >= len(newIn.Args)-1 {
			t.Fatalf("NewWiki's store.New has a hook (%d) testSpaces' content.NewIn doesn't take", i)
		}
		pairs = append(pairs, pair{"store.New's hook " + fmt.Sprint(i), a, newIn.Args[3+i]})
	}
	theirs, ours := hooks(callOf(decl("../wiki/wiki.go", "assemble"), "content", "New")), hooks(newIn)
	for key, v := range theirs {
		pairs, fields[key] = append(pairs, pair{"Hooks." + key, v, ours[key]}), true
	}
	for key := range ours {
		if theirs[key] == nil {
			t.Errorf("testSpaces sets Hooks.%s, which NewWiki doesn't", key)
		}
	}
	// A hook is set where it is made and nowhere else: no assignment to a
	// hook's field in the wiki's code, spaces' or testSpaces.
	for n, f := range files {
		var in ast.Node = f
		if strings.HasSuffix(n, "_test.go") {
			if n != "spaceshelpers_test.go" {
				continue
			}
			in = mine
		}
		ast.Inspect(in, func(x ast.Node) bool {
			if as, ok := x.(*ast.AssignStmt); ok {
				for _, l := range as.Lhs {
					if sel, ok := l.(*ast.SelectorExpr); ok && fields[sel.Sel.Name] {
						t.Errorf("%s sets the hook %s after it is made", fset.Position(l.Pos()), sel.Sel.Name)
					}
				}
			}
			return true
		})
	}
	for _, p := range pairs {
		sel, ok := p.wiki.(*ast.SelectorExpr)
		if ok {
			id, isID := sel.X.(*ast.Ident)
			ok = isID && id.Name == "wk"
		}
		if !ok {
			t.Errorf("NewWiki's %s isn't a method of the wiki (wk.…)", p.what)
			continue
		}
		fn := decl("../wiki/startup.go", sel.Sel.Name)
		lit, ok := p.mine.(*ast.FuncLit)
		if p.mine == nil {
			t.Errorf("NewWiki sets %s (%s), testSpaces doesn't", p.what, sel.Sel.Name)
			continue
		}
		if !ok {
			t.Errorf("testSpaces' %s isn't a closure (func(…) {…}) this test can compare with NewWiki's %s", p.what, sel.Sel.Name)
			continue
		}
		if want, got := spacesHookBody(t, fset, fn.Type, fn.Body), spacesHookBody(t, fset, lit.Type, lit.Body); want != got {
			t.Errorf("%s: NewWiki's %s is\n%s\ntestSpaces' is\n%s", p.what, sel.Sel.Name, want, got)
		}
	}
}

// spacesHookBody: a hook's parameter names and its statements, printed one
// a line with their spaces collapsed, the wiki's names (wk., wk.Content.,
// wk.News., wk.Spaces.) and testSpaces' (cn., nw., sps.) all read as x., so
// that NewWiki's hook and testSpaces' closure for it read the same where
// they do the same. Any other name or statement stays as it is, and
// differs; a hook with no statements is no hook.
func spacesHookBody(t *testing.T, fset *token.FileSet, typ *ast.FuncType, body *ast.BlockStmt) string {
	t.Helper()
	var params []string
	for _, f := range typ.Params.List {
		for _, n := range f.Names {
			params = append(params, n.Name)
		}
	}
	if body == nil || len(body.List) == 0 {
		t.Fatalf("%s: a hook that does nothing", fset.Position(typ.Pos()))
	}
	out := []string{"func(" + strings.Join(params, ", ") + ")"}
	for _, st := range body.List {
		var b strings.Builder
		if err := printer.Fprint(&b, fset, st); err != nil {
			t.Fatal(err)
		}
		out = append(out, strings.Join(strings.Fields(b.String()), " "))
	}
	return regexp.MustCompile(`\b(wk\.(Content|News|Spaces)|wk|cn|nw|sps)\.`).ReplaceAllString(strings.Join(out, "\n"), "x.")
}

// spacesConfigOn: spacesConfig's settings file text put on wk, as the wiki's configWikiOn.
func spacesConfigOn(t *testing.T, wk *spacesTestWiki, text string) (*spacesTestWiki, string) {
	t.Helper()
	path := wk.Store.ConfigPath()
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
	if err := wk.Access.WriteGroupSpaces(s); err != nil {
		t.Fatal(err)
	}
	if people.ReloadEvery != 0 { // the wiki's own tests set it once, for tests that run at once (TestMain)
		spacesSet(t, &people.ReloadEvery, 0)
	}
	if _, err := wk.Store.StartStores(s); err != nil {
		t.Fatal(err)
	}
	return wk, path
}
