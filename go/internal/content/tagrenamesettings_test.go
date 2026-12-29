package content

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/pages"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
)

// tagRenameSettingsRegs: the registries tagRenameSettingsWiki writes.
var tagRenameSettingsRegs = []string{"main/_tasks/lists.json", "dev/_tasks/lists.json", "~/alice/home/_tasks/lists.json"}

// tagRenameSettingsWiki: tagRenameStoresWiki (alice in dev) with a list
// of alice's in main and in dev whose tab shows the tag old, and a tab of
// My tasks that does, each registry in its store's first commit or by hand.
func tagRenameSettingsWiki(t *testing.T) *Content {
	t.Helper()
	cn := tagRenameStoresWiki(t)
	tabs := `[{"name": "T", "filter": "#old"}]`
	list := `{"lists": [{"name": "l", "owners": ["alice"], "tabs": ` + tabs + `}]}`
	for i, text := range []string{list, list, `{"lists": [], "mine_tabs": ` + tabs + `}`} {
		accesstest.WriteOnDisk(t, cn.Access, tagRenameSettingsRegs[i], text)
	}
	return cn
}

// tagRenameSettingsText: the file rel of the wiki.
func tagRenameSettingsText(t *testing.T, cn *Content, rel string) string {
	t.Helper()
	return plaintest.FileText(t, filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)))
}

// tagRenameSettingsVersions: how many versions the store key has.
func tagRenameSettingsVersions(t *testing.T, cn *Content, key storage.StoreKey) int {
	t.Helper()
	h, err := cn.HistoryIn(key)
	if err != nil {
		t.Fatal(err)
	}
	v, err := h.Head(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for ; v != ""; n++ {
		c, err := h.Change(context.Background(), v)
		if err != nil {
			t.Fatal(err)
		}
		if v = ""; len(c.Parents) > 0 {
			v = c.Parents[0]
		}
	}
	return n
}

// A tag's rename takes the registries that name it into its own landing:
// one version in each store, with its page and task; each store's part
// ends with its registry, synced (a barrier), after its task file. What a
// hand left in a registry is asked to be committed first, as a task
// file's is (CatchUp).
func TestATagRenameLandsTheSettingsWithIt(t *testing.T) {
	cn := tagRenameSettingsWiki(t)
	before := map[storage.StoreKey]int{"main": tagRenameSettingsVersions(t, cn, "main"), "dev": tagRenameSettingsVersions(t, cn, "dev")}
	parts := 0
	var caught []string
	cn.TaskFiles.CatchUp = func(paths []string) error { caught = append(caught, paths...); return nil }
	cn.Steps = func(step store.Step, l store.Landing) error {
		if n := len(l.Writes); step == store.StepSync && n > 0 {
			parts++
			for i, w := range l.Writes {
				if last := i == n-1; strings.HasSuffix(w.Rel, "lists.json") != last || w.Durable != last {
					t.Errorf("write %d of %d of a part: %s, durable %v", i+1, n, w.Rel, w.Durable)
				}
			}
		}
		return nil
	}
	done, err := cn.RenameTagOp(sharedtest.HoldPages(t, cn), access.AsUser("alice"), "old", "new", false, "")
	if err != nil {
		t.Fatal(err)
	}
	if done.Settings != 3 || done.SettingsKept != 0 || done.Kept || done.Tasks != 2 || len(done.Pages) != 2 || done.Commits != 3 || done.InPart != "" {
		t.Errorf("the rename says %+v", done)
	}
	for _, rel := range tagRenameSettingsRegs {
		if !slices.Contains(caught, filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))) {
			t.Errorf("%s isn't caught up with: %q", rel, caught)
		}
	}
	if parts != 3 {
		t.Errorf("%d parts seen, not one a store", parts)
	}
	for _, rel := range tagRenameSettingsRegs {
		if text := tagRenameSettingsText(t, cn, rel); !strings.Contains(text, `"filter": "#new"`) {
			t.Errorf("%s:\n%s", rel, text)
		}
	}
	for key, n := range before {
		if got := tagRenameSettingsVersions(t, cn, key); got != n+1 {
			t.Errorf("%s has %d versions, had %d", key, got, n)
		}
	}
	tagRenameStoresMarked(t, cn)
}

