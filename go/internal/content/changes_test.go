package content

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/history"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// Whether an assistant wrote a commit is its trailer's to say, not its
// first line's: a page named "notes (MCP)" saved by a person is a person's
// change, and an assistant's keeps its mark for git log but not in Zonewiki.
func TestAnAssistantsCommitIsToldByItsTrailer(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn := testContent(t, nil)
	storetest.GitOn(t, cn.Store)
	commit := func(rel, message string) {
		t.Helper()
		p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
		old, _ := os.ReadFile(p)
		_ = os.MkdirAll(filepath.Dir(p), 0o777)
		if err := os.WriteFile(p, append(old, rel+": more\n"...), 0o666); err != nil {
			t.Fatal(err)
		}
		if err := accesstest.Commit(t, cn.Access, "", message, p); err != nil {
			t.Fatal(err)
		}
	}
	commit("main/notes (MCP).md", "Update notes (MCP)")
	commit("main/p.md", "Update p (MCP)"+history.CommitTrailers("", ""))
	commit("main/p.md", "Append to p: from the mail (MCP)"+history.CommitTrailers("Claude", "https://example.org/x"))
	commit(layouttest.TasksFile(layouttest.Main), string(history.WithTrailers("Update task", []string{"Task: 1"})))
	type seen struct {
		what, assistant, via, source string
		by                           bool
	}
	want := []seen{
		{"Update task", "", "", "", false},
		{"Append to p: from the mail", "Claude", "Claude", "https://example.org/x", true},
		{"Update p", "MCP token", "", "", true},
		{"Update notes (MCP)", "", "", "", false},
	}
	entries := plaintest.Must(cn.changesLog("", nil, []string{""}, 4, nil, nil))
	if len(entries) != 4 {
		t.Fatalf("%d commits", len(entries))
	}
	for i, e := range entries {
		got := seen{history.CommitWhat(e.Msg, e.CommitMark), e.Assistant, e.Via(), e.Source, e.ByAssistant()}
		if got != want[i] {
			t.Errorf("commit %d: %+v, want %+v", i, got, want[i])
		}
	}
	if !reflect.DeepEqual(entries[0].Tasks, []string{"1"}) || entries[1].Tasks != nil {
		t.Errorf("the tasks named: %q, %q", entries[0].Tasks, entries[1].Tasks)
	}
	// A page's own log reads it the same way, and so does CommitOf.
	versions := plaintest.Must(cn.GitLog(filepath.Join(cn.Cfg.Data, "main/notes (MCP).md"), 0))
	if len(versions) != 1 || versions[0].ByAssistant() || history.VersionLabel(versions[0], versions) != "Update notes (MCP)" {
		t.Errorf("the page named so: %+v", versions)
	}
	versions = plaintest.Must(cn.GitLog(filepath.Join(cn.Cfg.Data, "main/p.md"), 0))
	if len(versions) != 2 || !versions[1].ByAssistant() || history.VersionLabel(versions[1], versions) != "Created" {
		t.Errorf("the token's edit: %+v", versions)
	}
	if _, what, ok := cn.CommitOf(entries[2].Sha); !ok || what != "Update p" {
		t.Errorf("CommitOf: %q %v", what, ok)
	}
	if _, what, ok := cn.CommitOf(entries[3].Sha); !ok || what != "Update notes (MCP)" {
		t.Errorf("CommitOf a person's: %q %v", what, ok)
	}
}

