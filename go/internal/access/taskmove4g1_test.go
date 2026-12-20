package access

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/history"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// taskMove4g1Access: an Access on two roots, the stores main and dev
// (Data/main, Data/dev under place.SpaceStores, each its own repository),
// alice in the group dev, bob in none; the shared tasks s1 and m1 kept in
// main's file, written by alice. Skipped without git, or where the wiki
// is kept in another store (one store whole).
func taskMove4g1Access(t *testing.T) *Access {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil || store.OpenerInUse() != nil {
		t.Skip("no git, or the wiki kept in another store")
	}
	ac := testAccess(t, map[string]string{"main/a": "# A\n", "dev/b": "# B\n"})
	withGroups(t, ac, nil, "alice:dev", "bob")
	ac.SplitStores(place.SpaceStores, []storage.StoreKey{"main", "dev"})
	ac.Cfg.Caps.History = true
	mustDo(t, ac.GitSetup())
	ac.HistoryKeys() // the pages opened: a landing asks them
	mustDo(t, taskMove4g1Write(ac, taskmodel.SharedOwner(), "Moves"))
	return ac
}

// taskMove4g1Write: s1 (shared) and m1 (owner's, titled title) written
// by alice.
func taskMove4g1Write(ac *Access, owner Owner, title string) error {
	ac.TaskFiles.Lock()
	defer ac.TaskFiles.Unlock()
	return ac.TaskFiles.WriteOpenLocked(AsUser("alice"), []*Task{
		{ID: "s1", Title: "Stays", Owner: taskmodel.SharedOwner()}, {ID: "m1", Title: title, Owner: owner},
	}, "Move task to another space")
}

// taskMove4g1Ids: the ids of the tasks the wiki file rel holds ("" for
// no file), in their order.
func taskMove4g1Ids(t *testing.T, ac *Access, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(ac.Cfg.Data, filepath.FromSlash(rel)))
	if errors.Is(err, os.ErrNotExist) {
		return ""
	}
	mustDo(t, err)
	tasks, ok := taskmodel.Parse(b)
	if !ok {
		t.Fatalf("%s: not a task file", rel)
	}
	var ids []string
	for _, task := range tasks {
		ids = append(ids, task.ID)
	}
	return strings.Join(ids, " ")
}

// taskMove4g1Git: git's output in the store key's repository.
func taskMove4g1Git(t *testing.T, ac *Access, key string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", filepath.Join(ac.Cfg.Data, key)}, args...)...).Output()
	mustDo(t, err)
	return strings.TrimSpace(string(out))
}

// taskMove4g1Lists: the tasks who lists, as "id owner".
func taskMove4g1Lists(ac *Access, who string) []string {
	var out []string
	for _, task := range ac.TaskFiles.Open(AsUser(who)) {
		out = append(out, task.ID+" "+task.Owner.String())
	}
	return out
}

// A task moved from the shared tasks (main) to dev's lands as a sequence:
// dev's file gains it in a commit of dev's, then main's loses it in one
// of main's, both said in the write's words, marked with one Zone-Move id
// and naming the task it changed (retitled), neither naming the other store's files; the
// intent gone after. Alice lists m1 once, dev's; bob, in no group, no
// longer sees it.
func TestTaskMovedAcrossStoresGainThenLoss(t *testing.T) {
	ac := taskMove4g1Access(t)
	dev := taskmodel.SpaceOwner("dev").String()
	var landed []string
	ac.Steps = func(step store.Step, l store.Landing) error {
		if step == store.StepPart {
			landed = append(landed, l.Writes[0].Rel)
		}
		return nil
	}
	mustDo(t, taskMove4g1Write(ac, taskmodel.SpaceOwner("dev"), "Moved and retitled"))
	if want := []string{"dev/_tasks/tasks.json", "main/_tasks/tasks.json"}; !slices.Equal(landed, want) {
		t.Errorf("parts landed %q, want dev's gain, then main's loss", landed)
	}
	if got := taskMove4g1Ids(t, ac, "dev/_tasks/tasks.json"); got != "m1" {
		t.Errorf("dev's file holds %q", got)
	}
	if got := taskMove4g1Ids(t, ac, "main/_tasks/tasks.json"); got != "s1" {
		t.Errorf("main's file holds %q", got)
	}
	var ids []string
	for _, key := range []string{"dev", "main"} {
		msg := taskMove4g1Git(t, ac, key, "log", "-1", "--format=%B")
		m := history.CommitMarkOfMessage(msg)
		if !strings.HasPrefix(msg, "Move task to another space\n") || m.Move == "" || !strings.Contains(msg, "\nTask: m1") {
			t.Errorf("%s's commit %q: want the write's words, a Zone-Move mark and the task m1", key, msg)
		}
		if other := map[string]string{"dev": "main/", "main": "dev/"}[key]; strings.Contains(msg, other) {
			t.Errorf("%s's commit names %s: %q", key, other, msg)
		}
		ids = append(ids, m.Move)
	}
	if ids[0] != ids[1] {
		t.Errorf("the parts' marks %q differ", ids)
	}
	if es := taskMove4g1Intents(t, ac); len(es) > 0 {
		t.Errorf("an intent left: %v", es)
	}
	if got := taskMove4g1Lists(ac, "alice"); !slices.Equal(got, []string{"s1 " + taskmodel.SharedOwner().String(), "m1 " + dev}) {
		t.Errorf("alice lists %q", got)
	}
	if got := taskMove4g1Lists(ac, "bob"); !slices.Equal(got, []string{"s1 " + taskmodel.SharedOwner().String()}) {
		t.Errorf("bob lists %q", got)
	}
}

