package spaces

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
)

// movedLines: who came in and left by the spaces' log, a line each in its
// order: "root: barn +rob -ben". Not of the space dev, which spacesConfig
// makes.
func movedLines(t *testing.T, wk *spacesTestWiki) string {
	t.Helper()
	var out []string
	for text := range strings.Lines(followLog(t, wk)) {
		var line people.SpaceLogLine
		mustDo(t, json.Unmarshal([]byte(text), &line))
		if len(line.CameIn)+len(line.Left) == 0 || line.Space == "dev" {
			continue
		}
		moved := line.By + ": " + line.Space
		for _, u := range line.CameIn {
			moved += " +" + u
		}
		for _, u := range line.Left {
			moved += " -" + u
		}
		out = append(out, moved)
	}
	return strings.Join(out, "; ")
}

// movedWiki: twinsWiki with board, whose list names admins, and attic,
// whose names its owner root alone.
func movedWiki(t *testing.T) *spacesTestWiki {
	t.Helper()
	wk := twinsWiki(t)
	spacesWriteSpace(t, wk, "board", "members = admins:writes, ben:owns\n")
	spacesWriteSpace(t, wk, "attic", "members = root:owns\n")
	followLook(wk)
	return wk
}

// The same change by the browser and by a command, with no Zonewiki running,
// leaves the same lists and the same lines, but for who made it: whom it
// moved by way of a group or of admins as come in or left, once.
func TestAChangeLeavesTheSameByTheBrowserAndACommand(t *testing.T) {
	t.Parallel()
	const barn, shed = "root:owns, ben:reads, @dev:writes", "@dev:owns"
	for name, c := range map[string]struct {
		renamed    map[string]string
		edit       func(f *settingsfile.File)
		moved      string
		barn, shed string
	}{
		"put in a group":     {nil, func(f *settingsfile.File) { SetGroups(f, "rob", []string{"dev"}) }, "barn +rob; shed +rob", barn, shed},
		"taken out of one":   {nil, func(f *settingsfile.File) { SetGroups(f, "ben", nil) }, "shed -ben", barn, shed},
		"made an admin":      {nil, func(f *settingsfile.File) { SetUserRole(f, "rob", people.RoleAdmin) }, "board +rob", barn, shed},
		"disabled":           {nil, func(f *settingsfile.File) { SetUserDisabled(f, "ben", true) }, "barn -ben; shed -ben", barn, shed},
		"a user removed":     {nil, func(f *settingsfile.File) { f.RemoveUser("ben") }, "barn -ben; shed -ben", "root:owns, @dev:writes", shed},
		"a group ended":      {nil, func(f *settingsfile.File) { removeGroupInFile(f, SettingsOf(f.Text()), "dev") }, "", "root:owns, ben:reads", ""}, // its entries' lines say it
		"a group renamed":    {followRenamed, followRename, "", "root:owns, ben:reads, @build:writes", "@build:owns"},
		"a user in no space": {nil, func(f *settingsfile.File) { SetGroups(f, "rob", []string{"other"}) }, "", barn, shed},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var logs []string
			for _, by := range []string{"root", ""} {
				wk := movedWiki(t)
				spacesWriteSpace(t, wk, "barn", "members = "+barn+"\n")
				if by != "" {
					mustDo(t, wk.changeSettings(by, c.renamed, func(f *settingsfile.File) error { c.edit(f); return nil }))
				} else {
					was := wk.Current.Swap(nil)
					st := followStep(t, wk, by, c.renamed, c.edit)
					wk.Current.Store(was)
					followLook(wk)
					wk.oldNamesOut(st) // a renaming is the browser's alone
				}
				twinsLists(t, wk, "by "+by, c.barn, c.shed)
				if got := strings.ReplaceAll(movedLines(t, wk), by+": ", ""); got != c.moved {
					t.Errorf("by %q: logged %q, want %q", by, got, c.moved)
				}
				logs = append(logs, movedLog(t, wk))
			}
			if logs[0] != logs[1] {
				t.Errorf("by the browser:\n%s\nby a command:\n%s", logs[0], logs[1])
			}
		})
	}
}

// movedLog: the spaces' log without when and by whom.
func movedLog(t *testing.T, wk *spacesTestWiki) string {
	t.Helper()
	var out []string
	for text := range strings.Lines(followLog(t, wk)) {
		var line people.SpaceLogLine
		mustDo(t, json.Unmarshal([]byte(text), &line))
		line.At, line.By = "", ""
		b, err := json.Marshal(line)
		mustDo(t, err)
		out = append(out, string(b))
	}
	return strings.Join(out, "\n")
}

// The naming by /setup logs that the first admin came into the main space,
// once; refused and taken back it logs nobody, and leaves no log, whether
// there was a settings file before or not; tried again it is logged once.
func TestTheNamingLogsTheFirstAdminOnce(t *testing.T) {
	t.Parallel()
	spacesOnDiskOnly(t, "a wiki named with its git repository there")
	for _, refused := range []bool{false, true} {
		for _, there := range []bool{false, true} {
			wk := namingReloadWiki(t)
			if refused {
				namingReloadFolderAt(t, wk.GrantsPath())
			}
			if there {
				mustDo(t, settingsfile.Write(wk.ConfigPath(), "# settings\n"))
			} else if err := os.Remove(wk.ConfigPath()); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			err := namingReloadSetup(wk)
			want := "alice: main +alice"
			if refused {
				want = ""
			}
			if got := movedLines(t, wk); (err != nil) != refused || got != want {
				t.Errorf("refused %v, a file before %v: %v, logged %q, want %q", refused, there, err, got, want)
			}
			if !refused {
				continue
			}
			if text, err := os.ReadFile(wk.ConfigPath()); there && string(text) != "# settings\n" || !there && !os.IsNotExist(err) {
				t.Errorf("a file before %v: refused, it is %q (%v)", there, text, err)
			}
			mustDo(t, os.Remove(wk.GrantsPath()))
			err = namingReloadSetup(wk)
			if got := movedLines(t, wk); err != nil || got != "alice: main +alice" {
				t.Errorf("a file before %v, tried again: %v, logged %q", there, err, got)
			}
		}
	}
}