// Whether commits are undone together is asked of the latest commits
// alone, with no git: a page changed again since by another commit is
// not, unless that commit is in the run too; a task file changed since by
// a commit that names other tasks, and every task it changed, is; one
// that names a task of the run, or not every task it changed, is not.
func TestWhatIsUndoneTogether(t *testing.T) {
	t.Parallel()
	cn := testContent(t, nil)
	tasks := layouttest.TasksFile(layouttest.Main)
	v := func(sha string) storage.VersionAt { return storage.VersionAt{ID: storage.Version(sha)} }
	latest := history.RecentCommits{
		Files: map[string][]storage.VersionAt{"garden.md": {v("c3"), v("c1")}, tasks: {v("c4"), v("c2")}},
		Tasks: map[storage.VersionAt]history.TaskMark{v("c4"): {Tasks: []string{"b"}}, v("c2"): {Tasks: []string{"a"}}},
	}
	commit := func(sha, file string, named ...string) history.LogEntry {
		return history.LogEntry{Sha: storage.VersionAt{ID: storage.Version(sha)}, Files: []string{file}, TaskMark: history.TaskMark{Tasks: named}}
	}
	for _, c := range []struct {
		what   string
		run    []history.LogEntry
		latest history.RecentCommits
		want   bool
	}{
		{"a page changed again since", []history.LogEntry{commit("c1", "garden.md")}, latest, false},
		{"a page with the commit that changed it again", []history.LogEntry{commit("c3", "garden.md"), commit("c1", "garden.md")}, latest, true},
		{"the page's latest change", []history.LogEntry{commit("c3", "garden.md")}, latest, true},
		{"a task file changed since for another task", []history.LogEntry{commit("c2", tasks, "a")}, latest, true},
		{"a task file changed since for the same task", []history.LogEntry{commit("c2", tasks, "a")},
			history.RecentCommits{Files: latest.Files, Tasks: map[storage.VersionAt]history.TaskMark{v("c4"): {Tasks: []string{"a"}}}}, false},
		{"a task file changed since by a commit that names not all it changed", []history.LogEntry{commit("c2", tasks, "a")},
			history.RecentCommits{Files: latest.Files, Tasks: map[storage.VersionAt]history.TaskMark{v("c4"): {Tasks: []string{"b"}, MoreTasks: 3}}}, false},
		{"a file the latest commits don't have", []history.LogEntry{commit("c0", "shed.md")}, latest, false},
		{"the page's latest change's hash in another store", []history.LogEntry{{Sha: storage.VersionAt{Store: "dev", ID: "c3"}, Files: []string{"garden.md"}}}, latest, false},
	} {
		if got := cn.UndoneTogether(c.run, c.latest); got != c.want {
			t.Errorf("%s: %v, want %v", c.what, got, c.want)
		}
	}
}

// pastContentChangesSay: the messages of user's Changes, one per line.
func pastContentChangesSay(cn *Content, user string) string {
	var out []string
	for _, e := range plaintest.Must(cn.WikiChanges(access.AsUser(user), history.ChangesOf{}, 100)) {
		out = append(out, e.Msg)
	}
	return strings.Join(out, "\n")
}

// One commit moving two pages, an upload and a task's file of the main
// space: a visitor, who sees no task's file, reads how many of what they
// see moved, pages and files apart, never the rest; alice, who sees all,
// reads its own words (What a commit says to whom in
// docs/spec/rendering.md).
func TestMovedPagesAreCountedWhereTheReaderSees(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	cn.Cfg.Public = store.PublicView
	at := func(rel string) string { return filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)) }
	to := map[string]string{"main/a.md": "main/moved/a.md", "main/b.md": "main/moved/b.md", "main/_assets/f.png": "main/_assets/moved/f.png",
		"main/_tasks/files/t1/_assets/s.png": "main/_tasks/files/t2/_assets/s.png"}
	rels := slices.Sorted(maps.Keys(to))
	if storetest.KeptWhole() { // the files with the pages, in one version
		var writes []storage.Write
		for _, rel := range rels {
			writes = append(writes, storage.Write{Rel: rel, Text: plaintest.TextPtr("# " + rel + "\n")})
		}
		accesstest.LandByHand(t, cn.Access, "alice", "Create pages", writes)
		x5Moves(t, cn, "alice", "Move the secret and more", rels, func(rel string) string { return to[rel] })
	} else {
		var made, moved []string
		for _, rel := range rels {
			pastContentWriteRel(t, cn, rel, "# "+rel+"\n")
			made = append(made, at(rel))
		}
		if err := accesstest.Commit(t, cn.Access, "alice", "Create pages", made...); err != nil {
			t.Fatal(err)
		}
		for _, rel := range rels {
			_ = os.MkdirAll(filepath.Dir(at(to[rel])), 0o777)
			if err := os.Rename(at(rel), at(to[rel])); err != nil {
				t.Fatal(err)
			}
			moved = append(moved, at(rel), at(to[rel]))
		}
		if err := accesstest.Commit(t, cn.Access, "alice", "Move the secret and more", moved...); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]string{"alice": "Move the secret and more", store.Visitor: "Move 2 pages and 1 file"} {
		if said := strings.Split(pastContentChangesSay(cn, name), "\n")[0]; said != want {
			t.Errorf("%s reads %q, want %q", name, said, want)
		}
	}
}