// A task move across stores stopped after dev's gain landed (a kill
// between the rounds) leaves m1 in both files, never in none: alice,
// who sees both owners, lists it twice, once as each's; bob, who sees
// main only, once, main's copy, as before the move. The start finishes
// it forward: main's loss landed, m1 in dev's file alone.
func TestTaskMoveStopBetweenRoundsInBothNeverNone(t *testing.T) {
	ac := taskMove4g1Access(t)
	killed := errors.New("killed")
	ac.Steps = func(step store.Step, _ store.Landing) error {
		if step == store.StepPart {
			return killed
		}
		return nil
	}
	if err := taskMove4g1Write(ac, taskmodel.SpaceOwner("dev"), "Moves"); !errors.Is(err, killed) {
		t.Fatalf("the move answers %v, want it stopped", err)
	}
	if dev, main := taskMove4g1Ids(t, ac, "dev/_tasks/tasks.json"), taskMove4g1Ids(t, ac, "main/_tasks/tasks.json"); dev != "m1" || main != "s1 m1" {
		t.Errorf("stopped: dev's file holds %q, main's %q; want m1 in both", dev, main)
	}
	shared, dev := taskmodel.SharedOwner().String(), taskmodel.SpaceOwner("dev").String()
	if got := taskMove4g1Lists(ac, "alice"); !slices.Equal(got, []string{"s1 " + shared, "m1 " + shared, "m1 " + dev}) {
		t.Errorf("alice lists %q, want m1 as each owner's", got)
	}
	if got := taskMove4g1Lists(ac, "bob"); !slices.Equal(got, []string{"s1 " + shared, "m1 " + shared}) {
		t.Errorf("bob lists %q, want main's copy", got)
	}
	ac.Steps = nil
	if es := taskMove4g1Intents(t, ac); len(es) != 1 {
		t.Errorf("intents %v before the start, want the stopped one", es)
	}
	mustDo(t, ac.FinishSequences(t.Context()))
	if es := taskMove4g1Intents(t, ac); len(es) > 0 {
		t.Errorf("an intent left after the start: %v", es)
	}
	if dev, main := taskMove4g1Ids(t, ac, "dev/_tasks/tasks.json"), taskMove4g1Ids(t, ac, "main/_tasks/tasks.json"); dev != "m1" || main != "s1" {
		t.Errorf("after the start: dev's file holds %q, main's %q", dev, main)
	}
	if got := taskMove4g1Lists(ac, "alice"); !slices.Equal(got, []string{"s1 " + shared, "m1 " + dev}) {
		t.Errorf("after the start alice lists %q", got)
	}
}

