package spaces

// A space's move with its repository under SpaceStores (spacemove.go):
// Share… and Make private on a wiki of format 4, each space its own
// repository, the stops it can make finished by a start.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// spaceMoveWiki: a wiki of format 4 with git, alice and bob, the made
// space dev (alice owning, alone) holding dev/plan.md, alice's private
// space garden holding ~/alice/garden/plan.md, and main/index.md, each
// store made by its first write (its repository, its line in
// .zone/repos). Skipped without git or where the wiki is kept in
// another store.
func spaceMoveWiki(t *testing.T) *spacesTestWiki {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	if store.OpenerInUse() != nil {
		t.Skip("the move renames a store's folder with its .git")
	}
	pw := people.HashPassword("pw")
	wk, _ := spacesConfig(t, "[user alice]\npassword = "+pw+"\nrole = editor\n\n[user bob]\npassword = "+pw+"\nrole = editor\n")
	wk.Cfg.Caps.History = true
	if err := os.WriteFile(filepath.Join(wk.Cfg.Data, store.FormatFileName), []byte("4\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	spacesWriteSpace(t, wk, "dev", "title = Dev\nmembers = alice:owns\n")
	spacesWriteSpace(t, wk, "~alice/garden", "title = Garden\n")
	spacesWriteSpace(t, wk, "~alice/notes", "title = Notes\n")
	if err := wk.TakeFolder(wk.Cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.StartStores(wk.Settings()); err != nil {
		t.Fatal(err)
	}
	wk.PageStore()
	for _, rel := range []string{"main/index.md", "dev/plan.md", "~/alice/garden/plan.md", "~/alice/garden/index.md"} {
		text := "# Plan\n\n[[/" + strings.TrimSuffix(rel, ".md") + "]]\n"
		if strings.HasSuffix(rel, "garden/index.md") {
			text = access.PrivateSpaceHomeText("Garden")
		}
		if _, err := wk.Land(store.Landing{User: "alice", Message: "Write " + rel, Writes: []storage.Write{{Rel: rel, Text: &text}}}); err != nil {
			t.Fatalf("%s: %v", rel, err)
		}
	}
	elsewhere := "# N\n\n[[/dev/plan]] [[/~/alice/garden/plan]]\n\n" + spaceMoveListsElsewhere
	for rel, text := range map[string]string{"~/alice/notes/n.md": elsewhere, "main/n.md": elsewhere,
		"dev/lists.md": "[[tasks: list=board]] [[tasks: list=dev/board]]\n", "~/alice/garden/lists.md": "[[tasks: list=private/garden/todo]]\n"} {
		if _, err := wk.Land(store.Landing{User: "alice", Message: "Write " + rel, Writes: []storage.Write{{Rel: rel, Text: &text}}}); err != nil {
			t.Fatalf("%s: %v", rel, err)
		}
	}
	spaceMoveTasks(t, wk, taskmodel.SpaceOwner("dev"), "board", []string{"alice"}, &access.Task{ID: "d1", Title: "see [[/dev/plan]]", List: "board", Assignee: "alice", Followers: []string{"alice"}, CreatedAt: "2026-01-01T10:00:00"})
	spaceMoveTasks(t, wk, taskmodel.PrivateSpaceOwner("alice", "garden"), "todo", nil, &access.Task{ID: "g1", Title: "see [[/~/alice/garden/plan]]", List: "todo", CreatedAt: "2026-01-01T10:00:00"})
	if !wk.ChangeWatches("alice", func(w *shared.Watched) bool {
		w.Watch = map[string]int64{"dev/plan": 1, "~/alice/garden/plan": 1}
		w.Lists = map[string]string{shared.ListFollowKey(taskmodel.SpaceOwner("dev"), "board"): "2026-01-01T10:00:00"}
		return true
	}) {
		t.Fatal("alice's watches")
	}
	return wk
}

// spaceMoveListsElsewhere: the lists' addresses of dev's and of alice's
// garden that the pages outside them name (embeds, a /tasks?list= link).
const spaceMoveListsElsewhere = "[[tasks: list=dev/board]] [[tasks: list=private/garden/todo]] [t](/tasks?list=dev/board)\n"

// spaceMoveTasks: owner's list name (owned by owners) holding tasks,
// committed.
func spaceMoveTasks(t *testing.T, wk *spacesTestWiki, owner access.Owner, name string, owners []string, tasks ...*access.Task) {
	t.Helper()
	l := &taskfiles.List{Name: name, Owner: owner}
	if owners != nil {
		l.SetOwners(owners)
	}
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	paths, err := wk.TaskFiles.WriteListsOf(owner, &taskfiles.Registry{Lists: []*taskfiles.List{l}})
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(wk.TaskFiles.Dir(owner), "lists", name, "tasks.json")
	if err := os.MkdirAll(filepath.Dir(file), 0o777); err == nil {
		err = taskfiles.Write(file, tasks, false)
	}
	if err == nil {
		err = wk.TaskFiles.CommitFilesLocked(access.Asker{}, "Set up "+name, false, append(paths, file)...)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// spaceMoveElsewhereAt: after the move old → new: the link to old's page
// in alice's other private space n re-pointed to new, main's kept, the
// space's own page's link to itself re-pointed; alice's watch of the
// page carried. n's lists' addresses are lists (spaceMoveListsElsewhere
// as the move leaves it in n), the space's own lists page's ownLists.
func spaceMoveElsewhereAt(t *testing.T, wk *spacesTestWiki, old, new, lists, ownLists string) {
	t.Helper()
	read := func(slug string) string {
		text, _, err := wk.PageStore().Read(context.Background(), slug)
		if err != nil {
			t.Errorf("%s: %v", slug, err)
		}
		return text
	}
	if got := read("~/alice/notes/n"); !strings.Contains(got, "[[/"+new+"/plan]]") || strings.Contains(got, "[[/"+old+"/plan]]") {
		t.Errorf("alice's notes: %q", got)
	}
	if got := read("~/alice/notes/n"); !strings.HasSuffix(got, "\n\n"+lists) {
		t.Errorf("alice's notes' lists: %q, want %q", got, lists)
	}
	if got := read("main/n"); !strings.Contains(got, "[[/"+old+"/plan]]") || !strings.HasSuffix(got, "\n\n"+spaceMoveListsElsewhere) {
		t.Errorf("main's page re-pointed: %q", got)
	}
	if got := read(new + "/lists"); got != ownLists {
		t.Errorf("the space's own lists: %q, want %q", got, ownLists)
	}
	if got := read(new + "/plan"); got != "# Plan\n\n[[/"+new+"/plan]]\n" {
		t.Errorf("the space's own page: %q", got)
	}
	w := wk.WatchesOf("alice")
	if _, ok := w.Watch[new+"/plan"]; !ok {
		t.Errorf("alice's watches: %v", w.Watch)
	}
	if _, ok := w.Watch[old+"/plan"]; ok {
		t.Errorf("alice's watches keep %s: %v", old, w.Watch)
	}
}

// spaceMoveListAt: owner's list name has owners, its one task assignee
// with followers, and the task's title says new's page.
func spaceMoveListAt(t *testing.T, wk *spacesTestWiki, owner access.Owner, name string, owners []string, assignee string, followers []string, new string) {
	t.Helper()
	reg, err := wk.TaskFiles.ReadListsStrict(owner)
	if err != nil || len(reg.Lists) != 1 || reg.Lists[0].Name != name || !slices.Equal(reg.Lists[0].Owners(), owners) {
		t.Errorf("%s's lists: %+v, %v", owner, reg, err)
	}
	open, _, err := wk.TaskFiles.OwnerTasksStrict(owner)
	if err != nil || len(open) != 1 {
		t.Fatalf("%s's tasks: %v, %v", owner, open, err)
	}
	if tk := open[0]; tk.Assignee != assignee || !slices.Equal(tk.Followers, followers) || tk.Title != "see [[/"+new+"/plan]]" {
		t.Errorf("%s's task: %+v", owner, tk)
	}
}

// spaceMoveGit: git args in the store key's folder of wk.
func spaceMoveGit(t *testing.T, wk *spacesTestWiki, key string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = filepath.Join(wk.Cfg.Data, filepath.FromSlash(key))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s: %v: %s", args, key, err, out)
	}
	return strings.TrimSpace(string(out))
}

// spaceMoveListed: the keys of wk's repositories (Repositories).
func spaceMoveListed(t *testing.T, wk *spacesTestWiki) []string {
	t.Helper()
	repos, err := wk.Repositories()
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, r := range repos {
		keys = append(keys, string(r.Key))
	}
	return keys
}

// spaceMoveAt: the space's move from old to new is done: no intent open,
// new's history old's and one commit more (logged before: was), the
// repositories list new and not old, a page found at new and not at old
// without a restart.
func spaceMoveAt(t *testing.T, wk *spacesTestWiki, old, new string, was int) {
	t.Helper()
	if open, err := wk.OpenSpaceIntents(); err != nil || len(open) != 0 {
		t.Fatalf("intents left open: %v, %v", open, err)
	}
	if n := strings.Count(spaceMoveGit(t, wk, new, "log", "--format=%s"), "\n") + 1; n != was+1 {
		t.Errorf("%s's history: %d commits, want %d (%s's and one): %s", new, n, was+1, old, spaceMoveGit(t, wk, new, "log", "--format=%s"))
	}
	if keys := spaceMoveListed(t, wk); !slices.Contains(keys, new) || slices.Contains(keys, old) {
		t.Errorf("repositories: %v", keys)
	}
	if _, _, err := wk.PageStore().Read(context.Background(), new+"/plan"); err != nil {
		t.Errorf("%s/plan: %v", new, err)
	}
	if _, _, err := wk.PageStore().Read(context.Background(), old+"/plan"); err == nil {
		t.Errorf("%s/plan is still found", old)
	}
}

// spaceMoveMakePrivate: Make private of dev by alice, asked and said yes
// to.
func spaceMoveMakePrivate(t *testing.T, wk *spacesTestWiki) error {
	t.Helper()
	alice := access.AsUser("alice")
	alice.Under = wk.LatestSettings()
	var err error
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		err = wk.MakePrivateOp(ph, alice, "dev", wk.MakePrivateYes(alice, "dev"))
	})
	return err
}

// spaceMoveShare: Share… of alice's private space, with herself alone,
// asked and said yes to.
func spaceMoveShare(t *testing.T, wk *spacesTestWiki, space string) error {
	t.Helper()
	return spaceMoveShareWith(t, wk, space, nil)
}

// spaceMoveShareWith: spaceMoveShare with entries on the list.
func spaceMoveShareWith(t *testing.T, wk *spacesTestWiki, space string, entries []people.SpaceEntry) error {
	t.Helper()
	alice := access.AsUser("alice")
	alice.Under = wk.LatestSettings()
	var err error
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		_, err = wk.SharePrivateOp(ph, alice, space, "", "", entries, "")
		var ask *shared.AskError
		if errors.As(err, &ask) {
			_, err = wk.SharePrivateOp(ph, alice, space, "", "", entries, ask.Digest())
		}
	})
	return err
}