// A private list deleted into a shared one, its tasks shared: the commit,
// which wrote the main space's tasks, is in everyone's Changes, and says
// the private list's name to its owner alone, not to one who has a
// private list of that name too.
func TestChangesHideAPrivateListDeletedIntoAShared(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "hideout", true)
	mustList(t, ph, cn, "bob", "hideout", true)
	mustList(t, ph, cn, "alice", "board", false)
	newTestTask(t, ph, cn, "alice", "Private one", false, "list", "private/hideout")
	_, asked := cn.DeleteListOp(ph, access.AsUser("alice"), "private/hideout", "board", false, "", "")
	if _, err := cn.DeleteListOp(ph, access.AsUser("alice"), "private/hideout", "board", false, sharedtest.AskDigest(t, asked), ""); err != nil {
		t.Fatal(err)
	}
	if said := pastContentChangesSay(cn, "bob"); strings.Contains(said, "Delete") || !strings.Contains(said, "Change tasks") {
		t.Errorf("bob's Changes:\n%s", said)
	}
	if said := pastContentChangesSay(cn, "alice"); !strings.Contains(said, "Delete list #hideout") {
		t.Errorf("alice's Changes:\n%s", said)
	}
}

// A space's list moved into the main space: who reads the main space sees
// the list now, and main's part of the move (its own commit, the space's
// part in the space's store) names the list and the main space alone,
// never the space it came from.
func TestChangesNameAListMovedOutOfASpace(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.CreateListOp(ph, access.AsUser("alice"), "board", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	_, asked := cn.SetListPlaceOp(ph, access.AsUser("alice"), "dev/board", "", "", "")
	if _, err := cn.SetListPlaceOp(ph, access.AsUser("alice"), "dev/board", "", sharedtest.AskDigest(t, asked), ""); err != nil {
		t.Fatal(err)
	}
	said, want := pastContentChangesSay(cn, "bob"), "Move list #board to the main space"
	if storetest.KeptWhole() {
		want = "Change tasks" // SQLite's one commit wrote dev's registry too: Zonewiki's words (CommitSaid)
	}
	if !strings.Contains(said, want) || strings.Contains(said, "dev") {
		t.Errorf("bob's Changes:\n%s", said)
	}
}

// A list moved into a space, then renamed there, and a new list of the
// main space given its old name: who reads the main space reads main's
// part of the move (ListMovedAway: the list as he saw it leave), but
// neither the space nor the list's new name there.
func TestChangesHideAMoveIntoASpaceWhoseNameIsTakenAgain(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "beds", false)
	_, asked := cn.SetListPlaceOp(ph, access.AsUser("alice"), "beds", "dev", "", "")
	if _, err := cn.SetListPlaceOp(ph, access.AsUser("alice"), "beds", "dev", sharedtest.AskDigest(t, asked), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := cn.RenameListOp(ph, access.AsUser("alice"), "dev/beds", "plots", ""); err != nil {
		t.Fatal(err)
	}
	mustList(t, ph, cn, "bob", "beds", false)
	said, want := pastContentChangesSay(cn, "bob"), "Move list #beds out to another space"
	if storetest.KeptWhole() {
		want = "Change tasks" // SQLite's one commit wrote dev's registry too: Zonewiki's words
	}
	if !strings.Contains(said, want) || strings.Contains(said, "dev") || strings.Contains(said, "plots") {
		t.Errorf("bob's Changes:\n%s", said)
	}
}

// A list of the main space that alice makes pinned and deletes: each
// commit is the main space's, and her pin goes in and out of her own
// registry in Zonewiki's commit of her store right after (listFilesApart),
// so the list's commits are named to everyone who saw the list, and the
// pin's to her alone. Undo takes neither (a registry is no change it
// undoes), so no undo leaves a pin without its list or the other way.
func TestChangesNameAListMadeAndDeletedApartFromItsOwnersPin(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	apart := func(op, pin string) {
		t.Helper()
		if r := listsContentStoreLog(t, cn, "main", 1); !strings.HasPrefix(r, op+"\n") {
			t.Errorf("the list's commit:\n%s", r)
		}
		if r := listsContentStoreLog(t, cn, "~/alice/home", 1); strings.Join(strings.Fields(r), " ") != pin+" _tasks/lists.json" {
			t.Errorf("the pin's commit:\n%s", r)
		}
		for _, key := range []string{"main", "~/alice/home"} {
			v := versionAtText(t, cn, key+"/x.md", listsContentStoreHead(t, cn, key))
			if _, err := cn.UndoChangesOp(ph, access.AsUser("alice"), undoVersionsAt(t, v), "", nil); err == nil || !strings.Contains(err.Error(), "a list or a task's files") {
				t.Errorf("the undo of %s's version in %s: %v, want refused as a registry's", op, key, err)
			}
		}
	}
	if _, err := cn.CreateListOp(ph, access.AsUser("alice"), "board", false, true, "", "", nil); err != nil {
		t.Fatal(err)
	}
	apart("Create list #board", "Pin a new list")
	if _, err := cn.DeleteListOp(ph, access.AsUser("alice"), "board", "", false, "", ""); err != nil {
		t.Fatal(err)
	}
	apart("Delete list #board", "Unpin a deleted list")
	if said := pastContentChangesSay(cn, "bob"); !strings.Contains(said, "Create list #board\nDelete list #board") && !strings.Contains(said, "Delete list #board\nCreate list #board") || strings.Contains(said, "pin") {
		t.Errorf("bob's Changes:\n%s", said)
	}
	if said := pastContentChangesSay(cn, "alice"); !strings.Contains(said, "Unpin a deleted list") || !strings.Contains(said, "Pin a new list") {
		t.Errorf("alice's Changes:\n%s", said)
	}
}

// A list of the main space bob pinned, renamed by alice: her commit is
// the main space's, and bob's pin follows the new name in Zonewiki's
// commit of his own registry, in his store, right after (listFilesApart).
func TestChangesNameARenamedListApartFromOthersPins(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "board", false)
	if err := cn.PinListOp(access.AsUser("bob"), "board", "1"); err != nil {
		t.Fatal(err)
	}
	if _, err := cn.RenameListOp(ph, access.AsUser("alice"), "board", "plank", ""); err != nil {
		t.Fatal(err)
	}
	if r := listsContentStoreLog(t, cn, "main", 1); !strings.HasPrefix(r, "Rename list #board to #plank\n") {
		t.Errorf("the list's commit:\n%s", r)
	}
	if r := listsContentStoreLog(t, cn, "~/bob/home", 1); strings.Join(strings.Fields(r), " ") != "Re-point links and pins to a renamed list _tasks/lists.json" {
		t.Errorf("the pin's commit:\n%s", r)
	}
	if said := pastContentChangesSay(cn, "vera"); !strings.Contains(said, "Rename list #board to #plank") {
		t.Errorf("vera's Changes:\n%s", said)
	}
	// carol has no account: main's task history isn't hers to read (9e).
	if said := pastContentChangesSay(cn, "carol"); strings.Contains(said, "#board") {
		t.Errorf("carol's Changes, with no account:\n%s", said)
	}
}