// A task move across stores whose old file changed between the rounds
// (a hand edit of main's file after dev's gain landed) is made in part,
// m1 in dev's file and main's as the edit left it, the intent kept for
// an admin; it answers as not saved (taskfiles.ErrChanged, never
// pagefiles.WrittenAnyway): which copy a later write keeps is not the
// move's to say (main's, the first owner's, is the one a write reads),
// so the move is made again, and lands: m1 in dev's file alone, as the
// move titles it (review 1 M1).
func TestTaskMoveLossChangedMeanwhileNotSaved(t *testing.T) {
	ac := taskMove4g1Access(t)
	edited := filepath.Join(ac.Cfg.Data, "main", "_tasks", "tasks.json")
	ac.Steps = func(step store.Step, _ store.Landing) error {
		if step == store.StepPart && taskMove4g1Ids(t, ac, "dev/_tasks/tasks.json") == "m1" {
			b, err := os.ReadFile(edited)
			mustDo(t, err)
			mustDo(t, os.WriteFile(edited, append(b, '\n'), 0o644))
			ac.Steps = nil
		}
		return nil
	}
	err := taskMove4g1Write(ac, taskmodel.SpaceOwner("dev"), "Moved and retitled")
	if !errors.Is(err, taskfiles.ErrChanged) || pagefiles.WrittenAnyway(err) {
		t.Fatalf("the move answers %v, want it not saved", err)
	}
	if dev, main := taskMove4g1Ids(t, ac, "dev/_tasks/tasks.json"), taskMove4g1Ids(t, ac, "main/_tasks/tasks.json"); dev != "m1" || main != "s1 m1" {
		t.Errorf("dev's file holds %q, main's %q; want m1 in both", dev, main)
	}
	if es := taskMove4g1Intents(t, ac); len(es) != 1 {
		t.Errorf("intents %v, want the one left kept", es)
	}
	mustDo(t, taskMove4g1Write(ac, taskmodel.SpaceOwner("dev"), "Moved and retitled"))
	if dev, main := taskMove4g1Ids(t, ac, "dev/_tasks/tasks.json"), taskMove4g1Ids(t, ac, "main/_tasks/tasks.json"); dev != "m1" || main != "s1" {
		t.Errorf("made again: dev's file holds %q, main's %q", dev, main)
	}
	if m1 := ac.TaskFiles.Find("m1"); m1 == nil || m1.Owner != taskmodel.SpaceOwner("dev") || m1.Title != "Moved and retitled" {
		t.Errorf("made again: m1 read as %+v", m1)
	}
}

// A task move across stores whose loss in main fails for another reason
// than a change (main's folder unwritable after dev's gain landed:
// nothing placed, pending for the start) answers as not saved
// (taskfiles.ErrChanged, never pagefiles.WrittenAnyway): m1 sits in both
// files until the start, and a write before it reads main's copy (review
// 2 M2). The move made again, with s1 retitled beside it, lands: m1 in
// dev's file alone, as the move titles it; the start after it lands
// nothing over that write, no copy back in main, s1 as retitled (main's
// part judged left: its file is no longer as the part read it).
func TestTaskMoveLossPendingNotSavedThenMadeAgain(t *testing.T) {
	ac := taskMove4g1Access(t)
	dir := filepath.Join(ac.Cfg.Data, "main", "_tasks")
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
	ac.Steps = func(step store.Step, _ store.Landing) error {
		if step == store.StepPart && taskMove4g1Ids(t, ac, "dev/_tasks/tasks.json") == "m1" {
			mustDo(t, os.Chmod(dir, 0o555))
			ac.Steps = nil
		}
		return nil
	}
	err := taskMove4g1Write(ac, taskmodel.SpaceOwner("dev"), "Moved and retitled")
	mustDo(t, os.Chmod(dir, 0o755))
	if !errors.Is(err, taskfiles.ErrChanged) || pagefiles.WrittenAnyway(err) {
		t.Fatalf("the move answers %v, want it not saved", err)
	}
	if dev, main := taskMove4g1Ids(t, ac, "dev/_tasks/tasks.json"), taskMove4g1Ids(t, ac, "main/_tasks/tasks.json"); dev != "m1" || main != "s1 m1" {
		t.Errorf("dev's file holds %q, main's %q; want m1 in both", dev, main)
	}
	if es := taskMove4g1Intents(t, ac); len(es) != 1 {
		t.Errorf("intents %v, want the pending one", es)
	}
	ac.TaskFiles.Lock()
	err = ac.TaskFiles.WriteOpenLocked(AsUser("alice"), []*Task{
		{ID: "s1", Title: "Stays, retitled", Owner: taskmodel.SharedOwner()}, {ID: "m1", Title: "Moved and retitled", Owner: taskmodel.SpaceOwner("dev")},
	}, "Move task to another space")
	ac.TaskFiles.Unlock()
	mustDo(t, err)
	check := func(when string) {
		t.Helper()
		if dev, main := taskMove4g1Ids(t, ac, "dev/_tasks/tasks.json"), taskMove4g1Ids(t, ac, "main/_tasks/tasks.json"); dev != "m1" || main != "s1" {
			t.Errorf("%s: dev's file holds %q, main's %q", when, dev, main)
		}
		if m1 := ac.TaskFiles.Find("m1"); m1 == nil || m1.Owner != taskmodel.SpaceOwner("dev") || m1.Title != "Moved and retitled" {
			t.Errorf("%s: m1 read as %+v", when, m1)
		}
		if s1 := ac.TaskFiles.Find("s1"); s1 == nil || s1.Title != "Stays, retitled" {
			t.Errorf("%s: s1 read as %+v", when, s1)
		}
	}
	check("made again")
	mustDo(t, ac.FinishSequences(t.Context()))
	check("after the start")
	if es := taskMove4g1Intents(t, ac); len(es) != 1 {
		t.Errorf("intents %v after the start, want main's part left (its file changed by the write made again), kept for an admin", es)
	}
}