// Make private renames dev's folder with its repository: its history
// goes along with one commit more, the list and the table name the new
// key only, and the made file is kept ended = private (its take-back:
// spacetakeback_test.go).
func TestSpaceMoveMakePrivate(t *testing.T) {
	wk := spaceMoveWiki(t)
	was := strings.Count(spaceMoveGit(t, wk, "dev", "log", "--format=%s"), "\n") + 1
	if err := spaceMoveMakePrivate(t, wk); err != nil {
		t.Fatal(err)
	}
	spaceMoveAt(t, wk, "dev", "~/alice/dev", was)
	if got := spaceMoveGit(t, wk, "~/alice/dev", "log", "-1", "--format=%an %s"); !strings.HasSuffix(got, "Make this space private") {
		t.Errorf("the own commit: %q", got)
	}
	if text, err := os.ReadFile(wk.StatePath(people.SpaceFilesDir, "dev")); err != nil || !strings.Contains(string(text), people.EndedPrivate) {
		t.Errorf("dev's file: %q, %v", text, err)
	}
	spaceMoveElsewhereAt(t, wk, "dev", "~/alice/dev",
		"[[tasks: list=private/dev/board]] [[tasks: list=private/garden/todo]] [t](/tasks?list=private/dev/board)\n",
		"[[tasks: list=board]] [[tasks: list=board]]\n")
	spaceMoveListAt(t, wk, taskmodel.PrivateSpaceOwner("alice", "dev"), "board", nil, "", nil, "~/alice/dev")
	if w := wk.WatchesOf("alice"); len(w.Lists) != 1 || w.Lists[shared.ListFollowKey(taskmodel.PrivateSpaceOwner("alice", "dev"), "board")] == "" {
		t.Errorf("alice's follows: %v", w.Lists)
	}
}