// A move of a list into a space reverted by hand in the main space's
// repository (git revert; Undo refuses list changes) brings it back there:
// the revert's message quotes main's part of the move (ListMovedAway),
// which names no space, so who reads the main space reads it and never
// the space.
func TestChangesHideARevertedMoveIntoASpace(t *testing.T) {
	t.Parallel()
	storeOnDiskOnly(t, "a revert by hand in main's git repository")
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "beds", false)
	_, asked := cn.SetListPlaceOp(ph, access.AsUser("alice"), "beds", "dev", "", "")
	if _, err := cn.SetListPlaceOp(ph, access.AsUser("alice"), "beds", "dev", sharedtest.AskDigest(t, asked), ""); err != nil {
		t.Fatal(err)
	}
	sha := accesstest.HeadSHA(t, cn.Access)
	if r := storetest.GitIn(t, cn.Store, "main", "-c", "user.name=alice", "-c", "user.email=alice@zone", "revert", "--no-edit", sha); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if said := pastContentChangesSay(cn, "bob"); strings.Contains(said, "dev") || !strings.Contains(said, `Revert "Move list #beds out to another space"`) {
		t.Errorf("bob, not in dev, reads:\n%s", said)
	}
}

// The wiki's first task, made in a list of dev and one in alice's Inbox:
// neither commit holds a file of the main space (its empty file of the
// tasks in no list is made by a write of its own tasks), so bob, in
// neither place, is told of no task write at all.
func TestChangesTellNoOneOutsideOfTheFirstTasksOfAPlace(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	ref, err := cn.CreateListOp(ph, access.AsUser("alice"), "devboard", false, false, "dev", "")
	if err != nil {
		t.Fatal(err)
	}
	before, mains := pastContentChangesSay(cn, "bob"), storetest.HeadSHA(t, cn.Store, "main")
	for _, list := range []string{ref, ""} {
		data := jsonobj.Obj{}
		data.Set("title", "Water the plants")
		if list != "" {
			data.Set("list", list)
		}
		if _, err := cn.CreateTask(access.AsUser("alice"), data, "Create task"); err != nil {
			t.Fatal(err)
		}
		// another store than git's has one history of every space
		if got := storetest.HeadSHA(t, cn.Store, "main"); got != mains && !storetest.KeptWhole() {
			t.Errorf("the task's commit is in the main space's repository too: %s, was %s", got, mains)
		}
	}
	if said := pastContentChangesSay(cn, "bob"); said != before {
		t.Errorf("bob, in neither place, reads:\n%s", said)
	}
}

