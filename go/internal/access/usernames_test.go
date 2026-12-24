package access

import (
	"os"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/store/storetest"
)

// membersOf: the space name's members value as its file has it now.
func membersOf(t *testing.T, ac *Access, name string) string {
	t.Helper()
	b, err := os.ReadFile(ac.StatePath(people.SpaceFilesDir, name))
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
	ac, _ := configAccess(t, storetest.EntriesUser("owner", "groups = dev, zeta\n")+storetest.EntriesUser("admins", "")+storetest.EntriesUser("everyone", "")+
		storetest.EntriesUser("admin1", "role = admin\n")+"[group dev]\nowners = admins\n\n[group zeta]\nowners = everyone, owner\n")
	writeTestPage(t, ac, "dev/roadmap.md")
	if ac.CanSee(AsUser("admin1"), "dev/roadmap") {
		t.Errorf("admin1, an admin in no group, sees dev: %v", ac.PlaceSeers(SpacePlace("dev")))
	}
	if got := membersOf(t, ac, "dev"); got != "@dev:writes" {
		t.Errorf("dev: %q", got)
	}
	if got := membersOf(t, ac, "zeta"); got != "@zeta:writes, owner:owns" {
		t.Errorf("zeta: %q", got)
	}
}
