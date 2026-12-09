// Tests of the upgrade to spaces (the upgrade_*.go files), which runs once
// per wiki, at the start that upgrades it, and is frozen but for fixes.

package wiki

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
)

// spaceFileText: the space name's file as it is on disk, "" for none.
func spaceFileText(wk *Wiki, name string) string {
	b, _ := os.ReadFile(wk.StatePath(people.SpaceFilesDir, name))
	return string(b)
}

// The move writes, before any folder moves, a space's file for each
// group's folder it moves: @<group>:writes and the group's owners as its
// owners (none where it had none, and no admins), so each group's space is
// its people's and its owners manage it; none for a group with no folder,
// nor for a folder of a group no setting names (old), which stays no
// one's; and the main space's file, everyone:writes and admins:owns. Each
// is a line of .zone/spaces.log by Zonewiki.
func TestMoveToSpacesWritesTheSpacesFiles(t *testing.T) {
	t.Parallel()
	wk := oldLayoutWiki(t)
	if _, err := startMove(t, wk); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"main": "everyone:writes, admins:owns", "dev": "@dev:writes", "ops": "@ops:writes, bob:owns",
		"old": "", "qa": ""} {
		if want != "" {
			want = "members = " + want + "\n"
		}
		if got := spaceFileText(wk, name); got != want {
			t.Errorf("%s's file: %q, not %q", name, got, want)
		}
	}
	for name, who := range map[string][]string{"dev": {"alice"}, "ops": {"bob"}, "old": nil} {
		if got := wk.PlaceSeers(access.SpacePlace(name)); !slices.Equal(got, who) {
			t.Errorf("the space %s is seen by %v, not %v", name, got, who)
		}
	}
	if !wk.ManagesSpace(access.AsUser("bob"), "ops") || wk.ManagesSpace(access.AsUser("alice"), "dev") || wk.ManagesSpace(access.AsUser("bob"), "dev") {
		t.Error("who manages the groups' spaces isn't their owners")
	}
	if got := wk.PlaceSeers(place.Everyone()); !slices.Equal(got, []string{"alice", "bob"}) {
		t.Errorf("the main space is seen by %v", got)
	}
	log := fileText(t, wk.StatePath(people.SpacesLogName))
	for _, want := range []string{`"space":"dev","added":["@dev:writes"]`, `"space":"ops","added":["@ops:writes","bob:owns"]`,
		`"space":"main","added":["everyone:writes","admins:owns"]`} {
		if !strings.Contains(log, want) {
			t.Errorf("the log doesn't say %s:\n%s", want, log)
		}
	}
	if strings.Contains(log, `"space":"qa"`) || strings.Contains(log, `"space":"old"`) {
		t.Error("qa, with no folder, or old, of no group, is in the log")
	}
	if said := strings.Join(wk.SpacesStartLines(), "\n"); !strings.Contains(said, "spaces/old: no space's file names them") {
		t.Errorf("the start doesn't name spaces/old: %q", said)
	}
}