// A list of dev renamed: a page of dev names it anew, a page of the main
// space, read by bob too, who isn't in dev, keeps the old address, and
// bob's Changes say nothing of it, not even Zonewiki's commit.
func TestARenamedListIsFollowedOnlyWhereAllReadersSeeIt(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	ref, err := cn.CreateListOp(ph, access.AsUser("alice"), "board", false, false, "dev", "")
	if err != nil {
		t.Fatal(err)
	}
	link := "# Plans\n\nSee [it](/tasks?list=" + ref + ").\n"
	pastContentWriteWikiFiles(t, cn, "Plans", "main/plans.md", link)
	pastContentWriteWikiFiles(t, cn, "Plans", layouttest.Space("dev", "plans.md"), link)
	before := pastContentChangesSay(cn, "bob")
	if _, err := cn.RenameListOp(ph, access.AsUser("alice"), ref, "plank", ""); err != nil {
		t.Fatal(err)
	}
	if got := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, "main", "plans.md")); got != link {
		t.Errorf("the main space's page reads:\n%s", got)
	}
	if got := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, layouttest.Space("dev", "plans.md"))); got != strings.Replace(link, ref, "dev/plank", 1) {
		t.Errorf("dev's page reads:\n%s", got)
	}
	if said := pastContentChangesSay(cn, "bob"); said != before {
		t.Errorf("bob, not in dev, reads:\n%s", said)
	}
}

// pastContentCommitsChangesOneByOne: what CommitsChanges (now FilesOf of each Change) answered before it kept a
// set per commit, for TestThePastIsToldAlikeAskedOncePerPlace: each file
// of the store key's commits, by its name in the wiki, looked for among
// those listed already.
func pastContentCommitsChangesOneByOne(t *testing.T, cn *Content, key string, shas []string) map[string][]history.FileChange {
	t.Helper()
	out := map[string][]history.FileChange{}
	for _, sha := range shas {
		r := storetest.GitIn(t, cn.Store, key, "diff-tree", "--root", "-m", "-r", "--name-status", "--no-renames", "--no-commit-id", "-z", sha)
		parts := strings.Split(r.Stdout, "\x00")
		for i := 0; i+1 < len(parts); i += 2 {
			path := key + "/" + parts[i+1]
			if !slices.ContainsFunc(out[sha], func(c history.FileChange) bool { return c.Path == path }) {
				out[sha] = append(out[sha], history.FileChange{Path: path, Kind: parts[i][0]})
			}
		}
	}
	return out
}

