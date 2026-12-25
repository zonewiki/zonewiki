package spaces

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
)

// sinceGroups: zed's sections in a settings file where root is an admin and
// owner owns the group dev, which the group all includes, mia is in it;
// zed with more lines, dev's owners with more.
func sinceGroups(more, owners string) string {
	return userSection("root", "role = admin\n") + userSection("owner", "groups = dev\n") + userSection("mia", "groups = dev\n") +
		userSection("zed", more) + "[group dev]\nowners = owner" + owners + "\n[group all]\nincludes = dev\n"
}

// Making a space or a group, managing one and leaving one are writes: a
// request let in before its user might refuses them, though the change
// that lets them is in effect; the user's next request does them.
func TestGroupsAndSpacesAreMadeAndManagedInTheNextRequest(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		before, after string
		do            func(wk *spacesTestWiki, zed access.Asker) error
	}{
		"make a space": {sinceGroups("role = viewer\n", ""), sinceGroups("", ""), func(wk *spacesTestWiki, zed access.Asker) error {
			_, err := wk.MakeSpaceOp(zed, "shed", "", nil)
			return err
		}},
		"make a group": {sinceGroups("role = viewer\n", ""), sinceGroups("", ""), func(wk *spacesTestWiki, zed access.Asker) error {
			_, err := wk.MakeGroupOp(zed, "tools", "")
			return err
		}},
		"say who is in one": {sinceGroups("", ""), sinceGroups("", ", zed"), func(wk *spacesTestWiki, zed access.Asker) error {
			_, err := wk.GroupPeopleOp(zed, "dev", ShownGroup(wk.Settings(), "dev"), "mia", "zed")
			return err
		}},
		"take its last owner": {sinceGroups("", ", zed"), sinceGroups("role = admin\n", ", zed"), func(wk *spacesTestWiki, zed access.Asker) error {
			_, err := wk.GroupPeopleOp(zed, "dev", ShownGroup(wk.Settings(), "dev"), "mia", "")
			return err
		}},
		"rename one": {sinceGroups("", ""), sinceGroups("", ", zed"), func(wk *spacesTestWiki, zed access.Asker) error {
			_, err := wk.RenameGroupOp(zed, "dev", "", "devs")
			return err
		}},
		"remove one": {sinceGroups("", ""), sinceGroups("role = admin\n", ""), func(wk *spacesTestWiki, zed access.Asker) error {
			return wk.RemoveGroupOp(zed, "dev", "")
		}},
		"remove one included": {sinceGroups("", ", zed"), sinceGroups("role = admin\n", ", zed"), func(wk *spacesTestWiki, zed access.Asker) error {
			return wk.RemoveGroupOp(zed, "dev", "")
		}},
		"leave one": {sinceGroups("", ""), sinceGroups("groups = dev\n", ""), func(wk *spacesTestWiki, zed access.Asker) error {
			return wk.LeaveGroupOp(zed, "dev")
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wk, path := spacesConfig(t, c.before)
			zed := access.AsUser("zed")
			zed.Since = wk.Settings()
			writeSettings(t, wk, path, c.after)
			if wk.Settings() == zed.Since {
				t.Fatal("the change isn't in effect")
			}
			if c.do(wk, zed) == nil {
				t.Error("done in the request let in before zed might")
			}
			zed.Since = wk.Settings()
			if err := c.do(wk, zed); err != nil {
				t.Errorf("refused in zed's next request: %v", err)
			}
		})
	}
}

// Who the settings file lowered, the running Zonewiki not having read it
// yet (a host's command), makes no group and takes no group's last owner
// out: the edit asks the file it changes. Nothing is written.
func TestAGroupsChangeAsksTheFileItChanges(t *testing.T) {
	t.Parallel()
	makes := func(wk *spacesTestWiki, zed access.Asker) error {
		_, err := wk.MakeGroupOp(zed, "tools", "")
		return err
	}
	takesOut := func(wk *spacesTestWiki, zed access.Asker) error {
		_, err := wk.GroupPeopleOp(zed, "dev", ShownGroup(wk.Settings(), "dev"), "mia", "")
		return err
	}
	const gone = "Your account was disabled or removed"
	for name, c := range map[string]struct {
		before, after, says string
		do                  func(wk *spacesTestWiki, zed access.Asker) error
	}{
		"a viewer makes one":            {sinceGroups("", ""), sinceGroups("role = viewer\n", ""), "you are a viewer", makes},
		"disabled, makes one":           {sinceGroups("", ""), sinceGroups("disabled = yes\n", ""), gone, makes},
		"a disabled viewer makes one":   {sinceGroups("", ""), sinceGroups("role = viewer\ndisabled = yes\n", ""), gone, makes},
		"an owner, no admin any more":   {sinceGroups("role = admin\n", ", zed"), sinceGroups("", ", zed"), msgGroupKeepsOwner.With().String(), takesOut},
		"an admin still, takes it out":  {sinceGroups("role = admin\n", ", zed"), sinceGroups("role = admin\nemail = zed@example.com\n", ", zed"), "", takesOut},
		"an editor still, makes theirs": {sinceGroups("", ""), sinceGroups("email = zed@example.com\n", ""), "", makes},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wk, path := spacesConfig(t, c.before)
			if err := os.WriteFile(path, []byte(c.after), 0o600); err != nil {
				t.Fatal(err)
			}
			err := c.do(wk, access.AsUser("zed"))
			if c.says == "" {
				if err != nil {
					t.Errorf("refused: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.says) {
				t.Errorf("answered %v, want %q", err, c.says)
			}
			if b, err := os.ReadFile(path); err != nil || string(b) != c.after {
				t.Errorf("the settings file changed (%v):\n%s", err, b)
			}
		})
	}
}

