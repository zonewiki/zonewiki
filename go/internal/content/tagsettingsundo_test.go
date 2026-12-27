package content

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/pages"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// tagSettingsUndoAt: the newest version of the store rel lies in.
func tagSettingsUndoAt(t *testing.T, cn *Content, rel string) storage.VersionAt {
	t.Helper()
	key, _, err := cn.HistoryOfRel(rel)
	if err != nil {
		t.Fatal(err)
	}
	return storage.VersionAt{Store: key, ID: versionsPrintedHead(t, cn, key)}
}

// tagSettingsUndoLand: rel written with text by bob, saying message; the
// version made.
func tagSettingsUndoLand(t *testing.T, cn *Content, rel, text, message string) storage.VersionAt {
	t.Helper()
	if _, err := cn.LandWrites(context.Background(), store.Landing{User: "bob", Message: commitwords.Subject(message),
		Writes: []storage.Write{{Rel: rel, Text: &text}}}); err != nil {
		t.Fatal(err)
	}
	return tagSettingsUndoAt(t, cn, rel)
}

// tagSettingsUndoTasks: the file of the list l's tasks in a space's folder.
const tagSettingsUndoTasks = "/_tasks/lists/l/tasks.json"

// tagSettingsUndoRenamed: whether the page and the task of the space key
// have the tag new; an error of t where one has it alone.
func tagSettingsUndoRenamed(t *testing.T, cn *Content, key, page string) bool {
	t.Helper()
	text, tasks := tagRenameSettingsText(t, cn, key+"/"+page+".md"), tagRenameSettingsText(t, cn, key+tagSettingsUndoTasks)
	renamed := strings.Contains(text, "tag=new")
	if renamed != strings.Contains(tasks, `"new"`) || renamed == strings.Contains(tasks, `"old"`) {
		t.Errorf("%s's page and task aren't alike:\n%s%s", key, text, tasks)
	}
	return renamed
}

// tagSettingsUndoWiki: tagRenameSettingsWiki with its registries in a
// version, as the catch-up before a rename leaves them, and each shared
// task on its list l.
func tagSettingsUndoWiki(t *testing.T) *Content {
	t.Helper()
	cn := tagRenameSettingsWiki(t)
	cn.HistoryKeys() // the pages opened: a landing asks that
	for _, rel := range tagRenameSettingsRegs {
		tagSettingsUndoLand(t, cn, rel, tagRenameSettingsText(t, cn, rel)+"\n", "Change the lists")
	}
	for _, key := range []string{"main", "dev"} {
		rel, none := key+"/_tasks/tasks.json", "[]\n"
		text := strings.Replace(tagRenameSettingsText(t, cn, rel), `"title"`, `"list": "l", "title"`, 1)
		if _, err := cn.LandWrites(context.Background(), store.Landing{User: "bob", Message: "Change the tasks",
			Writes: []storage.Write{{Rel: rel, Text: &none}, {Rel: key + tagSettingsUndoTasks, Text: &text}}}); err != nil {
			t.Fatal(err)
		}
	}
	return cn
}

// tagSettingsUndoRename: alice's rename of the tag old to name; the
// version it made in the store of each of tagRenameSettingsRegs.
func tagSettingsUndoRename(t *testing.T, ph shared.PagesHeld, cn *Content, old, name string) []storage.VersionAt {
	t.Helper()
	if done, err := cn.RenameTagOp(ph, access.AsUser("alice"), old, name, false, ""); err != nil || done.Settings == 0 {
		t.Fatalf("the rename: %+v, %v", done, err)
	}
	return tagSettingsUndoHeads(t, cn)
}

// tagSettingsUndoHeads: the newest version of the store of each of
// tagRenameSettingsRegs.
func tagSettingsUndoHeads(t *testing.T, cn *Content) (heads []storage.VersionAt) {
	t.Helper()
	for _, rel := range tagRenameSettingsRegs {
		heads = append(heads, tagSettingsUndoAt(t, cn, rel))
	}
	return heads
}

// tagSettingsUndoSince: main's registry as others changed it since the
// rename (filter: the tab's now): the list has another owner beside alice,
// a place it is shared from and no sharing, it is pinned, another list and
// tab stand beside it.
func tagSettingsUndoSince(filter string) string {
	return `{
  "lists": [
    {"name": "since", "new": "new", "owners": ["bob"]},
    {"name": "l", "home": "dev", "noshare": "true", "owners": ["bob", "alice"], "tabs": [{"name": "Since", "filter": "#new"}, {"name": "T", "filter": "` + filter + `"}]}
  ],
  "pinned": ["l"],
  "all_tabs": [{"name": "T", "filter": "#new"}]
}
`
}