// pastContentPastWiki: a history of several spaces, as TestThePastIsToldAlikeAskedOncePerPlace
// reads it: alice in dev and ops, bob in ops, carol an admin in neither,
// vera a viewer in dev, dan in none; commits in the main space, each
// space and private places, some in all of them at once (one in each
// store), a guide, an upload, tasks and a task's files, pages moved within
// a space, a merge in dev, main's folders private/ and groups/, files at
// places that are few people's (an ended space, another's personal
// space), and an import of 1,200 files across them all.
func pastContentPastWiki(t *testing.T) *Content {
	t.Helper()
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
	}
	cn, _ := configContent(t, user("alice", "groups = dev, ops\n")+user("bob", "groups = ops\n")+user("carol", "role = admin\n")+
		user("vera", "role = viewer\ngroups = dev\n")+user("dan", ""))
	cn.Cfg.Public = store.PublicView
	storetest.GitOn(t, cn.Store, "dev", "ops", "~/alice/home", "~/bob/home", "~/carol/home")
	at := func(rel string) string { return filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)) }
	write := func(msg string, rels ...string) {
		t.Helper()
		byStore := map[string][]string{} // a commit is one store's
		for _, rel := range rels {
			if err := os.MkdirAll(filepath.Dir(at(rel)), 0o777); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(at(rel), []byte("# "+rel+"\n\n"+msg+"\n"), 0o666); err != nil {
				t.Fatal(err)
			}
			key, _ := r5StoreOf(t, cn, rel)
			byStore[key] = append(byStore[key], at(rel))
		}
		for _, key := range slices.Sorted(maps.Keys(byStore)) {
			if err := accesstest.Commit(t, cn.Access, "alice", msg, byStore[key]...); err != nil {
				t.Fatal(err)
			}
		}
	}
	move := func(from, to string) {
		t.Helper()
		_ = os.MkdirAll(filepath.Dir(at(to)), 0o777)
		if err := os.Rename(at(from), at(to)); err != nil {
			t.Fatal(err)
		}
		if err := accesstest.Commit(t, cn.Access, "alice", "Rename "+strings.TrimSuffix(from, ".md")+" to "+strings.TrimSuffix(to, ".md"), at(from), at(to)); err != nil {
			t.Fatal(err)
		}
	}
	write("Create main/private/alice/old", "main/private/alice/old.md")
	write("Create main/groups/dev/old", "main/groups/dev/old.md")
	write("Create main/plan", "main/plan.md")
	write("Create dev/plan", layouttest.Space("dev", "plan.md"))
	write("Create ops/run", layouttest.Space("ops", "run.md"))
	write("Create ~/alice/home/diary", layouttest.Own("alice", "diary.md"))
	write("Create ~/bob/home/b", layouttest.Own("bob", "b.md"))
	write("Update the guides", "main/AGENTS.md", layouttest.Space("dev", "AGENTS.md"))
	write("Upload dev/_assets/chart.png", layouttest.Uploads(layouttest.Space("dev"), "chart.png"))
	write("Update task", layouttest.TasksFile(layouttest.Space("dev")), layouttest.TaskUpload(layouttest.Space("dev"), "t-dev", "a.txt"), layouttest.TaskUpload(layouttest.Main, "t-main", "b.txt"))
	write("Update dev/plan, ops/run, ~/alice/home/diary and main/plan",
		layouttest.Space("dev", "plan.md"), layouttest.Space("ops", "run.md"), layouttest.Own("alice", "diary.md"), "main/plan.md")
	move(layouttest.Space("dev", "plan.md"), layouttest.Space("dev", "plans/plan.md"))
	move(layouttest.Own("alice", "diary.md"), layouttest.Own("alice", "old/diary.md"))
	move("main/plan.md", "main/plans/plan.md")
	// Files whose place shares a key with another's: an ended space,
	// another's personal space with an upload, a guide and a task's files
	// in it, and main's folders of the old layout's names.
	accesstest.WriteSpace(t, cn.Access, "gone", "members = alice:owns\n")
	accesstest.WriteSpace(t, cn.Access, "broken", "members = alice:owns\n")
	storetest.GitOn(t, cn.Store, "gone", "broken")
	write("Create pages at places that are few people's", layouttest.Space("gone", "x.md"), layouttest.Space("broken", "x.md"), "main/private/Alice/x.md", "main/groups/ops/x.md",
		layouttest.Uploads(layouttest.Own("bob"), "up.png"), layouttest.Own("bob", "AGENTS.md"), layouttest.TaskUpload(layouttest.Own("bob"), "t-b", "c.txt"), layouttest.TasksFile(layouttest.Own("bob")))
	accesstest.WriteSpace(t, cn.Access, "gone", "members = alice:owns\nended = yes\n")
	accesstest.WriteSpace(t, cn.Access, "broken", "members = alice:owns\nbogus = 1\n")
	var many []string
	for i := range 1200 {
		many = append(many, []string{"main/import", layouttest.Space("dev", "import"), layouttest.Space("ops", "import"), layouttest.Own("alice", "import"), layouttest.Own("bob", "import"),
			layouttest.Own("carol", "import")}[i%6]+fmt.Sprintf("/p%04d.md", i))
	}
	write("Import 1,200 pages", append(many, "main/plans/plan.md", layouttest.Space("ops", "run.md"))...)
	// A merge: a commit on a side branch, one on dev's own, then both joined.
	head := storetest.HeadSHA(t, cn.Store, "dev")
	write("Update dev/plans/plan", layouttest.Space("dev", "plans/plan.md"))
	side := storetest.HeadSHA(t, cn.Store, "dev")
	storetest.GitIn(t, cn.Store, "dev", "reset", "-q", "--hard", head)
	write("Update dev/import/p0001", layouttest.Space("dev", "import/p0001.md"))
	if r := storetest.GitIn(t, cn.Store, "dev", "merge", "-q", "--no-ff", "-m", "Merge", side); r.Code != 0 {
		t.Fatalf("the merge: %s", r.Stderr)
	}
	return cn
}

