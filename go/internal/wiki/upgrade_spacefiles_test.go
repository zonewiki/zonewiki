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
)

// spaceFileText: the space name's file as it is on disk, "" for none.
func spaceFileText(wk *Wiki, name string) string {
	b, _ := os.ReadFile(wk.StatePath(spaceFilesDir, name))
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
		if got := wk.PlaceSeers(spacePlace(name)); !slices.Equal(got, who) {
			t.Errorf("the space %s is seen by %v, not %v", name, got, who)
		}
	}
	if !wk.ManagesSpace(AsUser("bob"), "ops") || wk.ManagesSpace(AsUser("alice"), "dev") || wk.ManagesSpace(AsUser("bob"), "dev") {
		t.Error("who manages the groups' spaces isn't their owners")
	}
	if got := wk.PlaceSeers(Everyone()); !slices.Equal(got, []string{"alice", "bob"}) {
		t.Errorf("the main space is seen by %v", got)
	}
	log := fileText(t, wk.StatePath(spacesLogName))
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
		_ = os.MkdirAll(wk.StatePath(spaceFilesDir), 0o700)
		if err := os.WriteFile(wk.StatePath(spaceFilesDir, name), []byte(text), 0o600); err != nil {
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
		if !Exists(filepath.Join(wk.Cfg.Data, "groups/dev")) || !Exists(wk.spacesJournal()) || len(m.Folders) == 0 {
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
		_ = os.Remove(wk.StatePath(spaceFilesDir, mainSpaceFile))
		if c.there != "" {
			_ = os.WriteFile(wk.StatePath(spaceFilesDir, mainSpaceFile), []byte(c.there), 0o600)
		}
		wk.takeSpacesNow()
		lines, _ := wk.SpacesMoveDryRun()
		if said := strings.Contains(strings.Join(lines, "\n"), "It writes the main space's member list"); said != (c.format == "1" && c.there == "") {
			t.Errorf("format %s, %q: the dry run says %q", c.format, c.there, lines)
		}
		if _, err := startMove(t, wk); err != nil {
			t.Fatal(err)
		}
		if got := spaceFileText(wk, mainSpaceFile); got != c.want {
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
	if err := os.WriteFile(wk.grantsPath(), []byte(grants), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := startMove(t, wk); err != nil {
		t.Fatal(err)
	}
	if got := fileText(t, wk.grantsPath()); got != grants {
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
	if _, err := wk.MakeSpaceOp(AsUser("alice"), "qa", "", nil); err == nil {
		t.Error("alice made a space named qa")
	}
}

// When the first users come while Zonewiki runs and the move is due, the
// spaces' files of the groups' folders it moves and the main space's are
// written then; the next start keeps them as they are by then, also when
// an owner changed a list meanwhile. With what would stop the move, no
// group's file is written, the main space's is.
func TestMoveToSpacesUsersCameWritesTheSpacesFiles(t *testing.T) {
	t.Parallel()
	wk := oldLayoutWiki(t)
	coming := &Settings{Users: wk.Settings().Users, Owners: wk.Settings().Owners}
	wk.Settings().Users = nil
	wk.usersCame(&Settings{}, coming, nil)
	if got := spaceFileText(wk, "ops"); got != "members = @ops:writes, bob:owns\n" {
		t.Errorf("ops's file as the users came: %q", got)
	}
	wk.Settings().Users = coming.Users
	wk.takeSpacesNow()
	if err := wk.SetSpaceMembers("bob", "ops", []SpaceEntry{{"@ops", SpaceWrites}, {"bob", SpaceOwns}, {"alice", SpaceWrites}}); err != nil {
		t.Fatal(err)
	}
	if _, err := startMove(t, wk); err != nil {
		t.Fatal(err)
	}
	if got := spaceFileText(wk, "ops"); got != "members = @ops:writes, bob:owns, alice:writes\n" {
		t.Errorf("ops's file after the start: %q", got)
	}

	stopped := layoutWiki(t, "1", "groups/dev/x.md", "# X\n", "spaces/vienna/office.md", "# O\n")
	_ = os.RemoveAll(stopped.StatePath(spaceFilesDir))
	users := stopped.Settings().Users
	stopped.Settings().Users = nil
	stopped.usersCame(&Settings{}, &Settings{Users: users}, nil)
	if spaceFileText(stopped, "dev") != "" || spaceFileText(stopped, mainSpaceFile) == "" {
		t.Errorf("with a stop: dev's file %q, the main space's %q", spaceFileText(stopped, "dev"), spaceFileText(stopped, mainSpaceFile))
	}
}

// A wiki in format 2 whose spaces/ holds folders with no space's file (a
// development build's, or one put together by hand) isn't mended: no list
// is guessed from a group's name, the folder stays no one's, and the
// start names it with what an admin does.
func TestSpacesStartLinesNameFoldersWithNoFile(t *testing.T) {
	t.Parallel()
	wk := layoutWiki(t, "2", "spaces/dev/roadmap.md", "# R\n", "spaces/research/x.md", "# X\n", "spaces/~/alice/p.md", "# P\n")
	_ = os.Remove(wk.StatePath(spaceFilesDir, "dev")) // layoutWiki's helper wrote it for the group dev
	wk.takeSpacesNow()
	if _, err := startMove(t, wk); err != nil {
		t.Fatal(err)
	}
	if spaceFileText(wk, "dev") != "" || wk.CanSee(AsUser("alice"), "spaces/dev/roadmap") {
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
		return "[user " + name + "]\npassword = " + HashPassword(name+"-pw") + "\n" + more
	}
	if err := os.WriteFile(wk.ConfigPath(), []byte(user("alice", "groups = dev\n")+user("bob", "")+groups), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.ReloadSettings()
}

// usersComeWhileRunning: the first users come with a change of the
// settings while Zonewiki runs (usersCame), and are then in effect.
func usersComeWhileRunning(wk *Wiki) {
	coming := &Settings{Users: wk.Settings().Users, Owners: wk.Settings().Owners}
	wk.Settings().Users = nil
	wk.usersCame(&Settings{}, coming, nil)
	wk.Settings().Users = coming.Users
	wk.takeSpacesNow()
}

// A space's file there already for the folder of a group no setting names
// (one a start wrote before it stopped, the group taken out of the settings
// since) stops the start, the move marked due too: kept, it would take in
// the group's owners then, and whoever a group of that name added later
// would; the dry run says the same, and nothing is changed.
func TestMoveToSpacesFileOfAGroupNoSettingNames(t *testing.T) {
	t.Parallel()
	want := ".zone/spaces/ops is there already, and no setting names the group ops whose folder moves to spaces/ops: remove it, or add the group"
	for _, due := range []bool{false, true} {
		wk := oldLayoutWiki(t)
		if due {
			usersComeWhileRunning(wk)
		} else if m, err := wk.planSpacesMove(wk.Settings(), 1); err != nil || m.stopped() != nil || wk.writeSpaceFiles(m) != nil {
			t.Fatalf("a start's beginning: %v %v", err, m.stopped())
		}
		if spaceFileText(wk, "ops") == "" {
			t.Fatalf("due %v: no file for ops", due)
		}
		oldLayoutSettings(t, wk, "[group qa]\nowners = alice\n")
		before := wikiFiles(t, wk)
		lines, err := wk.SpacesMoveDryRun()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("due %v: the dry run's stop: %v", due, err)
		}
		if said := strings.Join(lines, "\n"); !strings.Contains(said, "groups/ops/ to spaces/ops/ (no such group, and .zone/spaces/ops is there: "+
			"the start stops until it is removed or the group added)") {
			t.Errorf("due %v: the dry run says:\n%s", due, said)
		}
		if _, err := startMove(t, wk); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("due %v: the start: %v", due, err)
		}
		sameFiles(t, before, wikiFiles(t, wk))
	}
}

// A move marked due keeps the spaces' files the users' coming wrote
// (usersCame), also as Zonewiki changed them since; any other that says
// other than the move writes stops the start as in a wiki of format 1: one
// there before the users came, and one changed by hand since they came.
// A start that goes on with a journal from before the move wrote the
// spaces' files judges them the same.
func TestMoveToSpacesDueKeepsOnlyWhatTheUsersComingWrote(t *testing.T) {
	t.Parallel()
	write := func(t *testing.T, wk *Wiki, name, text string) {
		t.Helper()
		_ = os.MkdirAll(wk.StatePath(spaceFilesDir), 0o700)
		if err := os.WriteFile(wk.StatePath(spaceFilesDir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	wider := "members = @dev:writes, everyone:writes\n"
	t.Run("there before the users came", func(t *testing.T) {
		wk := oldLayoutWiki(t)
		write(t, wk, "dev", wider)
		usersComeWhileRunning(wk)
		if _, err := startMove(t, wk); err == nil || !strings.Contains(err.Error(), ".zone/spaces/dev is there already and says other") {
			t.Errorf("the start: %v", err)
		}
		if Exists(filepath.Join(wk.Cfg.Data, "spaces/dev/roadmap.md")) {
			t.Error("dev's pages moved under the file")
		}
	})
	t.Run("changed by hand since", func(t *testing.T) {
		wk := oldLayoutWiki(t)
		usersComeWhileRunning(wk)
		if err := wk.SetSpaceMembers("bob", "ops", []SpaceEntry{{"@ops", SpaceWrites}, {"bob", SpaceOwns}, {"alice", SpaceWrites}}); err != nil {
			t.Fatal(err)
		}
		write(t, wk, "dev", wider)
		if _, err := startMove(t, wk); err == nil || !strings.Contains(err.Error(), ".zone/spaces/dev is there already and says other") ||
			strings.Contains(err.Error(), "spaces/ops") {
			t.Errorf("the start: %v", err)
		}
		write(t, wk, "dev", "members = @dev:writes\n")
		if _, err := startMove(t, wk); err != nil {
			t.Fatal(err)
		}
		if got := spaceFileText(wk, "ops"); got != "members = @ops:writes, bob:owns, alice:writes\n" {
			t.Errorf("ops's file: %q", got)
		}
	})
	t.Run("changed by hand, then by Zonewiki", func(t *testing.T) {
		wk := oldLayoutWiki(t)
		usersComeWhileRunning(wk)
		write(t, wk, "ops", "members = @ops:writes, bob:owns, everyone:writes\n")
		wk.takeSpacesNow()
		if err := wk.SetSpaceTitle("bob", "ops", "Operations"); err != nil {
			t.Fatal(err)
		}
		if _, err := startMove(t, wk); err == nil || !strings.Contains(err.Error(), ".zone/spaces/ops is there already and says other") {
			t.Errorf("the start: %v; ops's file %q", err, spaceFileText(wk, "ops"))
		}
	})
	t.Run("put there as the users came", func(t *testing.T) {
		wk := oldLayoutWiki(t)
		coming := &Settings{Users: wk.Settings().Users, Owners: wk.Settings().Owners}
		wk.Settings().Users = nil
		if err := wk.noteSpacesFormat(1); err != nil {
			t.Fatal(err)
		}
		m := wk.markIfDue(coming, 1)
		if m == nil {
			t.Fatal("no move marked due")
		}
		write(t, wk, "ops", "members = @ops:writes, bob:owns, everyone:writes\n") // between the plan and its writes
		wk.groupSpacesWhenUsersCame(m)
		wk.Settings().Users = coming.Users
		wk.takeSpacesNow()
		mark, _ := wk.readSpacesDue()
		if mark.Written["dev"] == "" || mark.Written["ops"] != "" || mark.Written["qa"] != "" {
			t.Errorf("noted as the users' coming wrote them: %v", mark.Written)
		}
		if _, err := startMove(t, wk); err == nil || !strings.Contains(err.Error(), ".zone/spaces/ops is there already and says other") {
			t.Errorf("the start: %v; ops's file %q", err, spaceFileText(wk, "ops"))
		}
	})
	t.Run("a journal from before", func(t *testing.T) {
		wk := oldLayoutWiki(t)
		m, err := wk.planSpacesMove(wk.Settings(), 1)
		if err != nil || m.stopped() != nil || m.newTexts(wk) != nil || wk.saveFormerDrafts(m) != nil {
			t.Fatalf("the move's beginning: %v %v", err, m.stopped())
		}
		m.Spaces = nil
		if err := wk.writeSpacesJournal(m); err != nil {
			t.Fatal(err)
		}
		write(t, wk, "dev", wider)
		if _, err := startMove(t, wk); err == nil || !strings.Contains(err.Error(), ".zone/spaces/dev is there already and says other") {
			t.Errorf("the start: %v", err)
		}
		if Exists(filepath.Join(wk.Cfg.Data, "spaces/dev/roadmap.md")) {
			t.Error("dev's pages moved under the file")
		}
	})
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