// Killed between two stores, the parts landed have their registries, the
// others neither, and the same rename made again lands the rest with theirs.
func TestATagRenameKilledIsMadeAgainWithItsSettings(t *testing.T) {
	cn := tagRenameSettingsWiki(t)
	ph, stopped := sharedtest.HoldPages(t, cn), 0
	cn.Steps = func(step store.Step, _ store.Landing) error {
		if step == store.StepPart {
			stopped++
			return os.ErrDeadlineExceeded
		}
		return nil
	}
	if _, err := cn.RenameTagOp(ph, access.AsUser("alice"), "old", "new", false, ""); err == nil || stopped != 1 {
		t.Fatalf("stopped %d times: %v", stopped, err)
	}
	for key, page := range map[string]string{"main": "a", "dev": "b"} {
		if reg := strings.Contains(tagRenameSettingsText(t, cn, key+"/_tasks/lists.json"), "#new"); reg != tagRenameStoresRenamed(t, cn, key, page) {
			t.Errorf("after the stop %s's registry is renamed: %v, its page and task not alike", key, reg)
		}
	}
	cn.Steps = nil
	if _, err := cn.RenameTagOp(ph, access.AsUser("alice"), "old", "new", true, ""); err != nil {
		t.Fatal(err)
	}
	for _, rel := range tagRenameSettingsRegs {
		if text := tagRenameSettingsText(t, cn, rel); !strings.Contains(text, "#new") {
			t.Errorf("%s made again:\n%s", rel, text)
		}
	}
}

// A registry alice sees that can't be read refuses the whole rename,
// nothing written in any store; one she doesn't see (bob's own, dev's once
// she is out of it) is neither read nor named.
func TestATagRenameRefusesARegistryItCantRead(t *testing.T) {
	alice := access.AsUser("alice")
	for _, broken := range tagRenameSettingsRegs {
		cn := tagRenameSettingsWiki(t)
		accesstest.WriteOnDisk(t, cn.Access, broken, `{"lists": [`)
		main, dev := tagRenameSeenFiles(t, cn, "main", "a"), tagRenameSeenFiles(t, cn, "dev", "b")
		if done, err := cn.RenameTagOp(sharedtest.HoldPages(t, cn), alice, "old", "new", false, ""); err == nil {
			t.Errorf("%s broken: %+v", broken, done)
		}
		if tagRenameSeenFiles(t, cn, "main", "a") != main || tagRenameSeenFiles(t, cn, "dev", "b") != dev {
			t.Errorf("%s broken: a file changed", broken)
		}
		for _, rel := range tagRenameSettingsRegs {
			if strings.Contains(tagRenameSettingsText(t, cn, rel), "#new") {
				t.Errorf("%s broken: %s changed", broken, rel)
			}
		}
	}
	cn := tagRenameSettingsWiki(t)
	accesstest.Groups(t, cn.Access, nil, "alice", "bob")
	accesstest.WriteSpace(t, cn.Access, "dev", "members = bob:owns\n")
	for _, rel := range []string{"~/bob/home/_tasks/lists.json", "dev/_tasks/lists.json"} {
		accesstest.WriteOnDisk(t, cn.Access, rel, `{"lists": [`)
	}
	done, err := cn.RenameTagOp(sharedtest.HoldPages(t, cn), alice, "old", "new", false, "")
	if err != nil || done.Settings != 2 || done.SettingsKept != 0 {
		t.Errorf("registries she doesn't see broken: %+v, %v", done, err)
	}
}