// pastContentNoRel: entries without their "… ago", which says when it was asked: two
// askings a second apart must still compare as alike.
func pastContentNoRel[T any](entries []T) []T {
	for i := range entries {
		v := reflect.ValueOf(&entries[i]).Elem()
		for v.Kind() == reflect.Pointer {
			v = v.Elem()
		}
		if f := v.FieldByName("Rel"); f.IsValid() && f.CanSet() {
			f.SetString("")
		}
	}
	return entries
}

// Who sees a file of the history is asked once per place for one request
// (PastSeer), which the files of a commit kept at one place share: every
// reader (in one space, in two, in none, a viewer, an admin, a visitor, a
// connection given two spaces) reads every commit's files, Changes (all,
// a space's, sharing) and every page's History exactly as when each file
// was asked on its own; and a commit's files are listed as before.
func TestThePastIsToldAlikeAskedOncePerPlace(t *testing.T) {
	storeOnDiskOnly(t, "counts git log and rev-list calls, .gitignore")
	t.Parallel()
	cn := pastContentPastWiki(t)
	var shas, pages []string
	changes := map[string][]history.FileChange{}
	for _, k := range cn.HistoryKeys() {
		key, own := string(k), map[string][]history.FileChange{}
		in := strings.Fields(storetest.GitIn(t, cn.Store, key, "rev-list", "--all").Stdout)
		for id, c := range cn.r5ChangesOf(t, k, in, false) {
			if files := store.FilesOf(c); len(files) > 0 {
				own[id] = files
			}
		}
		if want := pastContentCommitsChangesOneByOne(t, cn, key, in); !reflect.DeepEqual(own, want) {
			t.Errorf("the commits' files in %s: %v, want %v", key, own, want)
		}
		maps.Copy(changes, own)
		shas = append(shas, in...)
		for _, page := range strings.Fields(storetest.GitIn(t, cn.Store, key, "log", "--format=", "--name-only", "--all", "--", "*.md").Stdout) {
			pages = append(pages, key+"/"+page)
		}
	}
	if len(cn.HistoryKeys()) < 7 { // main, dev, ops, gone and three users' at least
		t.Fatalf("the wiki's stores: %q", cn.HistoryKeys())
	}
	slices.Sort(pages)
	pages = slices.Compact(pages)
	for name, a := range map[string]access.Asker{"alice": access.AsUser("alice"), "bob": access.AsUser("bob"), "carol": access.AsUser("carol"), "vera": access.AsUser("vera"),
		"dan": access.AsUser("dan"), "a visitor": access.AsUser(store.Visitor), "alice's connection": {Name: "alice", OnlySpaces: true, Spaces: []string{"dev", "ops"}}} {
		past, each := cn.PastSeer(a), &access.PastSeer{Ac: cn.Access, Seer: a}
		seen := 0
		for _, sha := range shas {
			for _, c := range changes[sha] {
				if got, want := past.At(c.Path), cn.CanSeeInHistory(a, c.Path); got != want {
					t.Errorf("%s, %s at %.7s: %v, alone %v", name, c.Path, sha, got, want)
				} else if got {
					seen++
				}
			}
		}
		for _, of := range []history.ChangesOf{{}, {Under: layouttest.Space("dev")}, {Under: layouttest.Space("ops")}, {Sharing: true}} {
			if got, want := pastContentNoRel(plaintest.Must(cn.WikiChanges(a, of, 100))), pastContentNoRel(plaintest.Must(cn.ChangesSeen(each, of, 100))); !reflect.DeepEqual(got, want) {
				t.Errorf("%s, Changes of %+v:\n%+v\nwant\n%+v", name, of, got, want)
			}
		}
		for _, page := range pages {
			if got, want := pastContentNoRel(plaintest.Must(cn.PageLog(a, false, filepath.Join(cn.Cfg.Data, page)))), pastContentNoRel(plaintest.Must(cn.PageLogSeen(each, false, filepath.Join(cn.Cfg.Data, page)))); !reflect.DeepEqual(got, want) {
				t.Errorf("%s, History of %s:\n%+v\nwant\n%+v", name, page, got, want)
			}
		}
		if listed := len(plaintest.Must(cn.WikiChanges(a, history.ChangesOf{}, 100))); seen == 0 || listed == 0 {
			t.Errorf("%s sees %d files, %d commits listed", name, seen, listed)
		}
	}
}

