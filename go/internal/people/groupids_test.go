package people

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/settingsfile"
)

// A group's id counts only as Zonewiki writes it and in one section alone:
// any other is no id, never an error (a copied line shuts no one out), and
// warned of by its line, but an absent or empty one, as every group has that
// was made before ids. The warning doesn't quote what the line says.
func TestAGroupsIDAsTheFileSaysIt(t *testing.T) {
	t.Parallel()
	if lines := GroupIDLines(&Settings{}); lines != nil {
		t.Errorf("settings read from no file: warned of %q", lines)
	}
	const one, two = "9f2c41d07ab35e68", "00c0ffee00c0ffee"
	for name, c := range map[string]struct {
		dev, ops string // the lines of their sections
		ids      map[string]string
		warned   []string // the line and group of each warning
	}{
		"each its own":    {"id = " + one, "id = " + two, map[string]string{"dev": one, "ops": two}, nil},
		"absent":          {"owners = ann", "id = " + two, map[string]string{"ops": two}, nil},
		"empty":           {"id =", "id =", nil, nil},
		"malformed":       {"id = pasted-word", "id = " + two, map[string]string{"ops": two}, []string{"line 2: [group dev]"}},
		"too long":        {"id = " + one + "0", "", nil, []string{"line 2: [group dev]"}},
		"upper case":      {"id = " + strings.ToUpper(one), "id = " + one, map[string]string{"ops": one}, []string{"line 2: [group dev]"}},
		"in two sections": {"id = " + one, "id = " + one, nil, []string{"line 2: [group dev]", "line 4: [group ops]"}},
	} {
		f, err := ParseConfig(fmt.Sprintf("[group dev]\n%s\n[group ops]\n%s\n[group all]\nincludes = dev, ops\n", c.dev, c.ops))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		s, err := LoadSettings(f)
		if err != nil {
			t.Errorf("%s: refused: %v", name, err)
			continue
		}
		if !maps.Equal(s.GroupIDs, c.ids) {
			t.Errorf("%s: ids %v, want %v", name, s.GroupIDs, c.ids)
		}
		lines := GroupIDLines(s)
		if len(lines) != len(c.warned) {
			t.Errorf("%s: warnings %q, want %d", name, lines, len(c.warned))
			continue
		}
		for i, line := range lines {
			if !strings.Contains(line, c.warned[i]) || strings.Contains(line, "pasted-word") || strings.Contains(line, one) {
				t.Errorf("%s: warning %q, want one of %q that quotes no value", name, line, c.warned[i])
			}
		}
	}
}

// A write gives an id to each group it makes, and a new one to each whose id
// is none, in the file as read or as changed: every holder of a copied id
// gets another, though the change took the copy out, and a group made by the
// name of one that ended doesn't get that one's. Any other group stays as it
// is, with its id or without.
func TestGiveGroupIDsGivesThoseThatNeedOne(t *testing.T) {
	t.Parallel()
	const one, two = "9f2c41d07ab35e68", "00c0ffee00c0ffee"
	none := func(*settingsfile.File) {}
	for name, c := range map[string]struct {
		dev, ops string // the lines of their sections
		edit     func(f *settingsfile.File)
		made     []string
		ids      map[string]string // "new": one that wasn't in the file; a group not named here has none
	}{
		"nothing made":           {"id = " + one, "owners = ann", none, nil, map[string]string{"dev": one}},
		"made, no section yet":   {"id = " + one, "owners = ann", none, []string{"qa", "web"}, map[string]string{"dev": one, "qa": "new", "web": "new"}},
		"made with a section":    {"id = " + one, "", func(f *settingsfile.File) { f.SetGroup("qa", "owners", "ann") }, []string{"qa"}, map[string]string{"dev": one, "qa": "new"}},
		"malformed":              {"id = pasted-word", "id = " + two, none, nil, map[string]string{"dev": "new", "ops": two}},
		"copied":                 {"id = " + one, "id = " + one, none, nil, map[string]string{"dev": "new", "ops": "new"}},
		"copied, the copy gone":  {"id = " + one, "id = " + one, func(f *settingsfile.File) { f.RemoveGroup("ops") }, nil, map[string]string{"dev": "new"}},
		"copied by the change":   {"id = " + one, "", func(f *settingsfile.File) { f.SetGroup("ops", "id", one) }, nil, map[string]string{"dev": "new", "ops": "new"}},
		"renamed":                {"id = " + one, "", func(f *settingsfile.File) { f.RenameGroup("dev", "build") }, []string{"build"}, map[string]string{"build": one}},
		"renamed, its id copied": {"id = " + one, "id = " + one, func(f *settingsfile.File) { f.RenameGroup("dev", "build") }, []string{"build"}, map[string]string{"build": "new", "ops": "new"}},
		"made by an ended name":  {"id = " + one, "id = " + two, none, []string{"dev"}, map[string]string{"dev": "new", "ops": two}},
	} {
		f := mustParseConfig(t, fmt.Sprintf("[group dev]\n%s\n[group ops]\n%s\n", c.dev, c.ops))
		c.edit(f)
		if err := GiveGroupIDs(f, c.made); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		ids, faults := groupIDs(mustParseConfig(t, f.Text()))
		if len(faults) > 0 || !slices.Equal(slices.Sorted(maps.Keys(ids)), slices.Sorted(maps.Keys(c.ids))) {
			t.Errorf("%s: ids %v, faults %v, want %v", name, ids, faults, c.ids)
		}
		for g, want := range c.ids {
			if fresh := ids[g] != one && ids[g] != two; want == "new" && !fresh || want != "new" && ids[g] != want {
				t.Errorf("%s: %s has the id %q, want %q", name, g, ids[g], want)
			}
		}
	}
	f := mustParseConfig(t, "[group dev]\nid = pasted-word\n")
	f.SetGroup("dev", "colour", "red")
	if was := f.Text(); GiveGroupIDs(f, []string{"qa"}) == nil || f.Text() != was {
		t.Errorf("a file that can't be read is given ids:\n%s", f.Text())
	}
}

// A section that says only an id is no group, unless a user is in the group
// or another includes it: the settings have neither the group nor its id.
func TestASectionOfAnIDAloneIsNoGroup(t *testing.T) {
	t.Parallel()
	const id = "9f2c41d07ab35e68"
	for name, c := range map[string]struct {
		text  string // after dev's section
		group bool
	}{
		"alone":           {"", false},
		"one is in it":    {"[user ann]\npassword = " + HashPassword("a-password-1") + "\ngroups = dev\n", true},
		"another has it":  {"[group all]\nincludes = dev\n", true},
		"an owner is set": {"owners =\n", true},
	} {
		f := mustParseConfig(t, "[group dev]\nid = "+id+"\n"+c.text)
		s, err := LoadSettings(f)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if _, there := s.Includes["dev"]; !c.group && there || (s.GroupIDs["dev"] == id) != c.group {
			t.Errorf("%s: includes %v, ids %v, want it a group: %v", name, s.Includes, s.GroupIDs, c.group)
		}
		if ended := EndedGroups(f, s.Users, s.Includes); slices.Contains(ended, "dev") == c.group {
			t.Errorf("%s: ended: %v", name, ended)
		}
	}
}