// Each store's commit of a task move across stores names in its Task
// trailers only the tasks whose old or new copy is in its files (design
// 13.11): dev's gain m1 alone, main's loss m1 and s1, retitled in the
// same write (review 1 L1).
func TestTaskMoveAcrossStoresTrailersPerPart(t *testing.T) {
	ac := taskMove4g1Access(t)
	ac.TaskFiles.Lock()
	err := ac.TaskFiles.WriteOpenLocked(AsUser("alice"), []*Task{
		{ID: "s1", Title: "Stays, retitled", Owner: taskmodel.SharedOwner()}, {ID: "m1", Title: "Moved", Owner: taskmodel.SpaceOwner("dev")},
	}, "Move task to another space")
	ac.TaskFiles.Unlock()
	mustDo(t, err)
	trailers := func(key string) []string {
		var out []string
		for _, line := range strings.Split(taskMove4g1Git(t, ac, key, "log", "-1", "--format=%B"), "\n") {
			if strings.HasPrefix(line, "Task: ") {
				out = append(out, line)
			}
		}
		return out
	}
	if got := trailers("dev"); !slices.Equal(got, []string{"Task: m1"}) {
		t.Errorf("dev's commit names %q, want m1 alone", got)
	}
	if got := trailers("main"); !slices.Equal(got, []string{"Task: s1", "Task: m1"}) {
		t.Errorf("main's commit names %q, want s1 and m1", got)
	}
}

// A task landing across stores whose later part, which holds a list's
// registry, is refused (dev's task file made meanwhile, after main's
// registry landed) counts as landed only the registries of the parts
// that landed (review 1 L2): dev's, never on disk, isn't dropped as
// landed but lands alone, as a refused landing's registries do; the
// write answers as not saved (taskfiles.ErrChanged).
func TestTaskMoveRefusedPartKeepsItsRegistry(t *testing.T) {
	ac := taskMove4g1Access(t)
	x1 := &Task{ID: "x1", Title: "Dev's", Owner: taskmodel.SpaceOwner("dev")}
	ac.TaskFiles.Lock()
	mustDo(t, ac.TaskFiles.WriteOpenLocked(AsUser("alice"), []*Task{
		{ID: "s1", Title: "Stays", Owner: taskmodel.SharedOwner()}, {ID: "m1", Title: "Moves", Owner: taskmodel.SharedOwner()}, x1,
	}, "Add a task"))
	ac.TaskFiles.Unlock()
	devTasks := filepath.Join(ac.Cfg.Data, "dev", "_tasks", "tasks.json")
	ac.Steps = func(step store.Step, l store.Landing) error {
		if step == store.StepPart && l.Writes[0].Rel == "main/_tasks/lists.json" {
			b, err := os.ReadFile(devTasks)
			mustDo(t, err)
			mustDo(t, os.WriteFile(devTasks, append(b, '\n'), 0o644))
		}
		return nil
	}
	ac.TaskFiles.Lock()
	var paths []string
	for _, o := range []Owner{taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev")} {
		p, err := ac.TaskFiles.WriteListsOf(o, &taskfiles.Registry{Lists: []*taskfiles.List{{Name: "weed"}}})
		mustDo(t, err)
		paths = append(paths, p...)
	}
	err := ac.TaskFiles.WriteOpenLocked(AsUser("alice"), []*Task{
		{ID: "s1", Title: "Stays", Owner: taskmodel.SharedOwner()}, {ID: "m1", Title: "Moves", Owner: taskmodel.SpaceOwner("dev")}, x1,
	}, "Move task to another space", paths...)
	ac.TaskFiles.Unlock()
	if !errors.Is(err, taskfiles.ErrChanged) || pagefiles.WrittenAnyway(err) {
		t.Errorf("the write answers %v, want it not saved", err)
	}
	for _, p := range paths {
		if b, err := os.ReadFile(p); err != nil || !strings.Contains(string(b), "weed") {
			t.Errorf("the registry %s holds %q (%v), want the list weed", p, b, err)
		}
	}
	if out := taskMove4g1Git(t, ac, "dev", "status", "--porcelain"); strings.Contains(out, "lists") {
		t.Errorf("dev's registry not committed: %q", out)
	}
}