// An undo puts back what the rename wrote in a registry and nothing else:
// a list's owners, its place and sharing, pins, lists and tabs of since
// stay byte for byte, by an undo of each store's part alone, of all
// together, and by the undo of the undo. The old registry is never back.
func TestATagRenamesUndoKeepsWhatElseARegistryHolds(t *testing.T) {
	alice := access.AsUser("alice")
	for _, together := range []bool{true, false} {
		cn := tagSettingsUndoWiki(t)
		ph := sharedtest.HoldPages(t, cn)
		renamed := tagSettingsUndoRename(t, ph, cn, "old", "new")
		tagSettingsUndoLand(t, cn, tagRenameSettingsRegs[0], tagSettingsUndoSince("#new"), "Change the list l")
		undo := func(versions []storage.VersionAt, filter string) {
			t.Helper()
			asks := [][]storage.VersionAt{versions}
			if !together {
				asks = [][]storage.VersionAt{versions[:1], versions[1:2], versions[2:]}
			}
			settings := 0
			for _, vs := range asks {
				if err := cn.CheckUndo(alice, vs); err != nil {
					t.Fatalf("the check: %v", err)
				}
				done, err := cn.UndoChangesOp(ph, alice, vs, "", nil)
				if err != nil {
					t.Fatal(err)
				}
				settings += done.Settings
				if said := history.UndoneSays(done); !strings.Contains(said, "for new tasks as before") {
					t.Errorf("it says %q", said)
				}
			}
			if settings != 3 {
				t.Errorf("%d settings back, not 3", settings)
			}
			if got := tagRenameSettingsText(t, cn, tagRenameSettingsRegs[0]); got != tagSettingsUndoSince(filter) {
				t.Errorf("together %v: main's registry is now:\n%s", together, got)
			}
			for _, rel := range tagRenameSettingsRegs[1:] {
				if text := tagRenameSettingsText(t, cn, rel); !strings.Contains(text, `"filter": "`+filter+`"`) {
					t.Errorf("together %v: %s:\n%s", together, rel, text)
				}
			}
			for key, page := range map[string]string{"main": "a", "dev": "b"} {
				if tagSettingsUndoRenamed(t, cn, key, page) != (filter == "#new") {
					t.Errorf("together %v: %s's page and task are not at %s", together, key, filter)
				}
			}
		}
		undo(renamed, "#old")
		undone := tagSettingsUndoHeads(t, cn)
		if said := cn.UndoneSaid(alice, "", undone[2].String()); !strings.Contains(said, "1 filter tab or setting") {
			t.Errorf("Changes says of an undo of settings alone: %q", said)
		}
		undo(undone, "#new")
		undo(tagSettingsUndoHeads(t, cn), "#old") // an undo of an undo undone
	}
}

// Two renames undone together go back to before the first; where another
// change of the tab stands between them, or a tab isn't as they left it,
// they aren't.
func TestTwoTagRenamesUndoneTogether(t *testing.T) {
	alice, own := access.AsUser("alice"), tagRenameSettingsRegs[2]
	tab := func(filter string) string {
		return `{"lists": [], "mine_tabs": [{"name": "T", "filter": "` + filter + `"}]}`
	}
	for between, want := range map[string]string{"": "#old", "#new @me": ""} {
		cn := tagSettingsUndoWiki(t)
		ph := sharedtest.HoldPages(t, cn)
		first := tagSettingsUndoRename(t, ph, cn, "old", "new")[2]
		if between != "" {
			tagSettingsUndoLand(t, cn, own, tab(between), "Change tabs")
		}
		second := tagSettingsUndoRename(t, ph, cn, "new", "newer")[2]
		before := tagRenameSettingsText(t, cn, own)
		_, err := cn.UndoChangesOp(ph, alice, []storage.VersionAt{second, first}, "", nil)
		if want == "" {
			if pe, ok := refusal.RefusalOf(err); !ok || pe.Kind != refusal.RefusedConflict || tagRenameSettingsText(t, cn, own) != before {
				t.Errorf("a change between: %v\n%s", err, tagRenameSettingsText(t, cn, own))
			}
			continue
		}
		if err != nil || !strings.Contains(tagRenameSettingsText(t, cn, own), `"filter": "`+want+`"`) {
			t.Fatalf("together: %v\n%s", err, tagRenameSettingsText(t, cn, own))
		}
		// "Undo 2 changes: …" is undone like any.
		if _, err := cn.UndoChangesOp(ph, alice, []storage.VersionAt{tagSettingsUndoAt(t, cn, own)}, "", nil); err != nil || !strings.Contains(tagRenameSettingsText(t, cn, own), "#newer") {
			t.Errorf("the undo of both undone: %v\n%s", err, tagRenameSettingsText(t, cn, own))
		}
	}
}

