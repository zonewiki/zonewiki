package content

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/branchlocktest"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
)

// tagRenameStoresWiki: content on the stores main and dev (each its own
// repository holding its first commit), each with a page
// showing the tag #old and a task of its space's tagged old (t-main,
// t-dev); alice in dev. Skipped on another store, which is never
// split.
func tagRenameStoresWiki(t *testing.T) *Content {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil || storetest.KeptWhole() {
		t.Skip("no git, or the wiki kept in another store")
	}
	embed := "\n\n[[tasks: tag=old]]\n"
	cn := testContent(t, map[string]string{"main/a": "# A" + embed, "dev/b": "# B" + embed})
	for key, id := range map[string]string{"main": "t-main", "dev": "t-dev"} {
		p := filepath.Join(cn.Cfg.Data, key, "_tasks", "tasks.json")
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		task := &access.Task{ID: id, Title: "Do " + id, Tags: []string{"old"}, CreatedAt: "2026-01-02T10:00:00"}
		if err := taskfiles.Write(p, []*access.Task{task}, false); err != nil {
			t.Fatal(err)
		}
	}
	accesstest.Groups(t, cn.Access, nil, "alice:dev") // alice's own space a store too: her files are read
	storetest.GitOn(t, cn.Store)
	return cn
}

// tagRenameStoresHead: the newest change of the store key, its message.
func tagRenameStoresHead(t *testing.T, cn *Content, key storage.StoreKey) string {
	t.Helper()
	h, err := cn.HistoryIn(key)
	if err != nil {
		t.Fatal(err)
	}
	v, err := h.Head(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	c, err := h.Change(context.Background(), v)
	if err != nil {
		t.Fatal(err)
	}
	return c.Author + "|" + c.Message
}

// tagRenameStoresRenamed: whether the page and the task file of the store
// key hold the new tag, and no longer the old.
func tagRenameStoresRenamed(t *testing.T, cn *Content, key, page string) bool {
	t.Helper()
	text := plaintest.FileText(t, filepath.Join(cn.Cfg.Data, key, page+".md"))
	tasks := plaintest.FileText(t, filepath.Join(cn.Cfg.Data, key, "_tasks", "tasks.json"))
	return strings.Contains(text, "tag=new") && !strings.Contains(text, "tag=old") &&
		strings.Contains(tasks, `"new"`) && !strings.Contains(tasks, `"old"`)
}

// tagRenameStoresMarked: both stores' newest changes are alice's rename,
// in its own words, marked Zone-Step with one id, each naming only its
// own store's task (and no space's name); the sequence's folder gone.
func tagRenameStoresMarked(t *testing.T, cn *Content) {
	t.Helper()
	ids := map[string]bool{}
	for key, task := range map[storage.StoreKey][2]string{"main": {"t-main", "t-dev"}, "dev": {"t-dev", "t-main"}} {
		got := tagRenameStoresHead(t, cn, key)
		if !strings.HasPrefix(got, "alice|"+commitwords.TagRenamed.Words("old", "new")) ||
			!strings.Contains(got, "Task: "+task[0]) || strings.Contains(got, task[1]) ||
			strings.Contains(got, "main/") || strings.Contains(got, "dev/") {
			t.Errorf("the change of %s:\n%s", key, got)
		}
		_, msg, _ := strings.Cut(got, "|")
		m := history.CommitMarkOfMessage(msg)
		if m.Step == "" || m.Move != "" {
			t.Errorf("the change of %s isn't marked Zone-Step alone: %+v", key, m)
		}
		ids[m.Step] = true
	}
	if len(ids) != 1 {
		t.Errorf("the parts are marked with ids %v, not one", ids)
	}
	if open := tagRenameStoresIntents(t, cn); open != 0 {
		t.Errorf("%d records there", open)
	}
}

// tagRenameStoresIntents: how many records .zone/sequences holds.
func tagRenameStoresIntents(t *testing.T, cn *Content) int {
	t.Helper()
	es, err := os.ReadDir(cn.StatePath("sequences"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return len(es)
}

// A tag's rename over the main space and dev, each kept in a store of
// its own, lands a sequence: one change in each store, both gaining (a
// rewrite), in the rename's words, marked Zone-Step with one id, each
// naming only its own store's tasks; what the user is told counts both.
func TestTagRenameAcrossStores(t *testing.T) {
	cn := tagRenameStoresWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	done, err := cn.RenameTagOp(ph, access.AsUser("alice"), "old", "new", false, "")
	if err != nil {
		t.Fatal(err)
	}
	if done.Tasks != 2 || len(done.Pages) != 2 || done.Commits != 2 || done.InPart != "" {
		t.Errorf("the rename says %+v", done)
	}
	for key, page := range map[string]string{"main": "a", "dev": "b"} {
		if !tagRenameStoresRenamed(t, cn, key, page) {
			t.Errorf("%s isn't renamed", key)
		}
	}
	tagRenameStoresMarked(t, cn)
}

// A kill after the rename's first part leaves it made in that store
// alone, no record kept; a start changes nothing, and the same rename made
// again, into the tag there now, lands in the other store.
func TestTagRenameKilledBetweenPartsIsMadeAgain(t *testing.T) {
	cn := tagRenameStoresWiki(t)
	killed := errors.New("killed")
	cn.Steps = func(step store.Step, _ store.Landing) error {
		if step == store.StepPart {
			return killed
		}
		return nil
	}
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.RenameTagOp(ph, access.AsUser("alice"), "old", "new", false, ""); !errors.Is(err, killed) {
		t.Fatalf("the rename, stopped after its first part: %v", err)
	}
	main, dev := tagRenameStoresRenamed(t, cn, "main", "a"), tagRenameStoresRenamed(t, cn, "dev", "b")
	if main == dev {
		t.Fatalf("after the stop main is renamed: %v, dev: %v; one of them was to be", main, dev)
	}
	cn.Steps = nil
	if err := cn.DropSequences(); err != nil {
		t.Fatal(err)
	}
	if tagRenameStoresRenamed(t, cn, "main", "a") != main || tagRenameStoresRenamed(t, cn, "dev", "b") != dev || tagRenameStoresIntents(t, cn) != 0 {
		t.Error("the start changed something, or a record is there")
	}
	if _, err := cn.RenameTagOp(ph, access.AsUser("alice"), "old", "new", true, ""); err != nil {
		t.Fatal(err)
	}
	for key, page := range map[string]string{"main": "a", "dev": "b"} {
		if !tagRenameStoresRenamed(t, cn, key, page) {
			t.Errorf("%s isn't renamed, the rename made again", key)
		}
	}
}

// A page of the second store edited by hand between the parts: that
// part is refused as changed, the first stays made. The rename answers
// as made in part, the change left (InPart), never as an error
// or as nothing written; the hand edit stays.
func TestTagRenameLaterPartChangedMadeInPart(t *testing.T) {
	cn := tagRenameStoresWiki(t)
	edited := ""
	cn.Steps = func(step store.Step, _ store.Landing) error {
		if step != store.StepPart || edited != "" {
			return nil
		}
		for key, page := range map[string]string{"main": "a", "dev": "b"} {
			if p := filepath.Join(cn.Cfg.Data, key, page+".md"); strings.Contains(plaintest.FileText(t, p), "tag=old") {
				edited = p
				if err := os.WriteFile(p, []byte("# By hand\n\n[[tasks: tag=old]]\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
		}
		return nil
	}
	ph := sharedtest.HoldPages(t, cn)
	done, err := cn.RenameTagOp(ph, access.AsUser("alice"), "old", "new", false, "")
	if err != nil || done == nil || done.InPart != storage.LeftOldChanged {
		t.Fatalf("the rename, its second part refused: %+v, %v", done, err)
	}
	if edited == "" || !strings.HasPrefix(plaintest.FileText(t, edited), "# By hand") {
		t.Errorf("the hand edit of %q isn't kept", edited)
	}
}

// A rename that would put a file git ignores is refused, nothing written in
// either store, and names the file, as alice sees dev.
func TestTagRenameNamesTheIgnoredFile(t *testing.T) {
	cn := tagRenameStoresWiki(t)
	embed := "# Late\n\n[[tasks: tag=old]]\n"
	for rel, text := range map[string]string{".gitignore": "late.md\n", "late.md": embed} {
		if err := os.WriteFile(filepath.Join(cn.Cfg.Data, "dev", rel), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_, err := cn.RenameTagOp(sharedtest.HoldPages(t, cn), access.AsUser("alice"), "old", "new", false, "")
	if re, ok := refusal.RefusalOf(err); !ok || re.Kind != refusal.RefusedConflict || !strings.Contains(err.Error(), "a .gitignore names “dev/late.md”") {
		t.Errorf("answers %v, want a refusal that names dev/late.md", err)
	}
	if tagRenameStoresRenamed(t, cn, "main", "a") || tagRenameStoresRenamed(t, cn, "dev", "b") {
		t.Error("a store is renamed")
	}
}

// Where its files lie in one store a tag's rename is one landing as before: no
// mark, no intent written.
func TestTagRenameInOneStoreUnmarked(t *testing.T) {
	t.Parallel()
	cn, _, _ := tagUndoLandingWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.RenameTagOp(ph, access.AsUser("alice"), "old", "new", false, ""); err != nil {
		t.Fatal(err)
	}
	c := accesstest.Change(t, cn.Access, accesstest.Head(t, cn.Access))
	open, _, err := cn.TaskFiles.ReadAllStrict(access.AsUser("alice"))
	if err != nil || len(open) != 1 {
		t.Fatalf("alice's tasks: %v, %v", open, err)
	}
	if want := history.WithTrailers(commitwords.TagRenamed.Say("old", "new"), history.TaskTrailers([]string{open[0].ID})); strings.TrimSuffix(c.Message, "\n") != string(want) { // git ends a message with a line break
		t.Errorf("the rename's message: %q, not %q", c.Message, want)
	}
	if _, err := os.Stat(cn.StatePath("sequences")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a sequence's folder with one store: %v", err)
	}
}

// A tag's rename whose second part is taken back in part (the store's
// ErrTakeBack) says the change left, as where a file changed: no start
// finishes it.
func TestTagRenameLaterPartTakenBackIsLeft(t *testing.T) {
	cn := tagRenameStoresWiki(t)
	cn.Steps = laterPartTakenBack
	done, err := cn.RenameTagOp(sharedtest.HoldPages(t, cn), access.AsUser("alice"), "old", "new", false, "")
	if err != nil || done == nil || done.InPart != storage.LeftUncommitted {
		t.Fatalf("the rename, its second part taken back in part: %+v, %v; want it left", done, err)
	}
}

// A tag's rename that stopped before its second store says why, and counts the
// commits made: none where its first part is the one not committed.
func TestTagRenameStoppedSaysWhy(t *testing.T) {
	for _, locked := range []bool{true, false} {
		cn := tagRenameStoresWiki(t)
		if locked {
			for _, key := range []string{"main", "dev"} {
				branchlocktest.Lock(t, filepath.Join(cn.Cfg.Data, key))
			}
		}
		cn.Steps = func(step store.Step, _ store.Landing) error {
			if step == store.StepLand {
				return errors.New("the disk is full")
			}
			return nil
		}
		done, err := cn.RenameTagOp(sharedtest.HoldPages(t, cn), access.AsUser("alice"), "old", "new", false, "")
		if want := map[bool]int{false: 1}[locked]; done == nil || done.Commits != want || done.InPart != map[bool]storage.LeftWhy{true: storage.LeftUncommitted, false: storage.LeftFailed}[locked] {
			t.Fatalf("uncommitted %t: answered %+v, want why it stopped and %d commits", locked, done, want)
		}
		if err != nil {
			t.Errorf("uncommitted %t: the error is %v", locked, err)
		}
	}
}