// A task landing across stores whose later part, which holds a list's
// registry, fails for another reason than a change (its folder
// unwritable: nothing placed, pending for the start) keeps that registry
// in the part, for the start, never landed alone now (review 2 L4): one
// landed alone would fail the part's Expect at the start, the loss left,
// the moved task in both files for good. The start lands the part whole:
// each registry holds the list, each store's files committed, m1 in
// dev's file alone, no intent left.
func TestTaskMovePendingPartLandsItsRegistryAtTheStart(t *testing.T) {
	ac := taskMove4g1Access(t)
	var blocked string
	t.Cleanup(func() {
		if blocked != "" {
			os.Chmod(blocked, 0o755)
		}
	})
	ac.Steps = func(step store.Step, l store.Landing) error {
		if step == store.StepPart && blocked == "" {
			other := map[string]string{"main": "dev", "dev": "main"}[strings.SplitN(l.Writes[0].Rel, "/", 2)[0]]
			blocked = filepath.Join(ac.Cfg.Data, other, "_tasks")
			if _, err := os.Stat(blocked); errors.Is(err, fs.ErrNotExist) {
				blocked = filepath.Dir(blocked) // its folder not there yet: its store's
			}
			mustDo(t, os.Chmod(blocked, 0o555))
		}
		return nil
	}
	land := ac.TaskFiles.Land
	ac.TaskFiles.Land = func(user, message string, tasks taskfiles.Touches, l storage.Landing) (storage.Landed, error) {
		if blocked != "" {
			mustDo(t, os.Chmod(blocked, 0o755)) // only the part fails: a landing of its registry alone would land
		}
		return land(user, message, tasks, l)
	}
	ac.TaskFiles.Lock()
	var paths []string
	for _, o := range []Owner{taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev")} {
		p, err := ac.TaskFiles.WriteListsOf(o, &taskfiles.Registry{Lists: []*taskfiles.List{{Name: "weed"}}})
		mustDo(t, err)
		paths = append(paths, p...)
	}
	err := ac.TaskFiles.WriteOpenLocked(AsUser("alice"), []*Task{
		{ID: "s1", Title: "Stays", Owner: taskmodel.SharedOwner()}, {ID: "m1", Title: "Moves", Owner: taskmodel.SpaceOwner("dev")},
	}, "Move task to another space", paths...)
	ac.TaskFiles.Unlock()
	ac.Steps, ac.TaskFiles.Land = nil, land
	if blocked != "" {
		mustDo(t, os.Chmod(blocked, 0o755))
	}
	if blocked == "" || !errors.Is(err, taskfiles.ErrChanged) || pagefiles.WrittenAnyway(err) {
		t.Fatalf("the write answers %v (blocked %q), want a later part pending, not saved", err, blocked)
	}
	mustDo(t, ac.FinishSequences(t.Context()))
	if es := taskMove4g1Intents(t, ac); len(es) > 0 {
		t.Errorf("intents %v after the start, want the part landed", es)
	}
	if dev, main := taskMove4g1Ids(t, ac, "dev/_tasks/tasks.json"), taskMove4g1Ids(t, ac, "main/_tasks/tasks.json"); dev != "m1" || main != "s1" {
		t.Errorf("after the start: dev's file holds %q, main's %q", dev, main)
	}
	for _, p := range paths {
		if b, err := os.ReadFile(p); err != nil || !strings.Contains(string(b), "weed") {
			t.Errorf("the registry %s holds %q (%v), want the list weed", p, b, err)
		}
	}
	for _, key := range []string{"main", "dev"} {
		if out := taskMove4g1Git(t, ac, key, "status", "--porcelain"); out != "" {
			t.Errorf("%s not committed: %q", key, out)
		}
	}
}

// taskMove4g1Intents: the open sequences' intents (store's folder
// "sequences" in the wiki's state), none where the folder is missing.
func taskMove4g1Intents(t *testing.T, ac *Access) []os.DirEntry {
	t.Helper()
	es, err := os.ReadDir(ac.StatePath("sequences"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return es
}