// Sharing mode names no task of a commit that is in no list: a user's
// Inbox, and one of the main space whose list has gone, also once every
// user is gone.
func TestSharingNamesNoListlessTaskOnceTheUsersAreGone(t *testing.T) {
	t.Parallel()
	cn := testContent(t, nil)
	accesstest.Users(t, cn.Access, "alice")
	ph := sharedtest.HoldPages(t, cn)
	// told: loose is a task a sees, and is told of but in sharing mode.
	told := func(a access.Asker, loose *access.Task) {
		t.Helper()
		entries := []history.LogEntry{{Tasks: []string{loose.ID}}}
		if ct := cn.TasksOfChanges(a, entries, false); ct.Seen[loose.ID] == nil {
			t.Errorf("%q isn't told of %s out of sharing mode: the test asks nothing", a.Name, loose.Title)
		}
		if ct := cn.TasksOfChanges(a, entries, true); len(ct.Seen) != 0 {
			t.Errorf("%q in sharing mode is told %v", a.Name, ct.Seen)
		}
	}
	hers := newTestTask(t, ph, cn, "alice", "Loose one", false, "list", "") // alice's Inbox: in no list
	told(access.AsUser("alice"), hers)
	mains := newTestTask(t, ph, cn, "alice", "Loose too", false) // in team, till its list goes
	accesstest.PutFile(t, cn.Access, "main/_tasks/lists.json", []byte(`{"lists": []}`+"\n"))
	told(access.AsUser("alice"), mains)
	cn.Settings().Users = nil
	for _, a := range []access.Asker{{}, access.AsUser("alice")} {
		told(a, mains)
		if ct := cn.TasksOfChanges(a, []history.LogEntry{{Tasks: []string{hers.ID}}}, true); len(ct.Seen) != 0 {
			t.Errorf("%q in sharing mode is told %v", a.Name, ct.Seen)
		}
	}
}

// pastContentWriteWikiFiles writes each path's text (path, text, path, text …) into
// the wiki, and commits them when message is given.
func pastContentWriteWikiFiles(t *testing.T, cn *Content, message string, files ...string) {
	t.Helper()
	var paths []string
	for i := 0; i+1 < len(files); i += 2 {
		p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(files[i]))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(files[i+1]), 0o666); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	if message != "" {
		if err := accesstest.Commit(t, cn.Access, "", message, paths...); err != nil {
			t.Fatal(err)
		}
	}
}

// Once every user is gone from the settings, the history still tells
// nothing of a space no one reads: a commit in alice's own space is in no
// one's Changes nor its page's history, and one of main that names a page
// of hers is told without the name, as with users.
func TestTheHistoryHidesWordsOnceTheUsersAreGone(t *testing.T) {
	t.Parallel()
	cn := testContent(t, nil)
	accesstest.Users(t, cn.Access, "alice")
	storetest.GitOn(t, cn.Store, "~/alice/home")
	hers := layouttest.Own("alice", "x.md")
	pastContentWriteWikiFiles(t, cn, "Write the quokkasecret plan", hers, "# X\n")
	pastContentWriteWikiFiles(t, cn, "Write main/p from "+layouttest.Own("alice", "quokkasecret"), "main/p.md", "# P\n")
	cn.Settings().Users = nil
	for _, a := range []access.Asker{{}, access.AsUser("bob"), access.AsUser("alice")} {
		log := plaintest.Must(cn.PageLog(a, false, filepath.Join(cn.Cfg.Data, "main/p.md")))
		changes := plaintest.Must(cn.WikiChanges(a, history.ChangesOf{}, 10))
		if len(log) == 0 || len(changes) == 0 {
			t.Errorf("%q is told no history of p, or no Changes: the test asks nothing", a.Name)
		}
		for _, e := range log {
			if strings.Contains(e.Msg, "quokkasecret") {
				t.Errorf("%q reads p's history: %q", a.Name, e.Msg)
			}
		}
		for _, e := range changes {
			if strings.Contains(e.Msg, "quokkasecret") || slices.Contains(e.Files, hers) {
				t.Errorf("%q reads Changes: %q of %q", a.Name, e.Msg, e.Files)
			}
		}
		if log := plaintest.Must(cn.PageLog(a, false, filepath.Join(cn.Cfg.Data, filepath.FromSlash(hers)))); len(log) != 0 {
			t.Errorf("%q reads the history of alice's page: %+v", a.Name, log)
		}
	}
	// Zonewiki itself, which may see all, still reads the words: the test asks something.
	log := plaintest.Must(cn.changesLog("", nil, []string{""}, 10, nil, nil))
	if !slices.ContainsFunc(log, func(e history.LogEntry) bool { return e.Msg == "Write the quokkasecret plan" }) {
		t.Fatalf("the commits: %+v", log)
	}
}