// Share… renames alice's garden into the made space garden: one commit
// more, the home made a made space's, the private file gone, the made
// file written.
func TestSpaceMoveShare(t *testing.T) {
	wk := spaceMoveWiki(t)
	was := strings.Count(spaceMoveGit(t, wk, "~/alice/garden", "log", "--format=%s"), "\n") + 1
	if err := spaceMoveShare(t, wk, "garden"); err != nil {
		t.Fatal(err)
	}
	spaceMoveAt(t, wk, "~/alice/garden", "garden", was)
	if text, _, err := wk.PageStore().Read(context.Background(), "garden/index"); err != nil || text != spaceHomeText("Garden") {
		t.Errorf("the home: %q, %v", text, err)
	}
	if _, err := os.Stat(wk.StatePath(people.SpaceFilesDir, "~alice", "garden")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the private file: %v", err)
	}
	if _, err := os.Stat(wk.StatePath(people.SpaceFilesDir, "garden")); err != nil {
		t.Errorf("the made file: %v", err)
	}
	spaceMoveElsewhereAt(t, wk, "~/alice/garden", "garden",
		"[[tasks: list=dev/board]] [[tasks: list=garden/todo]] [t](/tasks?list=dev/board)\n", "[[tasks: list=todo]]\n")
	spaceMoveListAt(t, wk, taskmodel.SpaceOwner("garden"), "todo", []string{"alice"}, "alice", nil, "garden")
	// A private space of the old name is made anew, its repository fresh.
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.MakePrivateSpaceOp(ph, access.AsUser("alice"), "garden", "Garden again"); err != nil {
			t.Fatal(err)
		}
	})
	text := "# Again\n"
	if _, err := wk.Land(store.Landing{User: "alice", Message: "Write again", Writes: []storage.Write{{Rel: "~/alice/garden/again.md", Text: &text}}}); err != nil {
		t.Fatal(err)
	}
	if got := spaceMoveGit(t, wk, "~/alice/garden", "log", "--format=%s"); strings.Contains(got, "plan.md") {
		t.Errorf("the new private garden's history holds the shared one's: %s", got)
	}
	if keys := spaceMoveListed(t, wk); !slices.Contains(keys, "~/alice/garden") || !slices.Contains(keys, "garden") {
		t.Errorf("repositories after the new private garden: %v", keys)
	}
}

