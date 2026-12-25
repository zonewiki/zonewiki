package spaces

import (
	"errors"
	"os"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
)

const groupIDsOne, groupIDsTwo = "9f2c41d07ab35e68", "00c0ffee00c0ffee"

// groupIDsWiki: root, an admin, and ann, ben and rob, ann and ben in dev,
// which ann owns and has the lines more in its section; then the sections
// rest.
func groupIDsWiki(t *testing.T, more, rest string) *spacesTestWiki {
	t.Helper()
	wk, _ := spacesConfig(t, spacesEntriesUser("root", "role = admin\n")+spacesEntriesUser("ann", "groups = dev\n")+
		spacesEntriesUser("ben", "groups = dev\n")+spacesEntriesUser("rob", "")+"[group dev]\nowners = ann\n"+more+rest)
	return wk
}

// groupIDsFile: the settings file as it is now.
func groupIDsFile(t *testing.T, wk *spacesTestWiki) *settingsfile.File {
	t.Helper()
	f, err := people.ReadConfigFile(wk.ConfigPath())
	mustDo(t, err)
	return f
}

// Every write of the settings file gives each group it makes an id, by
// whichever door, and each group whose id is malformed or copied a new one;
// a group that was there without one stays so, a renamed one keeps its own,
// and nobody's groups change by it.
func TestAWriteOfTheSettingsGivesGroupsIDs(t *testing.T) {
	t.Parallel()
	ann, root := access.AsUser("ann"), access.AsUser("root")
	change := func(edit func(f *settingsfile.File)) func(wk *spacesTestWiki) error {
		return func(wk *spacesTestWiki) error {
			return wk.ChangeSettings("root", func(f *settingsfile.File) error { edit(f); return nil })
		}
	}
	another := change(func(f *settingsfile.File) { f.Set("", "locale", "de") })
	rename := func(wk *spacesTestWiki) error { return twinsRename(wk) }
	const own, ops = "id = " + groupIDsOne + "\n", "[group ops]\nowners = rob\nid = "
	for name, c := range map[string]struct {
		dev, rest string // more lines of dev's section, and the sections after it
		do        func(wk *spacesTestWiki) error
		ids       map[string]string // "new": one that wasn't in the file, "": none
	}{
		"made on Groups":        {"", "", func(wk *spacesTestWiki) error { _, err := wk.MakeGroupOp(ann, "qa", ""); return err }, map[string]string{"qa": "new", "dev": ""}},
		"made by a user's line": {"", "", change(func(f *settingsfile.File) { SetGroups(f, "rob", []string{"qa"}) }), map[string]string{"qa": "new", "dev": ""}},
		"made by an include":    {"", "", change(func(f *settingsfile.File) { SetIncludes(f, "all", []string{"dev", "qa"}) }), map[string]string{"all": "new", "qa": "new", "dev": ""}},
		"another change":        {"", ops + "\n", another, map[string]string{"dev": "", "ops": ""}},
		"its people changed": {own, "", func(wk *spacesTestWiki) error {
			_, err := wk.GroupPeopleOp(root, "dev", ShownGroup(wk.Settings(), "dev"), "rob", "")
			return err
		}, map[string]string{"dev": groupIDsOne}},
		"renamed":              {own, "", rename, map[string]string{"build": groupIDsOne}},
		"renamed without one":  {"", "", rename, map[string]string{"build": "new"}},
		"malformed":            {"id = mine\n", ops + groupIDsTwo + "\n", another, map[string]string{"dev": "new", "ops": groupIDsTwo}},
		"copied":               {own, ops + groupIDsOne + "\n", another, map[string]string{"dev": "new", "ops": "new"}},
		"copied, then renamed": {own, ops + groupIDsOne + "\n", rename, map[string]string{"build": "new", "ops": "new"}},
		"copied, the copy removed": {own, ops + groupIDsOne + "\n", func(wk *spacesTestWiki) error { return wk.RemoveGroupOp(root, "ops", "") },
			map[string]string{"dev": "new"}},
	} {
		wk := groupIDsWiki(t, c.dev, c.rest)
		if err := c.do(wk); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		seen := map[string]bool{}
		for _, g := range groupIDsFile(t, wk).Groups {
			id, want := wk.Settings().GroupIDs[g.Name], c.ids[g.Name]
			fresh := id != "" && id != groupIDsOne && id != groupIDsTwo && !seen[id]
			if want == "new" && !fresh || want != "new" && id != want {
				t.Errorf("%s: %s has the id %q, want %q", name, g.Name, id, want)
			}
			seen[id] = true
			delete(c.ids, g.Name)
		}
		if len(c.ids) > 0 {
			t.Errorf("%s: no section for %v", name, c.ids)
		}
		if lines := people.GroupIDLines(wk.Settings()); len(lines) > 0 {
			t.Errorf("%s: still warned of: %q", name, lines)
		}
	}
}