// An undo whose settings can't all go back is refused whole, by the check
// as by the operation, with nothing written, never answered as done: the
// tab edited, renamed, gone or there twice, its list renamed, gone or no
// longer alice's, the registry gone or unreadable. All that isn't as the
// rename left it says the same words, which name no setting.
func TestATagRenamesUndoIsWholeOrNotAtAll(t *testing.T) {
	alice, reg := access.AsUser("alice"), tagRenameSettingsRegs[0]
	list := func(name, owner, tabs string) string {
		return `{"lists": [{"name": "` + name + `", "owners": ["` + owner + `"], "tabs": [` + tabs + `]}]}`
	}
	tab := `{"name": "T", "filter": "#new"}`
	said := map[string]bool{}
	for name, now := range map[string]string{
		"the tab edited":     list("l", "alice", `{"name": "T", "filter": "#new @me"}`),
		"the tab renamed":    list("l", "alice", `{"name": "U", "filter": "#new"}`),
		"the tab gone":       list("l", "alice", ""),
		"two of its name":    list("l", "alice", tab+", "+tab),
		"the list renamed":   list("m", "alice", tab),
		"the list gone":      `{"lists": []}`,
		"the list bob's":     list("l", "bob", tab),
		"the registry gone":  "",
		"it can't be parsed": `{"lists": [`,
	} {
		cn := tagSettingsUndoWiki(t)
		tasks := "main" + tagSettingsUndoTasks // its task has another tag: the settings alone are in the way
		tagSettingsUndoLand(t, cn, tasks, strings.Replace(tagRenameSettingsText(t, cn, tasks), `"old"`, `"other"`, 1), "Change the task")
		ph := sharedtest.HoldPages(t, cn)
		version := tagSettingsUndoRename(t, ph, cn, "old", "new")[:1]
		accesstest.WriteOnDisk(t, cn.Access, reg, now)
		if now == "" {
			if err := os.Remove(filepath.Join(cn.Cfg.Data, reg)); err != nil {
				t.Fatal(err)
			}
		}
		check := cn.CheckUndo(alice, version)
		done, err := cn.UndoChangesOp(ph, alice, version, "", nil)
		if err == nil || check == nil || check.Error() != err.Error() {
			t.Errorf("%s: %+v, %v; the check: %v", name, done, err, check)
			continue
		}
		if _, unparsed := strings.CutPrefix(now, `{"lists": [`); !unparsed || strings.HasSuffix(now, "}") {
			said[err.Error()] = true
		}
		if !strings.Contains(undoAcrossFile(cn, "main/a.md"), "tag=new") || undoAcrossFile(cn, reg) != now {
			t.Errorf("%s: refused, and written", name)
		}
	}
	if len(said) != 1 {
		t.Errorf("refused in %d words: %v", len(said), said)
	}
}

// A subject opens nothing: a commit by hand in a rename's words that
// changed an owner or made a list beside the tag is refused, as is one
// that made the registry, and one of a tag's rename under other words.
func TestAnUndoOfMoreThanATagsNameInAListIsRefused(t *testing.T) {
	alice, reg := access.AsUser("alice"), tagRenameSettingsRegs[0]
	list := func(name, owner, tag string) string {
		return `{"name": "` + name + `", "owners": ["` + owner + `"], "new": "` + tag + `"}`
	}
	was := `{"lists": [` + list("l", "alice", "old") + `]}`
	for name, c := range map[string]struct{ now, subject string }{
		"an owner":    {`{"lists": [` + list("l", "bob", "new") + `]}`, "Rename tag #old to #new"},
		"a list":      {`{"lists": [` + list("l", "alice", "new") + `, ` + list("m", "alice", "new") + `]}`, "Merge tag #old into #new"},
		"a pin":       {`{"lists": [` + list("l", "alice", "new") + `], "pinned": ["l"]}`, "Undo 1a2b3c4: Rename tag #new to #old"},
		"a rename":    {`{"lists": [` + list("m", "alice", "old") + `]}`, "Rename tag #old to #new"},
		"other words": {`{"lists": [` + list("l", "alice", "new") + `]}`, "Change the list l"},
		"unreadable":  {`{"lists": [`, "Rename tag #old to #new"},
	} {
		cn := tagRenameStoresWiki(t)
		cn.HistoryKeys() // the pages opened: a landing asks that
		ph := sharedtest.HoldPages(t, cn)
		made := tagSettingsUndoLand(t, cn, reg, was, "Rename tag #a to #b") // it adds the registry
		hand := tagSettingsUndoLand(t, cn, reg, c.now, c.subject)
		for _, v := range []storage.VersionAt{made, hand} {
			if done, err := cn.UndoChangesOp(ph, alice, []storage.VersionAt{v}, "", nil); err == nil {
				t.Errorf("%s: %+v", name, done)
			}
		}
		if got := undoAcrossFile(cn, reg); got != c.now {
			t.Errorf("%s: refused, the registry is now:\n%s", name, got)
		}
	}
}