// A registry edited by hand between the rename's read and its landing
// refuses it as a conflict: the edit stays, nothing is written.
func TestATagRenameOverAChangedRegistryIsAConflict(t *testing.T) {
	cn := tagRenameSettingsWiki(t)
	accesstest.Groups(t, cn.Access, nil, "alice", "bob")
	accesstest.WriteSpace(t, cn.Access, "dev", "members = bob:owns\n")
	hand := `{"lists": [], "mine_tabs": [{"name": "By hand", "filter": "#old"}]}`
	catchUp := cn.TaskFiles.CatchUp
	cn.TaskFiles.CatchUp = func(paths []string) error { // after the check and the plan, before the landing
		accesstest.WriteOnDisk(t, cn.Access, "~/alice/home/_tasks/lists.json", hand)
		if catchUp == nil {
			return nil
		}
		return catchUp(paths)
	}
	_, err := cn.RenameTagOp(sharedtest.HoldPages(t, cn), access.AsUser("alice"), "old", "new", false, "")
	if pe, ok := refusal.RefusalOf(err); !ok || pe.Kind != refusal.RefusedConflict {
		t.Errorf("the rename: %v", err)
	}
	if got := tagRenameSettingsText(t, cn, "~/alice/home/_tasks/lists.json"); got != hand {
		t.Errorf("the hand edit is now:\n%s", got)
	}
	if strings.Contains(tagRenameSettingsText(t, cn, "main/_tasks/lists.json"), "#new") || tagRenameStoresRenamed(t, cn, "main", "a") {
		t.Error("main is renamed all the same")
	}
}

// Settings alone make a rename: a tag only a tab of hers names is renamed
// there (and the new name in a tab is no merge); one that only a tab she
// can't change names is refused as read only, one the new name doesn't
// fit as a bad name, and one only a tab of a list she doesn't see names
// is no tag, whoever's registry it is in.
func TestATagRenameOfWhatOnlySettingsName(t *testing.T) {
	alice := access.AsUser("alice")
	own, main := "~/alice/home/_tasks/lists.json", "main/_tasks/lists.json"
	none := `{"lists": []}`
	tab := func(filter string) string { return `[{"name": "T", "filter": "` + filter + `"}]` }
	for name, c := range map[string]struct {
		main, own, to string
		kind          refusal.Refusal
		want          string // "": renamed
	}{
		"her tab":         {none, `{"lists": [], "mine_tabs": ` + tab("#old #new") + `}`, "new", 0, ""},
		"bob's list":      {`{"lists": [{"name": "l", "owners": ["bob"], "tabs": ` + tab("#old") + `}]}`, none, "new", refusal.RefusedReadOnly, pages.MsgTagRenameReadOnly.With().String()},
		"no fit":          {none, `{"lists": [], "mine_tabs": ` + tab("#old") + `}`, "a`b", 0, pages.MsgTagRenameBadName.With().String()},
		"an unseen list":  {none, `{"lists": [], "list_tabs": {"dev/l": ` + tab("#old") + `, "gone": ` + tab("#old") + `}}`, "new", refusal.RefusedNotFound, pages.MsgTagRenameNoTag.With().String()},
		"no setting does": {none, none, "new", refusal.RefusedNotFound, pages.MsgTagRenameNoTag.With().String()},
	} {
		t.Run(name, func(t *testing.T) {
			cn := tagRenameKeptWiki(t)
			accesstest.WriteSpace(t, cn.Access, "dev", "members = bob:owns\n")
			tagRenameKeptUntag(t, cn)
			accesstest.WriteOnDisk(t, cn.Access, main, c.main)
			accesstest.WriteOnDisk(t, cn.Access, own, c.own)
			ph := sharedtest.HoldPages(t, cn)
			done, err := cn.RenameTagOp(ph, alice, "old", c.to, false, "")
			if c.want == "" {
				if err != nil || done.Settings != 1 || done.Merged || done.Tasks+len(done.Pages) != 0 || done.Commits != 1 {
					t.Errorf("%+v, %v", done, err)
				}
				if text := tagRenameSettingsText(t, cn, own); !strings.Contains(text, "#new #new") {
					t.Errorf("her registry:\n%s", text)
				}
				return
			}
			if pe, ok := refusal.RefusalOf(err); !ok || pe.Kind != c.kind || pe.Text() != c.want {
				t.Errorf("%+v, %v, want %q", done, err, c.want)
			}
			if tagRenameSettingsText(t, cn, main) != c.main || tagRenameSettingsText(t, cn, own) != c.own {
				t.Error("refused, a registry changed")
			}
		})
	}
}