// A group whose section says only its id is there while someone is in it or
// a group is made of it, and ends with the last of them, its entries in the
// spaces' lists with it; made again, it is another group.
func TestAGroupEndsWithItsLastPersonNotItsLastOwner(t *testing.T) {
	t.Parallel()
	wk := groupIDsWiki(t, "id = "+groupIDsOne+"\n", "")
	spacesWriteSpace(t, wk, "barn", "members = root:owns, @dev:writes\n")
	root := access.AsUser("root")
	set := func(name string, groups ...string) {
		t.Helper()
		mustDo(t, wk.ChangeSettings("root", func(f *settingsfile.File) error { SetGroups(f, name, groups); return nil }))
	}
	stays := func(when string, members ...string) {
		t.Helper()
		if s := wk.Settings(); s.GroupIDs["dev"] != groupIDsOne || !slices.Equal(s.GroupMembers("dev"), members) {
			t.Errorf("%s: dev has the id %q and %v in it, want its own and %v", when, s.GroupIDs["dev"], s.GroupMembers("dev"), members)
		}
		if got := spacesMembersOf(t, wk, "barn"); got != "root:owns, @dev:writes" {
			t.Errorf("%s: barn's list is %q", when, got)
		}
	}
	_, err := wk.GroupPeopleOp(root, "dev", ShownGroup(wk.Settings(), "dev"), "ann, ben", "")
	mustDo(t, err)
	stays("without an owner", "ann", "ben")
	mustDo(t, wk.ChangeSettings("root", func(f *settingsfile.File) error { SetIncludes(f, "all", []string{"dev"}); return nil }))
	set("ann")
	set("ben")
	stays("with nobody in it, but in all")
	set("ben", "dev")
	mustDo(t, wk.ChangeSettings("root", func(f *settingsfile.File) error { SetIncludes(f, "all", nil); return nil }))
	stays("in no group, but with ben in it", "ben")
	if s := wk.Settings(); slices.Contains(access.KnownGroups(s), "all") {
		t.Error("all, which nobody is in and which is made of nothing, is still a group")
	}
	set("ben")
	if known := access.KnownGroups(wk.Settings()); len(known) > 0 || len(groupIDsFile(t, wk).Groups) > 0 {
		t.Errorf("with nobody in it, dev is still a group: %v", known)
	}
	if got := spacesMembersOf(t, wk, "barn"); got != "root:owns" {
		t.Errorf("dev ended, barn's list is %q", got)
	}
	set("rob", "dev")
	if id := wk.Settings().GroupIDs["dev"]; id == "" || id == groupIDsOne {
		t.Errorf("dev made again has the id %q", id)
	}
}

// A group removed and made again by its name is another one.
func TestAGroupRemovedAndMadeAgainHasAnotherID(t *testing.T) {
	t.Parallel()
	wk := groupIDsWiki(t, "id = "+groupIDsOne+"\n", "")
	ann := access.AsUser("ann")
	mustDo(t, wk.RemoveGroupOp(ann, "dev", groupIDsOne))
	_, err := wk.MakeGroupOp(ann, "dev", "")
	mustDo(t, err)
	if id := wk.Settings().GroupIDs["dev"]; id == "" || id == groupIDsOne {
		t.Errorf("dev made again has the id %q", id)
	}
}

// A section that says more than its id, if only an empty key, or nothing at
// all, isn't taken out: it says that the group is there.
func TestOnlyASectionOfAnIDAloneGoes(t *testing.T) {
	t.Parallel()
	wk := groupIDsWiki(t, "", "[group bare]\n[group empty]\nowners =\nid = "+groupIDsOne+"\n[group old]\nwas = older\nid = "+groupIDsTwo+"\n[group alone]\nid = 1234567812345678\n")
	mustDo(t, wk.ChangeSettings("root", func(f *settingsfile.File) error { f.Set("", "locale", "de"); return nil }))
	if known := access.KnownGroups(wk.Settings()); !slices.Equal(known, []string{"bare", "dev", "empty", "old"}) {
		t.Errorf("the groups are %v", known)
	}
}

// Settings that can't be written leave the file as it was, without the id of
// the group that wasn't made.
func TestAGroupNotWrittenLeavesNoID(t *testing.T) {
	t.Parallel()
	wk := groupIDsWiki(t, "", "")
	was := groupIDsFile(t, wk).Read
	mustDo(t, os.Chmod(wk.StatePath(), 0o500))
	_, err := wk.MakeGroupOp(access.AsUser("ann"), "qa", "")
	mustDo(t, os.Chmod(wk.StatePath(), 0o700))
	if !errors.Is(err, os.ErrPermission) {
		t.Errorf("said %v, want that the file can't be written", err)
	}
	if groupIDsFile(t, wk).Read != was {
		t.Error("the settings file was changed")
	}
}

// A group whose last person was taken out by hand has ended, though its id's
// section is left in the file: a group that gets its name, by whichever door,
// is another one, and in none of the spaces whose lists still name it.
func TestAnIDLeftByHandKeepsNoGroup(t *testing.T) {
	t.Parallel()
	rob := access.AsUser("rob")
	for name, do := range map[string]func(wk *spacesTestWiki) error{
		"made on Groups": func(wk *spacesTestWiki) error { _, err := wk.MakeGroupOp(rob, "qa", ""); return err },
		"made by a user's line": func(wk *spacesTestWiki) error {
			return wk.ChangeSettings("root", func(f *settingsfile.File) error { SetGroups(f, "rob", []string{"qa"}); return nil })
		},
		"a group renamed to it": func(wk *spacesTestWiki) error {
			_, err := wk.RenameGroupOp(access.AsUser("ann"), "dev", "", "qa")
			return err
		},
	} {
		wk := groupIDsWiki(t, "", "[group qa]\nid = "+groupIDsOne+"\n")
		spacesWriteSpace(t, wk, "barn", "members = root:owns, @qa:writes\n")
		if known := access.KnownGroups(wk.Settings()); !slices.Equal(known, []string{"dev"}) {
			t.Errorf("%s: the groups before are %v", name, known)
		}
		if err := do(wk); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if id := wk.Settings().GroupIDs["qa"]; id == "" || id == groupIDsOne {
			t.Errorf("%s: qa has the id %q, want a new one", name, id)
		}
		if got := spacesMembersOf(t, wk, "barn"); got != "root:owns" {
			t.Errorf("%s: barn's list is %q", name, got)
		}
	}
}
