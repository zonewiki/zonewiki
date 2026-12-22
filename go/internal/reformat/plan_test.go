package reformat

// The format's plan (design-6c section 2, settled 1, 4, 5, 12, O3, O4,
// O7): where each old path goes, read with the old layout's own reading
// (access.OneStorePlaceOf), and what refuses a wiki before anything is
// written.

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"
	"zonewiki/internal/access"

	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki/wikitest"
)

// reformatPlanSettings: the settings of a wiki folder of its own with the
// users named and the spaces' files given (name in .zone/spaces/ → text),
// read as the command reads them (store.SettingsIn).
func reformatPlanSettings(t *testing.T, users []string, spaceFiles map[string]string) *people.Settings {
	t.Helper()
	dir := t.TempDir()
	state := filepath.Join(dir, people.StateDirName)
	var config strings.Builder
	for _, u := range users {
		config.WriteString("[user " + u + "]\npassword = " + people.HashPassword(u) + "\n")
	}
	files := map[string]string{"config": config.String()}
	for name, text := range spaceFiles {
		files[filepath.Join(people.SpaceFilesDir, name)] = text
	}
	for name, text := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(state, name)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(state, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s, err := store.SettingsIn(dir)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// reformatPlanWiki: alice and bob, the made space dev, alice's private
// space journal, all with their files.
func reformatPlanWiki(t *testing.T) *people.Settings {
	return reformatPlanSettings(t, []string{"alice", "bob"}, map[string]string{
		"dev": "members = alice:owns\n", "~alice/journal": "title = Journal\n",
	})
}

// reformatPlanOf: the plan of s with rels and renames, the test failed
// where it refuses.
func reformatPlanOf(t *testing.T, s *people.Settings, rels []string, renames map[string]string) *Plan {
	t.Helper()
	pl, err := NewPlan(s, rels, renames)
	if err != nil {
		t.Fatal(err)
	}
	return pl
}

// reformatPlanRefused: the refusals of the plan of s with rels and
// renames, the test failed where it doesn't refuse.
func reformatPlanRefused(t *testing.T, s *people.Settings, rels []string, renames map[string]string) Refused {
	t.Helper()
	pl, err := NewPlan(s, rels, renames)
	var refused Refused
	if !errors.As(err, &refused) || pl != nil {
		t.Fatalf("plan %+v, error %v: want refused", pl, err)
	}
	return refused
}

// reformatPlanWants: each old rel goes where want says ("" an orphan).
func reformatPlanWants(t *testing.T, pl *Plan, want map[string]string) {
	t.Helper()
	for _, old := range slices.Sorted(maps.Keys(want)) {
		got, ok := pl.Moved(old)
		if !ok {
			got = ""
		}
		if got != want[old] {
			t.Errorf("Moved(%q) = %q, want %q", old, got, want[old])
		}
	}
}

// One rel for each row of section 2's table.
func TestReformatMovedRows(t *testing.T) {
	pl := reformatPlanOf(t, reformatPlanWiki(t), nil, nil)
	reformatPlanWants(t, pl, map[string]string{
		"notes/a.md":                  "main/notes/a.md",
		"index.md":                    "main/index.md",
		"_tasks/open.json":            "main/_tasks/open.json",
		"_assets/x.png":               "main/_assets/x.png",
		"spaces/dev/a.md":             "dev/a.md",
		"spaces/dev/_tasks/open.json": "dev/_tasks/open.json",
		"spaces/~/alice/a.md":         "~/alice/home/a.md",
		"spaces/~/alice/journal/a.md": "~/alice/journal/a.md",
		"spaces/~/bob/journal/a.md":   "~/bob/home/journal/a.md",
		"spaces/~/ghost/a.md":         "",
		"spaces/main/a.md":            "",
		"spaces/x_y/a.md":             "",
		"spaces/a.md":                 "",
		"spaces/~/a.md":               "",
		"spaces":                      "",
		"spaces/dev":                  "",
		".":                           "",
		"../x.md":                     "",
		"/etc/passwd":                 "",
	})
	var keys []string
	for _, sp := range pl.Spaces {
		keys = append(keys, sp.Old+" "+sp.Key)
	}
	want := []string{"spaces/dev dev", " main", "spaces/~/alice ~/alice/home", "spaces/~/alice/journal ~/alice/journal", "spaces/~/bob ~/bob/home"}
	if !slices.Equal(keys, want) {
		t.Errorf("spaces table %q, want %q", keys, want)
	}
}

// A folder's name is read in any case, as the old layout reads it
// (settled 1): never a literal prefix.
func TestReformatMovedFoldsCase(t *testing.T) {
	pl := reformatPlanOf(t, reformatPlanWiki(t), nil, nil)
	reformatPlanWants(t, pl, map[string]string{
		"Spaces/dev/x.md":             "dev/x.md",
		"spaces/Dev/X.md":             "dev/X.md",
		"ſpaces/dev/x.md":             "dev/x.md",
		"spaces/~/Alice/x.md":         "~/alice/home/x.md",
		"spaces/~/alice/Journal/x.md": "~/alice/journal/x.md",
		"spaces/~/alice/../bob/x.md":  "~/bob/home/x.md",
		"spaces/dev/../../x.md":       "main/x.md",
		"spaces/lİft/x.md":            "",
	})
}

// For every rel the plan lays out, the new rel is in the store of its
// space's key as the new layout reads it (StoreOf), and that key is the
// new layout's folder of the place the old layout reads the old rel in,
// renamed as --rename says: a made and a private space with their files,
// both renamed.
func TestReformatMovedAgreesWithStoreOf(t *testing.T) {
	_, config := wikitest.ConfigWikiSpaces(t, "[user alice]\npassword = "+people.HashPassword("a")+"\n[user bob]\npassword = "+people.HashPassword("b")+"\n",
		map[string]string{"dev": "members = alice:owns\n", "~alice/journal": "title = Journal\n"})
	renames := map[string]string{"dev": "devs", "~alice/journal": "diary"}
	renamedKey := map[string]string{"dev": "devs", "~/alice/journal": "~/alice/diary"}
	s, err := store.SettingsIn(filepath.Dir(filepath.Dir(config)))
	if err != nil {
		t.Fatal(err)
	}
	rels := []string{"a.md", "wiki-guide.md", "private/alice/x.md", "spaces/dev/a/b.md", "spaces/ops/x.md",
		"spaces/~/alice/x.md", "spaces/~/alice/journal/x.md", "spaces/~/bob/notes/x.md",
		"spaces/~/ghost/x.md", "spaces/x.md", "spaces/main/x.md"}
	pl := reformatPlanOf(t, s, rels, renames)
	var orphans []string
	renamedSeen := map[string]bool{}
	for _, old := range append(rels, "spaces/Dev/c.md", "Spaces/~/Alice/y.md") {
		moved, ok := pl.Moved(old)
		p := access.OneStorePlaceOf(s, old)
		if p.Kind == place.OfGuide {
			p = place.Everyone() // the guide lies in the main space's folder
		}
		want, has := place.SpaceStores.Folder(p)
		if ok != has {
			t.Errorf("%s: laid out %v, PlaceOf %+v has a folder %v", old, ok, p, has)
			continue
		}
		if !ok {
			if slices.Contains(rels, old) {
				orphans = append(orphans, old)
			}
			continue
		}
		if renamed, ok := renamedKey[want]; ok {
			want, renamedSeen[renamed] = renamed, true
		}
		if key, _, in := place.StoreOf(place.SpaceStores, moved); !in || key != want {
			t.Errorf("%s → %s: in store %q (%v), want %q", old, moved, key, in, want)
		}
	}
	if len(renamedSeen) != len(renamedKey) {
		t.Errorf("renamed keys met %v, want all of %v", renamedSeen, renamedKey)
	}
	slices.Sort(orphans)
	if !slices.Equal(pl.Orphans, orphans) || len(orphans) != 3 {
		t.Errorf("orphans %q, want those PlaceOf reads as no one's: %q", pl.Orphans, orphans)
	}
}

// A made space's folder is that space's with or without its file
// (settled 4): laid out, and a row of the table.
func TestReformatMadeSpaceWithoutFileIsItsSpace(t *testing.T) {
	pl := reformatPlanOf(t, reformatPlanWiki(t), []string{"spaces/ops/x.md", "spaces/ops/y.md"}, nil)
	reformatPlanWants(t, pl, map[string]string{"spaces/ops/x.md": "ops/x.md"})
	if !slices.ContainsFunc(pl.Spaces, func(sp Space) bool { return sp.Key == "ops" && sp.Old == "spaces/ops" }) {
		t.Errorf("no row for ops: %+v", pl.Spaces)
	}
	if len(pl.Orphans) != 0 {
		t.Errorf("orphans %q, want none", pl.Orphans)
	}
}

// A private space's folder without its file is that user's personal
// space's folder (settled 4), not an orphan.
func TestReformatPrivateFolderWithoutFileIsHome(t *testing.T) {
	rels := []string{"spaces/~/alice/notes/x.md", "spaces/~/bob/journal/x.md", "spaces/~/ghost/a.md", "spaces/stray.md"}
	pl := reformatPlanOf(t, reformatPlanWiki(t), rels, nil)
	reformatPlanWants(t, pl, map[string]string{"spaces/~/alice/notes/x.md": "~/alice/home/notes/x.md",
		"spaces/~/bob/journal/x.md": "~/bob/home/journal/x.md"})
	if want := []string{"spaces/stray.md", "spaces/~/ghost/a.md"}; !slices.Equal(pl.Orphans, want) {
		t.Errorf("orphans %q, want %q", pl.Orphans, want)
	}
}

// 0.7's private/ and groups/ at the top are the main space's folders as
// any other (O3): laid out under main/, and named for the report.
func TestReformatTopPrivateGroupsUnderMain(t *testing.T) {
	rels := []string{"private/alice/x.md", "groups/dev/y.md", "groups.md", "notes/z.md"}
	pl := reformatPlanOf(t, reformatPlanWiki(t), rels, nil)
	reformatPlanWants(t, pl, map[string]string{"private/alice/x.md": "main/private/alice/x.md", "groups/dev/y.md": "main/groups/dev/y.md"})
	if !pl.OldFile("notes/z.md") || pl.OldFile("notes/y.md") {
		t.Errorf("OldFile: notes/z.md %v, notes/y.md %v; want true, false", pl.OldFile("notes/z.md"), pl.OldFile("notes/y.md"))
	}
	if want := []string{"groups", "private"}; !slices.Equal(pl.Former, want) {
		t.Errorf("former folders %q, want %q", pl.Former, want)
	}
}

// A space named as the new layout's own folders (settled 12, O4) refuses
// until the run names a new name: a made space's with a file or only a
// folder, and a private space home.
func TestReformatRefusesReservedWithoutRename(t *testing.T) {
	s := reformatPlanSettings(t, []string{"alice"}, map[string]string{"groups": "members = alice:owns\n", "~alice/home": "title = Home\n"})
	refused := reformatPlanRefused(t, s, []string{"spaces/spaces/x.md", "spaces/home/y.md"}, nil)
	var got []string
	for _, r := range refused {
		got = append(got, r.Error())
	}
	want := []string{
		"reserved: spaces/~/alice/home: the new layout keeps its name; name a new one: --rename ~alice/home=<name>",
		"reserved: spaces/groups: the new layout keeps its name; name a new one: --rename groups=<name>",
		"reserved: spaces/spaces: the new layout keeps its name; name a new one: --rename spaces=<name>",
		"reserved: spaces/home: the new layout keeps its name; name a new one: --rename home=<name>",
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("refused\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if !strings.Contains(refused.Error(), "\n") {
		t.Errorf("Refused.Error() %q: want one reason a line", refused.Error())
	}
}

// A rename maps the space's folder, its rows and every path in it to the
// new name; a rename of no space, to a name no space may have, or onto
// another space refuses.
func TestReformatRenameMapsSpace(t *testing.T) {
	s := reformatPlanSettings(t, []string{"alice"}, map[string]string{"groups": "members = alice:owns\n",
		"dev": "members = alice:owns\n", "~alice/home": "title = Home\n"})
	renames := map[string]string{"groups": "teams", "~alice/home": "diary"}
	pl := reformatPlanOf(t, s, []string{"spaces/groups/a.md"}, renames)
	reformatPlanWants(t, pl, map[string]string{"spaces/groups/a.md": "teams/a.md", "spaces/~/alice/home/b.md": "~/alice/diary/b.md",
		"spaces/dev/c.md": "dev/c.md"})
	if !slices.ContainsFunc(pl.Spaces, func(sp Space) bool {
		return sp.Old == "spaces/groups" && sp.Key == "teams" && sp.Place == (place.Place{Kind: place.OfSpace, Name: "groups"})
	}) {
		t.Errorf("no row spaces/groups → teams: %+v", pl.Spaces)
	}
	for _, bad := range []struct {
		renames map[string]string
		word    string
	}{
		{map[string]string{"groups": "teams", "~alice/home": "diary", "ops": "x"}, "rename"},
		{map[string]string{"groups": "Teams", "~alice/home": "diary"}, "rename"},
		{map[string]string{"groups": "spaces", "~alice/home": "diary"}, "rename"},
		{map[string]string{"groups": "dev", "~alice/home": "diary"}, "collision"},
		{map[string]string{"groups": "teams", "~alice/home": "index"}, "rename"},
		{map[string]string{"groups": "teams", "~alice/home": "diary", "dev": ""}, "rename"},
	} {
		refused := reformatPlanRefused(t, s, nil, bad.renames)
		if len(refused) != 1 || refused[0].Word != bad.word {
			t.Errorf("%v: refused %v, want one %s", bad.renames, refused, bad.word)
		}
	}
}

// Two spellings of one old folder (the old layout reads both as one, a
// case-sensitive volume keeps both) refuse, both named.
func TestReformatRefusesCaseCollision(t *testing.T) {
	for _, rels := range [][]string{
		{"spaces/Dev/a.md", "spaces/dev/b.md"},
		{"spaces/~/Alice/a.md", "spaces/~/alice/b.md"},
		{"spaces/~/alice/Journal/a.md", "spaces/~/alice/journal/b.md"},
		{"Spaces/dev/a.md", "spaces/dev/b.md"},
	} {
		refused := reformatPlanRefused(t, reformatPlanWiki(t), append(rels, rels[0]), nil)
		if len(refused) != 1 || refused[0].Word != "collision" || !strings.Contains(refused[0].Text, rels[0][:strings.LastIndex(rels[0], "/")]) ||
			!strings.Contains(refused[0].Text, rels[1][:strings.LastIndex(rels[1], "/")]) {
			t.Errorf("%q: refused %v, want one collision naming both folders", rels, refused)
		}
	}
}

// A space's file that can't be read refuses, named (settled 5): never
// read as no space, so its folder never as the personal space's.
func TestReformatRefusesUnreadableSpaceFile(t *testing.T) {
	s := reformatPlanSettings(t, []string{"alice"}, map[string]string{"~alice/journal": "", "dev": "nonsense = 1\n", "main": ""})
	refused := reformatPlanRefused(t, s, []string{"spaces/~/alice/journal/x.md"}, nil)
	var got []string
	for _, r := range refused {
		if r.Word != "space" {
			t.Errorf("refused %v, want space", r)
		}
		got = append(got, strings.Fields(r.Text)[0])
	}
	if want := []string{".zone/spaces/dev", ".zone/spaces/main", ".zone/spaces/~alice/journal"}; !slices.Equal(got, want) {
		t.Errorf("refused %q, want %q", got, want)
	}
}

// A made space's file or main's that is a link is not read as none: the
// plan refuses, naming each, or the space would lose its member list.
func TestReformatRefusesLinkedSpaceFile(t *testing.T) {
	dir := t.TempDir()
	files := filepath.Join(dir, people.StateDirName, people.SpaceFilesDir)
	if err := errors.Join(os.MkdirAll(files, 0o700),
		os.WriteFile(filepath.Join(dir, people.StateDirName, "config"), []byte("[user alice]\npassword = "+people.HashPassword("a")+"\n"), 0o600),
		os.WriteFile(filepath.Join(dir, "away"), []byte("members = alice:owns\n"), 0o600),
		os.Symlink(filepath.Join(dir, "away"), filepath.Join(files, "main")), os.Symlink(filepath.Join(dir, "away"), filepath.Join(files, "dev"))); err != nil {
		t.Fatal(err)
	}
	s, err := store.SettingsIn(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, err = NewPlan(s, []string{"index.md"}, nil)
	for _, file := range []string{".zone/spaces/dev can't be read", ".zone/spaces/main can't be read"} {
		if err == nil || !strings.Contains(err.Error(), file) {
			t.Errorf("the plan: %v; want refused, saying %q", err, file)
		}
	}
}

// A wiki with no users refuses (O7, until 6e), and so do no settings.
func TestReformatRefusesNoUsers(t *testing.T) {
	for _, s := range []*people.Settings{reformatPlanSettings(t, nil, nil), nil} {
		refused := reformatPlanRefused(t, s, []string{"a.md"}, nil)
		if len(refused) != 1 || refused[0].Word != "no-users" {
			t.Errorf("refused %v, want no-users", refused)
		} else if want := "restore its settings file (.zone/config) from a backup"; !strings.Contains(refused[0].Text, want) {
			t.Errorf("refused with %q, want %q", refused[0].Text, want)
		}
	}
}

// The stage's state hook on files with nothing to move: none written
// nor archived, so the stage copies each as it is.
func TestReformatStateKeepsFilesWithNothingToMove(t *testing.T) {
	pl := reformatPlanOf(t, reformatPlanWiki(t), nil, nil)
	old := fstest.MapFS{"config": {Data: []byte("noshare = #x\n")}, "watch/alice.json": {Data: []byte("{}")}}
	in := StateIn{Plan: pl, Old: old, Now: time.Now(), OldHead: "def"}
	if out, err := State(in); err != nil || out.Write != nil || out.Archive != nil || !reflect.DeepEqual(out.Report, StateReport{}) {
		t.Errorf("State: %+v, %v; want every file copied as it is", out, err)
	}
}

// A space of a kind with no folder of the old layout (a guide's, a task's:
// SpacesKept yields neither today, so NewPlan can't hand one) refuses as
// space, never read as the main space's old folder.
func TestReformatTableRefusesAKindWithoutFolder(t *testing.T) {
	for _, p := range []place.Place{{Kind: place.OfGuide}, place.PlaceOfTask("t1")} {
		pl := &Plan{renames: map[string]string{}}
		refused := pl.table([]place.Place{p})
		if len(refused) != 1 || refused[0].Word != "space" || len(pl.Spaces) != 0 {
			t.Errorf("%+v: refused %v, spaces %v; want one space refusal and no space", p, refused, pl.Spaces)
		}
	}
}

// A space's old folder itself is no page under it: it moves nowhere;
// the top of the wiki holds the spaces' folders.
func TestReformatPlanSpaceFolderItself(t *testing.T) {
	pl := reformatPlanOf(t, reformatPlanWiki(t), reformatLinksRels, nil)
	reformatPlanWants(t, pl, map[string]string{"spaces/dev": "", "spaces/~/alice": ""})
	if !pl.holdsSpace("") {
		t.Error("the top of a wiki with spaces holds none")
	}
}

// The redirect table the format writes answers each path as Moved does,
// orphans included, for the rows of the tests above (renamed spaces too).
func TestRedirectsToEqualsMoved(t *testing.T) {
	for _, renames := range []map[string]string{nil, {"dev": "devs", "~alice/journal": "diary"}} {
		pl := reformatPlanOf(t, reformatPlanWiki(t), []string{"a.md"}, renames)
		out, err := State(StateIn{Plan: pl, Old: fstest.MapFS{}})
		if err != nil {
			t.Fatal(err)
		}
		table, err := place.ParseRedirects(out.Write[place.RedirectsName])
		if err != nil {
			t.Fatal(err)
		}
		for _, old := range []string{
			"notes/a.md", "index.md", "_tasks/open.json", "_assets/x.png", "spaces/dev/a.md", "spaces/dev/_tasks/open.json",
			"spaces/~/alice/a.md", "spaces/~/alice/journal/a.md", "spaces/~/bob/journal/a.md", "spaces/~/ghost/a.md",
			"spaces/main/a.md", "spaces/x_y/a.md", "spaces/a.md", "spaces/~/a.md", "spaces", "spaces/dev", ".", "../x.md", "/etc/passwd",
			"Spaces/dev/x.md", "spaces/Dev/X.md", "ſpaces/dev/x.md", "spaces/~/Alice/x.md", "spaces/~/alice/Journal/x.md",
			"spaces/~/alice/../bob/x.md", "spaces/dev/../../x.md", "spaces/lİft/x.md",
		} {
			want, wok := pl.Moved(old)
			got, ok := table.To(old)
			if got != want || ok != wok {
				t.Errorf("renames %v: To(%q) = %q, %v; Moved = %q, %v", renames, old, got, ok, want, wok)
			}
		}
	}
}
