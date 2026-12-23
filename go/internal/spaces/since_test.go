package spaces

import (
	"testing"
	"zonewiki/internal/access"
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
			_, err := wk.GroupPeopleOp(zed, "dev", "mia", "zed")
			return err
		}},
		"take its last owner": {sinceGroups("", ", zed"), sinceGroups("role = admin\n", ", zed"), func(wk *spacesTestWiki, zed access.Asker) error {
			_, err := wk.GroupPeopleOp(zed, "dev", "mia", "")
			return err
		}},
		"rename one": {sinceGroups("", ""), sinceGroups("", ", zed"), func(wk *spacesTestWiki, zed access.Asker) error {
			_, err := wk.RenameGroupOp(zed, "dev", "devs")
			return err
		}},
		"remove one": {sinceGroups("", ""), sinceGroups("role = admin\n", ""), func(wk *spacesTestWiki, zed access.Asker) error {
			return wk.RemoveGroupOp(zed, "dev")
		}},
		"remove one included": {sinceGroups("", ", zed"), sinceGroups("role = admin\n", ", zed"), func(wk *spacesTestWiki, zed access.Asker) error {
			return wk.RemoveGroupOp(zed, "dev")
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