// whileItWaits: change is made once, as the next write of a space's file
// waits for its lock: after its user was asked, before its edit.
func whileItWaits(wk *spacesTestWiki, change func()) {
	wk.Store.FormatRefusal = func(string) error { // asked with the settings lock had, the space's file's not yet
		wk.Store.FormatRefusal = nil // the change takes the lock too
		change()
		return nil
	}
}

// Who is lowered while their change of a space waits for the lock of its
// file is refused as in their next request, and neither the file nor
// .zone/spaces.log is written; who keeps their role changes it.
func TestASpacesChangeAsksAgainUnderItsLock(t *testing.T) {
	t.Parallel()
	owners := []people.SpaceEntry{{Who: "zed", Role: people.SpaceOwns}, {Who: "mia", Role: people.SpaceOwns}}
	with := append(slices.Clone(owners), people.SpaceEntry{Who: "owner", Role: people.SpaceWrites})
	yes := "" // to the question before with is written, the same in each wiki
	ops := map[string]struct {
		file string
		do   func(wk *spacesTestWiki, zed access.Asker) error
	}{
		"make": {"attic", func(wk *spacesTestWiki, zed access.Asker) error {
			_, err := wk.MakeSpaceOp(zed, "attic", "", nil)
			return err
		}},
		"members": {"shed", func(wk *spacesTestWiki, zed access.Asker) error {
			return wk.formSaved(zed, "shed", with, yes)
		}},
		"title":   {"shed", func(wk *spacesTestWiki, zed access.Asker) error { return wk.SpaceTitleOp(zed, "shed", "Mine") }},
		"listed":  {"shed", func(wk *spacesTestWiki, zed access.Asker) error { return wk.SpaceListedOp(zed, "shed", true) }},
		"archive": {"shed", func(wk *spacesTestWiki, zed access.Asker) error { return wk.SpaceArchiveOp(zed, "shed", true) }},
	}
	settings := func(more string) string { return "listed-spaces = yes\n" + sinceGroups(more, "") }
	asked, _ := spacesConfig(t, settings(""))
	var ask *shared.AskError
	if err := asked.SetSpaceMembers("", "shed", owners); err != nil {
		t.Fatal(err)
	}
	if err := asked.formSaved(access.AsUser("zed"), "shed", with, ""); !errors.As(err, &ask) {
		t.Fatalf("answered %v, want the question", err)
	}
	yes = ask.Digest()
	for name, op := range ops {
		for lowered, more := range map[string]string{"a viewer": "role = viewer\n", "disabled": "disabled = yes\n", "as before": "email = zed@example.com\n"} {
			t.Run(name+", "+lowered, func(t *testing.T) {
				t.Parallel()
				wk, path := spacesConfig(t, settings(""))
				file := filepath.Join(filepath.Dir(path), people.SpaceFilesDir, op.file)
				if op.file == "shed" {
					if err := wk.SetSpaceMembers("", "shed", owners); err != nil {
						t.Fatal(err)
					}
				}
				text := func(path string) string { b, _ := os.ReadFile(path); return string(b) }
				log := filepath.Join(filepath.Dir(path), "spaces.log")
				was, logged, changed := text(file), text(log), false
				whileItWaits(wk, func() { changed = true; writeSettings(t, wk, path, settings(more)) })
				err := op.do(wk, access.AsUser("zed"))
				if !changed {
					t.Fatal("refused before it waited, or never waited")
				}
				if lowered == "as before" {
					if err != nil || text(file) == was || text(log) == logged {
						t.Errorf("not made: %v", err)
					}
					return
				}
				if _, refused := refusal.RefusalOf(err); !refused || text(file) != was || text(log) != logged {
					t.Errorf("answered %v; the file: %q, was %q", err, text(file), was)
				}
			})
		}
	}
}
