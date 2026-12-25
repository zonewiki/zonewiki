package tasks

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// tagSettingsWiki: alice and bob with registries whose every setting names
// the tag old: the main space's (All tasks', alice's list todo, bob's
// list bobs), dev's (both write: bob's list d1, alice's d2), read's (bob
// only reads), hid's (alice alone is in), and their own.
func tagSettingsWiki(t *testing.T) *Tasks {
	t.Helper()
	cn := spacesWiki(t)
	accesstest.WriteSpace(t, cn.Access, "dev", "members = alice:owns, bob:writes\n")
	accesstest.WriteSpace(t, cn.Access, "read", "members = alice:owns, bob:reads\n")
	accesstest.WriteSpace(t, cn.Access, "hid", "members = alice:owns\n")
	tabs := `[{"name": "T", "filter": "#old"}]`
	writeRegistry(t, cn, taskmodel.SharedOwner(), `{"lists": [{"name": "todo", "owners": ["alice"], "tabs": `+tabs+`}, {"name": "bobs", "new": "old", "owners": ["bob"]}],
 "all": {"new": "old"}, "all_tabs": `+tabs+`, "mine_tabs": `+tabs+`}`)
	writeRegistry(t, cn, taskmodel.SpaceOwner("dev"), `{"lists": [{"name": "d1", "owners": ["bob"], "tabs": `+tabs+`}, {"name": "d2", "new": "old", "owners": ["alice"]}]}`)
	writeRegistry(t, cn, taskmodel.SpaceOwner("read"), `{"lists": [{"name": "r", "owners": ["alice"], "tabs": `+tabs+`}]}`)
	writeRegistry(t, cn, taskmodel.SpaceOwner("hid"), `{"lists": [{"name": "h", "owners": ["alice"], "tabs": `+tabs+`}]}`)
	writeRegistry(t, cn, taskmodel.UserOwner("alice"), `{"lists": [], "mine_tabs": `+tabs+`}`)
	writeRegistry(t, cn, taskmodel.UserOwner("bob"), `{"lists": [{"name": "p", "tabs": `+tabs+`}], "all": {"new": "old"}, "mine_tabs": `+tabs+`, "inbox_tabs": `+tabs+`, "all_tabs": `+tabs+`,
 "list_tabs": {"todo": `+tabs+`, "dev/d1": `+tabs+`, "read/r": `+tabs+`, "hid/h": `+tabs+`, "gone": `+tabs+`, "private/p": `+tabs+`}}`)
	return cn
}