// A move stopped after "renamed" or after "own" is kept, and finished by
// the start (FinishSpaceMove) from the stage it reached.
func TestSpaceMoveStopsFinishedByAStart(t *testing.T) {
	for _, stage := range []string{store.SpaceStageRenamed, store.SpaceStageOwn} {
		t.Run(stage, func(t *testing.T) {
			wk := spaceMoveWiki(t)
			was := strings.Count(spaceMoveGit(t, wk, "dev", "log", "--format=%s"), "\n") + 1
			stop := errors.New("stopped by the test")
			spacesSet(t, &spaceMoving, func(at string) error {
				if at == stage {
					return stop
				}
				return nil
			})
			if err := spaceMoveMakePrivate(t, wk); !errors.Is(err, stop) {
				t.Fatalf("the move: %v", err)
			}
			if open, err := wk.OpenSpaceIntents(); err != nil || len(open) != 1 || open[0].Stage != stage {
				t.Fatalf("after the stop: %+v, %v", open, err)
			}
			spaceMoving = nil
			wk.WithPagesLocked(wk.FinishSpaceMove)
			spaceMoveAt(t, wk, "dev", "~/alice/dev", was)
		})
	}
}

// spaceMoveBeside: Make private of dev run while beside runs in a loop
// until it ends; both must end within 30 seconds (no lock taken out of
// order: design N1), and the move succeed.
func spaceMoveBeside(t *testing.T, wk *spacesTestWiki, beside func(i int) error) {
	t.Helper()
	done := make(chan struct{})
	besideErr := make(chan error, 1)
	go func() {
		for i := 0; ; i++ {
			select {
			case <-done:
				besideErr <- nil
				return
			default:
			}
			if err := beside(i); err != nil {
				besideErr <- err
				return
			}
		}
	}()
	errc := make(chan error, 1)
	go func() { errc <- spaceMoveMakePrivate(t, wk) }()
	select {
	case err := <-errc:
		close(done)
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the move beside the loop hangs")
	}
	select {
	case err := <-besideErr:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the loop beside the move hangs")
	}
}

