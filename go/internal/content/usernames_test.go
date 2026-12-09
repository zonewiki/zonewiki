package content

import (
	"os"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
)

// entriesUser: a user's section of a settings file, with more lines.
func entriesUser(name, more string) string {
	return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
}

// membersOf: the space name's members value as its file has it now.
func membersOf(t *testing.T, cn *Content, name string) string {
	t.Helper()
	b, err := os.ReadFile(cn.StatePath(people.SpaceFilesDir, name))
	if err != nil {
		t.Fatal(err)
	}
	f, err := settingsfile.Parse(name, string(b), people.SpaceKeys)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return f.Top["members"].Value
}

// A user called admins or everyone (made before those names were kept) who
// owns a group is left out of the group's space: a member list would read
// them as every admin, or as every user (an entry everyone:owns is none, so
// the file couldn't be written at all, and the groups after it got none).
func TestAGroupsSpaceLeavesOutAnOwnerOfAKeptName(t *testing.T) {
	t.Parallel()
	cn, _ := configContent(t, entriesUser("owner", "groups = dev, zeta\n")+entriesUser("admins", "")+entriesUser("everyone", "")+
		entriesUser("admin1", "role = admin\n")+"[group dev]\nowners = admins\n\n[group zeta]\nowners = everyone, owner\n")
	writePages(t, cn, "spaces/dev/roadmap")
	if cn.CanSee(access.AsUser("admin1"), "spaces/dev/roadmap") {
		t.Errorf("admin1, an admin in no group, sees dev: %v", cn.PlaceSeers(access.SpacePlace("dev")))
	}
	if got := membersOf(t, cn, "dev"); got != "@dev:writes" {
		t.Errorf("dev: %q", got)
	}
	if got := membersOf(t, cn, "zeta"); got != "@zeta:writes, owner:owns" {
		t.Errorf("zeta: %q", got)
	}
}