// tagSettingsPlan: the plan of user's rename of old to name over owners.
func tagSettingsPlan(t *testing.T, cn *Tasks, user access.Asker, name string, owners ...access.Owner) *TagSettings {
	t.Helper()
	plan, err := cn.PlanTagSettings(user, owners, "old", name)
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

// Each setting is asked of who may change it today: bob's rename reaches
// the lists he manages and his own tabs of what he writes; what he sees
// and can't change is counted, his tab of a list he only reads among it;
// a tab of a list he doesn't see, of a gone or a private one, and a key no
// view reads, are neither changed nor counted.
func TestPlanTagSettingsAsksEachSetting(t *testing.T) {
	t.Parallel()
	cn := tagSettingsWiki(t)
	main, dev, read, bobs := taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev"), taskmodel.SpaceOwner("read"), taskmodel.UserOwner("bob")
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	bob := access.AsUser("bob")
	for _, c := range []struct {
		owner         access.Owner
		changed, kept int
		shared        bool
	}{
		{main, 1, 3, true}, // bobs; todo's tab, All tasks' tags and tab
		{dev, 1, 1, true},  // d1; d2
		{read, 0, 1, true},
		{bobs, 6, 1, false}, // p, My tasks', the Inbox's, All tasks', todo's and d1's; r's
	} {
		plan := tagSettingsPlan(t, cn, bob, "new", c.owner)
		if !plan.Seen || plan.Shared != c.shared || plan.Changed != c.changed || plan.Kept != c.kept || plan.Misfits != 0 {
			t.Errorf("%s: %+v", c.owner, plan)
		}
	}
	// A connection not given his private place changes none of his own, his
	// tabs of the lists it may write among them.
	if plan := tagSettingsPlan(t, cn, access.Asker{Name: "bob", NoPrivate: true}, "new", bobs); !plan.Seen || plan.Changed != 0 {
		t.Errorf("a connection without his private place: %+v", plan)
	}
	// A tag no setting names is neither seen nor renamed in any.
	if plan, err := cn.PlanTagSettings(bob, []access.Owner{main, dev, read, bobs}, "ol", "new"); err != nil || !reflect.DeepEqual(plan, &TagSettings{regs: []tagRegistry{}}) {
		t.Errorf("a tag not named: %+v, %v", plan, err)
	}
	plan := tagSettingsPlan(t, cn, bob, "new", main, dev, read, bobs)
	paths, err := cn.PendTagSettings(bob, plan)
	if want := []string{cn.TaskFiles.ListsPath(main), cn.TaskFiles.ListsPath(dev), cn.TaskFiles.ListsPath(bobs)}; err != nil || !slices.Equal(paths, want) {
		t.Fatalf("pended %q, %v", paths, err)
	}
	text := cn.TaskFiles.ReadLists(bobs).Encode()
	for _, ref := range []string{"read/r", "hid/h", "gone", "private/p"} {
		if !strings.Contains(text, `"`+ref+`": [{"name": "T", "filter": "#old"}]`) {
			t.Errorf("the tab of %s isn't as it was:\n%s", ref, text)
		}
	}
	if n := strings.Count(text, "#new"); n != 6 {
		t.Errorf("%d tabs renamed:\n%s", n, text)
	}
}

// A connection of bob's given the main space alone: neither his own
// registry nor a tab he keeps of a space's list says the tag is seen.
func TestPlanTagSettingsTellsNothingUnseen(t *testing.T) {
	t.Parallel()
	cn := tagSettingsWiki(t)
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	tabs := `[{"name": "T", "filter": "#old"}]`
	bobs := taskmodel.UserOwner("bob")
	writeRegistry(t, cn, bobs, `{"lists": [], "list_tabs": {"hid/h": `+tabs+`, "gone": `+tabs+`}}`)
	for name, user := range map[string]access.Asker{"bob": access.AsUser("bob"), "alice": access.AsUser("alice")} {
		if plan := tagSettingsPlan(t, cn, user, "new", bobs); plan.Seen || plan.Changed+plan.Kept+plan.Misfits != 0 {
			t.Errorf("%s: %+v", name, plan)
		}
	}
	writeRegistry(t, cn, bobs, `{"lists": [], "list_tabs": {"dev/d1": `+tabs+`}}`)
	narrow := access.Asker{Name: "bob", OnlySpaces: true, Spaces: []string{"main", "~/bob/home"}}
	if plan := tagSettingsPlan(t, cn, narrow, "new", bobs); plan.Seen || plan.Kept != 0 {
		t.Errorf("a connection not given dev: %+v", plan)
	}
}

// A name a setting can't hold leaves it, counted apart from what may not
// be changed; the same name again changes and counts nothing.
func TestPlanTagSettingsMisfits(t *testing.T) {
	t.Parallel()
	cn := tagSettingsWiki(t)
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	alice, own := access.AsUser("alice"), taskmodel.UserOwner("alice")
	for name, misfits := range map[string]int{"a`b": 1, "a\ufeffb": 1, strings.Repeat("a", 300): 1, "old": 0} {
		if plan := tagSettingsPlan(t, cn, alice, name, own); !plan.Seen || plan.Misfits != misfits || plan.Changed+plan.Kept != 0 {
			t.Errorf("to %.9q: %+v", name, plan)
		}
	}
}

// A registry edited by hand after the plan read it refuses, nothing
// pended over the edit; one that can't be read refuses the plan.
func TestTagSettingsRefuseWhatChangedOrCantBeRead(t *testing.T) {
	t.Parallel()
	cn := tagSettingsWiki(t)
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	alice, own := access.AsUser("alice"), taskmodel.UserOwner("alice")
	plan := tagSettingsPlan(t, cn, alice, "new", own)
	writeRegistry(t, cn, own, `{"lists": [], "mine_tabs": [{"name": "By hand", "filter": "#old"}]}`)
	if paths, err := cn.PendTagSettings(alice, plan); !errors.Is(err, taskfiles.ErrChanged) || cn.TaskFiles.RegistryPending(own) {
		t.Errorf("pended %q, %v", paths, err)
	}
	writeRegistry(t, cn, own, `{"lists": [`)
	if plan, err := cn.PlanTagSettings(alice, []access.Owner{own}, "old", "new"); err == nil {
		t.Errorf("a broken registry: %+v", plan)
	}
}