// What stays is counted beside a rename that goes on: bob's list, which
// alice can't change.
func TestATagRenameCountsTheSettingsKept(t *testing.T) {
	cn := tagRenameSettingsWiki(t)
	accesstest.WriteOnDisk(t, cn.Access, tagRenameSettingsRegs[1], `{"lists": [{"name": "l", "owners": ["bob"], "new": "old", "tabs": [{"name": "T", "filter": "#old"}]}]}`)
	done, err := cn.RenameTagOp(sharedtest.HoldPages(t, cn), access.AsUser("alice"), "old", "new", false, "")
	if err != nil || done.Settings != 2 || done.SettingsKept != 2 || done.Kept {
		t.Errorf("the rename: %+v, %v", done, err)
	}
}

// What a rename would leave is known before it (the dialog's line), for any
// new name: the tab and the tags of bob's list, which alice sees and can't
// change. None are what she can change, what is of a space she isn't in or
// one a connection wasn't given; a registry she sees that can't be read is
// an error, never none.
func TestTagSettingsKeptBeforeARename(t *testing.T) {
	cn := tagRenameSettingsWiki(t)
	tabs := `"tabs": [{"name": "T", "filter": "#old"}]`
	accesstest.WriteOnDisk(t, cn.Access, tagRenameSettingsRegs[1], `{"lists": [{"name": "l", "owners": ["bob"], "new": "old", `+tabs+`}]}`)
	alice := access.AsUser("alice")
	kept := func(name string, user access.Asker, tag string, want int) {
		t.Helper()
		if n, err := cn.TagSettingsKept(user, tag); err != nil || n != want {
			t.Errorf("%s: %d kept, want %d, %v", name, n, want, err)
		}
	}
	kept("bob's list", alice, "Old", 2)
	kept("another tag", alice, "other", 0)
	kept("no tag", alice, " ", 0)
	kept("a connection not given dev", access.Asker{Name: "alice", OnlySpaces: true, Spaces: []string{"main", "~/alice/home"}}, "old", 0)
	accesstest.Groups(t, cn.Access, nil, "alice", "bob")
	accesstest.WriteSpace(t, cn.Access, "dev", "members = bob:owns\n")
	kept("a space she isn't in", alice, "old", 0)
	accesstest.WriteOnDisk(t, cn.Access, tagRenameSettingsRegs[1], `{"lists": [`)
	kept("one there that can't be read", alice, "old", 0)
	accesstest.WriteOnDisk(t, cn.Access, tagRenameSettingsRegs[0], `{"lists": [`)
	if n, err := cn.TagSettingsKept(alice, "old"); err == nil {
		t.Errorf("her registry can't be read: %d kept", n)
	}
}

// The dialog's count is a view's: it waits for no write that holds the
// task files' lock.
func TestTagSettingsKeptWaitsForNoWrite(t *testing.T) {
	cn := importOpContent(t)
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	answered := make(chan error, 1)
	go func() { _, err := cn.TagSettingsKept(access.AsUser("alice"), "old"); answered <- err }()
	select {
	case err := <-answered:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(10 * time.Second):
		t.Error("the count waits for a write in progress")
	}
}

// A registry changed between the plan's read of it and its landing refuses
// the settings, and the tasks planned with them are settled as refused.
func TestTagSettingsRefusedSettleTheTasks(t *testing.T) {
	cn := tagRenameSettingsWiki(t)
	alice, own := access.AsUser("alice"), tagRenameSettingsRegs[2]
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	plan, err := cn.checkTagRenameLocked(alice, "old", "new", false)
	if err != nil {
		t.Fatal(err)
	}
	hand := `{"lists": [], "mine_tabs": [{"name": "By hand", "filter": "#old"}]}`
	accesstest.WriteOnDisk(t, cn.Access, own, hand)
	var settled error
	_, err = cn.withTagSettings(alice, plan.settings, taskfiles.TaskLanding{Settle: func(_ storage.Landed, err error) { settled = err }})
	if !errors.Is(err, taskfiles.ErrChanged) || !errors.Is(settled, taskfiles.ErrChanged) {
		t.Errorf("refused with %v, settled with %v", err, settled)
	}
	if got := tagRenameSettingsText(t, cn, own); got != hand {
		t.Errorf("the hand edit is now:\n%s", got)
	}
}