// Changes offers the undo of a rename still after a pin or a drag changed
// the registry again. What a hand left there is asked to be committed
// first; asked again, nothing is left to put back.
func TestATagRenamesUndoIsOfferedAfterAPin(t *testing.T) {
	cn := tagSettingsUndoWiki(t)
	alice, own := access.AsUser("alice"), tagRenameSettingsRegs[2]
	ph := sharedtest.HoldPages(t, cn)
	version := tagSettingsUndoRename(t, ph, cn, "old", "new")[2]
	tagSettingsUndoLand(t, cn, own, strings.Replace(tagRenameSettingsText(t, cn, own), "\n}", ",\n  \"order\": [\"t-main\"]\n}", 1), "Reorder My tasks")
	if _, ok := undoWindowOffers(t, cn, alice, 20)[version]; !ok {
		t.Error("no undo is offered")
	}
	var caught []string
	cn.TaskFiles.CatchUp = func(paths []string) error { caught = append(caught, paths...); return nil }
	if _, err := cn.UndoChangesOp(ph, alice, []storage.VersionAt{version}, "", nil); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(caught, filepath.Join(cn.Cfg.Data, filepath.FromSlash(own))) {
		t.Errorf("what a hand left in her registry isn't caught up with: %q", caught)
	}
	if text := tagRenameSettingsText(t, cn, own); !strings.Contains(text, `"order": ["t-main"]`) || !strings.Contains(text, "#old") {
		t.Errorf("her registry:\n%s", text)
	}
	_, err := cn.UndoChangesOp(ph, alice, []storage.VersionAt{version}, "", nil)
	if pe, ok := refusal.RefusalOf(err); !ok || pe.Kind != refusal.RefusedUnchanged || pe.Text() != pages.MsgUndoAlreadyPagesAndTasks.With().String() {
		t.Errorf("undone twice: %v", err)
	}
}

// An undo in several stores stopped by a registry changed by hand between
// two of them leaves that store's part, and says so with its settings,
// counted out of what was undone; one stopped by nothing but the process
// is finished at the start, its settings with it.
func TestATagRenamesUndoStoppedBetweenStores(t *testing.T) {
	alice := access.AsUser("alice")
	for _, hand := range []bool{true, false} {
		cn := tagSettingsUndoWiki(t)
		ph := sharedtest.HoldPages(t, cn)
		versions := tagSettingsUndoRename(t, ph, cn, "old", "new")[:2]
		edit, stopped, left := `{"lists": [{"name": "by hand"}]}`, false, ""
		cn.Steps = func(step store.Step, _ store.Landing) error {
			if step != store.StepPart || stopped {
				return nil
			}
			stopped = true
			for _, rel := range tagRenameSettingsRegs[:2] {
				if strings.Contains(tagRenameSettingsText(t, cn, rel), "#new") {
					left = rel
				}
			}
			if !hand {
				return os.ErrDeadlineExceeded
			}
			accesstest.WriteOnDisk(t, cn.Access, left, edit)
			return nil
		}
		done, err := cn.UndoChangesOp(ph, alice, versions, "", nil)
		cn.Steps = nil
		if (err == nil) != hand || !stopped || left == "" {
			t.Fatalf("hand %v: %+v, %v, left %q", hand, done, err, left)
		}
		if hand {
			if done.Rest != history.UndoRestLeft || done.Settings != 1 || !strings.Contains(strings.Join(done.Left, ", "), "1 filter tab or setting") || tagRenameSettingsText(t, cn, left) != edit {
				t.Errorf("%+v\n%s", done, tagRenameSettingsText(t, cn, left))
			}
			continue
		}
		if err := cn.FinishSequences(context.Background()); err != nil {
			t.Fatal(err)
		}
		for _, rel := range tagRenameSettingsRegs[:2] {
			if text := tagRenameSettingsText(t, cn, rel); !strings.Contains(text, "#old") {
				t.Errorf("%s after the start:\n%s", rel, text)
			}
		}
	}
}

// A registry changed by hand after the undo read it is a conflict: the
// edit stays, nothing is undone.
func TestATagRenamesUndoOverAChangedRegistryIsAConflict(t *testing.T) {
	cn := tagSettingsUndoWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	version := tagSettingsUndoRename(t, ph, cn, "old", "new")[:1]
	hand, reg := tagSettingsUndoSince("#new"), tagRenameSettingsRegs[0]
	cn.TaskFiles.CatchUp = func([]string) error { accesstest.WriteOnDisk(t, cn.Access, reg, hand); return nil }
	_, err := cn.UndoChangesOp(ph, access.AsUser("alice"), version, "", nil)
	tagUndoRefused(t, err)
	if tagRenameSettingsText(t, cn, reg) != hand || !tagSettingsUndoRenamed(t, cn, "main", "a") {
		t.Error("undone, the undo refused")
	}
}