// A space's file there already that says what the move would write (in any
// order) is kept as it is, and the dry run says so; one that says anything
// else stops the start before anything changes, naming the file, and the
// dry run says the same; a start that goes on with the move and finds such
// a file stops too.
func TestMoveToSpacesSpaceFileThereAlready(t *testing.T) {
	t.Parallel()
	write := func(t *testing.T, wk *Wiki, name, text string) {
		t.Helper()
		_ = os.MkdirAll(wk.StatePath(people.SpaceFilesDir), 0o700)
		if err := os.WriteFile(wk.StatePath(people.SpaceFilesDir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("the same", func(t *testing.T) {
		wk := oldLayoutWiki(t)
		write(t, wk, "ops", "members = bob:owns,@ops\n")
		lines, err := wk.SpacesMoveDryRun()
		if err != nil || !strings.Contains(strings.Join(lines, "\n"), "It keeps .zone/spaces/ops as it is.") {
			t.Errorf("the dry run: %v\n%s", err, strings.Join(lines, "\n"))
		}
		if _, err := startMove(t, wk); err != nil {
			t.Fatal(err)
		}
		if got := spaceFileText(wk, "ops"); got != "members = bob:owns,@ops\n" {
			t.Errorf("ops's file was written again: %q", got)
		}
	})
	t.Run("another", func(t *testing.T) {
		wk := oldLayoutWiki(t)
		write(t, wk, "dev", "members = @dev:writes, bob:owns\n")
		before := wikiFiles(t, wk)
		want := ".zone/spaces/dev is there already and says other than the move writes for the group dev's folder (members = @dev:writes)"
		if _, err := wk.SpacesMoveDryRun(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("the dry run: %v", err)
		}
		if _, err := startMove(t, wk); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("the start: %v", err)
		}
		sameFiles(t, before, wikiFiles(t, wk))
	})
	t.Run("another when a start goes on", func(t *testing.T) {
		wk := oldLayoutWiki(t)
		m := beginMove(t, wk)
		write(t, wk, "dev", "title = Dev\nmembers = @dev:writes\n")
		if _, err := startMove(t, wk); err == nil || !strings.Contains(err.Error(), ".zone/spaces/dev is there already") {
			t.Errorf("the start after: %v", err)
		}
		if !pagefiles.Exists(filepath.Join(wk.Cfg.Data, "groups/dev")) || !pagefiles.Exists(wk.spacesJournal()) || len(m.Folders) == 0 {
			t.Error("the folders moved, or the journal went")
		}
	})
}

// A wiki with users in format 1 with nothing to move gets the main space's
// file at the upgrade, unless it has one, which is left as it is; a wiki
// in format 2 without one isn't mended: its main space stays no one's,
// and the start says so.
func TestMoveToSpacesMainSpaceAtTheUpgrade(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ format, there, want string }{
		{"1", "", "members = everyone:writes, admins:owns\n"},
		{"1", "members = @dev:owns\n", "members = @dev:owns\n"},
		{"2", "", ""},
	} {
		wk := layoutWiki(t, c.format, "index.md", "# H\n")
		_ = os.Remove(wk.StatePath(people.SpaceFilesDir, place.MainSpaceFile))
		if c.there != "" {
			_ = os.WriteFile(wk.StatePath(people.SpaceFilesDir, place.MainSpaceFile), []byte(c.there), 0o600)
		}
		wk.TakeSpacesNow()
		lines, _ := wk.SpacesMoveDryRun()
		if said := strings.Contains(strings.Join(lines, "\n"), "It writes the main space's member list"); said != (c.format == "1" && c.there == "") {
			t.Errorf("format %s, %q: the dry run says %q", c.format, c.there, lines)
		}
		if _, err := startMove(t, wk); err != nil {
			t.Fatal(err)
		}
		if got := spaceFileText(wk, place.MainSpaceFile); got != c.want {
			t.Errorf("format %s, %q: the main space's file %q", c.format, c.there, got)
		}
		said := strings.Join(wk.SpacesStartLines(), "\n")
		if strings.Contains(said, ".zone/spaces/main isn't there") != (c.want == "") {
			t.Errorf("format %s, %q: the start says %q", c.format, c.there, said)
		}
	}
}

// The dry run names each space's file the start writes, with what it
// says, before the folders that move; none for a group with no folder, nor
// for a folder of no group, which is said to be no one's.
func TestMoveToSpacesDryRunSaysTheSpacesFiles(t *testing.T) {
	t.Parallel()
	wk := oldLayoutWiki(t)
	lines, err := wk.SpacesMoveDryRun()
	if err != nil {
		t.Fatal(err)
	}
	said := strings.Join(lines, "\n")
	for _, want := range []string{"Before any folder moves, it writes the spaces' member lists:", "  .zone/spaces/dev: members = @dev:writes\n",
		"  .zone/spaces/ops: members = @ops:writes, bob:owns\n", "  .zone/spaces/main: members = everyone:writes, admins:owns", "groups/ops/ to spaces/ops/ (the group ops's, whoever is in it, and its owners bob",
		"groups/old/ to spaces/old/ (no such group: no space's file is written for it, so it is seen by no one"} {
		if !strings.Contains(said, want) {
			t.Errorf("the dry run doesn't say %q:\n%s", want, said)
		}
	}
	if strings.Contains(said, "spaces/qa") || strings.Contains(said, ".zone/spaces/old") || strings.Index(said, ".zone/spaces/dev") > strings.Index(said, "The start moves:") {
		t.Errorf("a space for qa, or the files after the folders:\n%s", said)
	}
}

// A connection limited to groups before spaces (.zone/grants' "groups")
// reaches after the move exactly what it reached: the spaces of those
// groups' folders and the main space, the user's private pages; one given
// a group with no folder reaches no space of it, and no space can be made
// under that name while the limit is there. The file isn't rewritten: the
// old form is read as spaces (Grant.UnmarshalJSON).
func TestMoveToSpacesConnectionsLimitedByGroup(t *testing.T) {
	t.Parallel()
	wk := oldLayoutWiki(t)
	later := time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)
	grants := `[{"id": "a-dev", "user": "alice", "groups": ["dev"], "refresh_expires": "` + later + `"},` +
		`{"id": "a-qa", "user": "alice", "groups": ["qa"], "refresh_expires": "` + later + `"},` +
		`{"id": "b-ops", "user": "bob", "groups": ["ops"], "no_private": true, "refresh_expires": "` + later + `"}]`
	if err := os.WriteFile(wk.GrantsPath(), []byte(grants), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := startMove(t, wk); err != nil {
		t.Fatal(err)
	}
	if got := fileText(t, wk.GrantsPath()); got != grants {
		t.Errorf("the grants were rewritten: %s", got)
	}
	read, err := wk.ReadGrants()
	if err != nil || len(read) != 3 {
		t.Fatalf("the grants: %v %v", read, err)
	}
	reach := map[string]map[string]bool{
		"a-dev": {"spaces/dev/roadmap": true, "index": true, "spaces/~/alice/plan": true, "spaces/ops/notes": false},
		"a-qa":  {"spaces/dev/roadmap": false, "index": true, "spaces/~/alice/plan": true},
		"b-ops": {"spaces/ops/notes": true, "index": true, "spaces/~/bob/diary": false, "spaces/dev/roadmap": false},
	}
	for _, g := range read {
		for slug, want := range reach[g.ID] {
			if got := wk.CanSee(g.Less.Asker(g.User), slug); got != want {
				t.Errorf("%s reaches %s: %v", g.ID, slug, got)
			}
		}
	}
	if !wk.SpaceNameTaken("qa") {
		t.Error("a space named qa could be made, and the connection given the group qa would reach it")
	}
	if _, err := wk.MakeSpaceOp(access.AsUser("alice"), "qa", "", nil); err == nil {
		t.Error("alice made a space named qa")
	}
}

// A wiki in format 2 whose spaces/ holds folders with no space's file (a
// development build's, or one put together by hand) isn't mended: no list
// is guessed from a group's name, the folder stays no one's, and the
// start names it with what an admin does.
func TestSpacesStartLinesNameFoldersWithNoFile(t *testing.T) {
	t.Parallel()
	wk := layoutWiki(t, "2", "spaces/dev/roadmap.md", "# R\n", "spaces/research/x.md", "# X\n", "spaces/~/alice/p.md", "# P\n")
	_ = os.Remove(wk.StatePath(people.SpaceFilesDir, "dev")) // layoutWiki's helper wrote it for the group dev
	wk.TakeSpacesNow()
	if _, err := startMove(t, wk); err != nil {
		t.Fatal(err)
	}
	if spaceFileText(wk, "dev") != "" || wk.CanSee(access.AsUser("alice"), "spaces/dev/roadmap") {
		t.Error("a list was guessed for spaces/dev from the group's name")
	}
	said := strings.Join(wk.SpacesStartLines(), "\n")
	if !strings.Contains(said, "spaces/dev, spaces/research: no space's file names them") || !strings.Contains(said, "--existing-folder") {
		t.Errorf("the start says %q", said)
	}
}

// oldLayoutSettings: oldLayoutWiki's settings file with more after its
// users (groups, their owners), taken up.
func oldLayoutSettings(t *testing.T, wk *Wiki, groups string) {
	t.Helper()
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
	}
	if err := os.WriteFile(wk.ConfigPath(), []byte(user("alice", "groups = dev\n")+user("bob", "")+groups), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.ReloadSettings()
}

// A space's file there already for the folder of a group no setting names
// (one a start wrote before it stopped, the group taken out of the settings
// since) stops the start: kept, it would take in
// the group's owners then, and whoever a group of that name added later
// would; the dry run says the same, and nothing is changed.
func TestMoveToSpacesFileOfAGroupNoSettingNames(t *testing.T) {
	t.Parallel()
	want := ".zone/spaces/ops is there already, and no setting names the group ops whose folder moves to spaces/ops: remove it, or add the group"
	{
		wk := oldLayoutWiki(t)
		if m, err := wk.planSpacesMove(wk.Settings(), 1); err != nil || m.stopped() != nil || wk.writeSpaceFiles(m) != nil {
			t.Fatalf("a start's beginning: %v %v", err, m.stopped())
		}
		if spaceFileText(wk, "ops") == "" {
			t.Fatalf("no file for ops")
		}
		oldLayoutSettings(t, wk, "[group qa]\nowners = alice\n")
		before := wikiFiles(t, wk)
		lines, err := wk.SpacesMoveDryRun()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("the dry run's stop: %v", err)
		}
		if said := strings.Join(lines, "\n"); !strings.Contains(said, "groups/ops/ to spaces/ops/ (no such group, and .zone/spaces/ops is there: "+
			"the start stops until it is removed or the group added)") {
			t.Errorf("the dry run says:\n%s", said)
		}
		if _, err := startMove(t, wk); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("the start: %v", err)
		}
		sameFiles(t, before, wikiFiles(t, wk))
	}
}

// A group's owner who is no user (taken out since; the settings keep the
// name) isn't written into the group's space: an entry naming no one
// would take in a user of that name added later. The log says so.
func TestMoveToSpacesLeavesOutOwnersWhoAreNoUsers(t *testing.T) {
	wk := oldLayoutWiki(t)
	oldLayoutSettings(t, wk, "[group ops]\nowners = bob, ghost\n[group qa]\nowners = alice\n")
	if got := wk.Settings().Owners["ops"]; len(got) != 2 {
		t.Fatalf("ops's owners as read: %v", got)
	}
	var err error
	logged := stderrOf(t, func() { _, err = startMove(t, wk) })
	if err != nil {
		t.Fatal(err)
	}
	if got := spaceFileText(wk, "ops"); got != "members = @ops:writes, bob:owns\n" {
		t.Errorf("ops's file: %q", got)
	}
	if !strings.Contains(logged, "the group ops's owner ghost is left out of .zone/spaces/ops: no user is called so") {
		t.Errorf("the log: %q", logged)
	}
}