// A reload of the settings running beside the move, each time with the
// settings file changed past Zonewiki (so the reload puts settings in
// effect, and its SettingsTaken seeds tabs under the task lock), neither
// hangs nor is lost: the move takes ReloadMu above the task lock, as the
// reload does.
func TestSpaceMoveBesideAReload(t *testing.T) {
	wk := spaceMoveWiki(t)
	config := wk.Store.ConfigPath()
	text, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	spaceMoveBeside(t, wk, func(i int) error {
		if err := os.WriteFile(config, fmt.Appendf(slices.Clip(text), "\n# %d\n", i), 0o600); err != nil {
			return err
		}
		wk.ReloadSettings()
		return nil
	})
}

// Task writes, the first making bob's store (his first task, its store
// made on its first write, under the task lock and CommitMu), beside the
// move neither hang nor fail (design N1's order), and the store is made.
func TestSpaceMoveBesideAStoreMade(t *testing.T) {
	wk := spaceMoveWiki(t)
	before := spaceMoveListed(t, wk)
	spaceMoveBeside(t, wk, func(i int) error {
		data := jsonobj.Obj{}
		data.Set("title", fmt.Sprintf("oil %d", i))
		_, err := wk.Tasks.CreateTask(access.AsUser("bob"), data, commitwords.TaskCreated.Say())
		return err
	})
	if after := spaceMoveListed(t, wk); !slices.ContainsFunc(after, func(k string) bool { return strings.HasPrefix(k, "~/bob") && !slices.Contains(before, k) }) {
		t.Errorf("bob's task made no store: %v, before %v", after, before)
	}
}

// On git no past is anyone's own at a place that is no one's: a private
// space's went with its folder (Share…), or is closed with it (Remove),
// as before (SeesOwnPast is for a wiki kept whole).
func TestSpaceMoveLeavesNoPastOnGit(t *testing.T) {
	alice := access.AsUser("alice")
	for name, leave := range map[string]func(t *testing.T, wk *spacesTestWiki){
		"shared": func(t *testing.T, wk *spacesTestWiki) {
			if err := spaceMoveShare(t, wk, "garden"); err != nil {
				t.Fatal(err)
			}
		},
		"removed": func(t *testing.T, wk *spacesTestWiki) {
			if err := os.Remove(wk.StatePath(people.SpaceFilesDir, "~alice", "garden")); err != nil {
				t.Fatal(err)
			}
			wk.TakeSpacesNow()
		},
	} {
		t.Run(name, func(t *testing.T) {
			wk := spaceMoveWiki(t)
			if !wk.SeesPast(&shared.Req{User: alice}, "~/alice/garden/plan") {
				t.Fatal("alice doesn't see her private page's past")
			}
			leave(t, wk)
			if wk.SeesPast(&shared.Req{User: alice}, "~/alice/garden/plan") || wk.SeesOwnPast(alice, "~/alice/garden/plan.md") {
				t.Error("a past shown on git at a place that is no one's")
			}
			deleted, err := wk.DeletedPagesFor(&shared.Req{User: alice})
			if err != nil {
				t.Error(err)
			}
			for _, p := range deleted {
				if strings.HasPrefix(p.Slug, "~/alice/garden/") {
					t.Errorf("Deleted Pages lists %s", p.Slug)
				}
			}
		})
	}
}
